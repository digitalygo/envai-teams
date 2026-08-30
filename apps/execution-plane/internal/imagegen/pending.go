package imagegen

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"sync"
	"time"
)

type pendingNotification struct {
	generationID string
	status       string
}

type pendingState uint8

const (
	pendingActive pendingState = iota
	pendingResolved
	pendingExpired
	pendingCancelled
)

type turnKey struct {
	userID      string
	workspaceID string
	chatID      string
	turnID      string
}

// Pending is the opaque waiter state returned by Registry.Register. It holds
// scope and deadline metadata but never stores the capability token in
// plaintext.
type Pending struct {
	Scope    Request
	Deadline time.Time

	registry     *Registry
	events       chan pendingNotification
	cancel       chan struct{}
	generationID string
	early        *pendingNotification
	status       string
	state        pendingState
	active       bool
}

// Registry tracks pending image generations and their capability tokens.
type Registry struct {
	mu sync.Mutex

	entries      map[[sha256.Size]byte]*Pending
	activeGlobal int
	activeByUser map[string]int
	activeByTurn map[turnKey]int
	maxGlobal    int
	maxPerUser   int
	maxPerTurn   int
}

// NewRegistry creates a concurrency-safe pending-generation registry.
func NewRegistry(cfg Config) *Registry {
	cfg = cfg.withDefaults()
	return &Registry{
		entries:      make(map[[sha256.Size]byte]*Pending),
		activeByUser: make(map[string]int),
		activeByTurn: make(map[turnKey]int),
		maxGlobal:    cfg.MaxPendingGlobal,
		maxPerUser:   cfg.MaxPendingPerUser,
		maxPerTurn:   cfg.MaxPendingPerTurn,
	}
}

// Register reserves a pending slot and returns a fresh 256-bit base64url
// capability token plus its waiter entry. Only the token hash is retained by
// the registry.
func (r *Registry) Register(scope Request, deadline time.Time) (string, *Pending, error) {
	if r == nil {
		return "", nil, fmt.Errorf("imagegen: nil registry")
	}
	for {
		token, key, err := newCapabilityToken()
		if err != nil {
			return "", nil, fmt.Errorf("imagegen: generate capability token: %w", err)
		}

		r.mu.Lock()
		r.cleanupLocked(time.Now())
		if _, exists := r.entries[key]; exists {
			r.mu.Unlock()
			continue
		}
		userCount := r.activeByUser[scope.UserID]
		turn := makeTurnKey(scope)
		turnCount := r.activeByTurn[turn]
		switch {
		case r.activeGlobal >= r.maxGlobal:
			err := &PendingLimitError{Scope: "global", Limit: r.maxGlobal, Current: r.activeGlobal}
			r.mu.Unlock()
			return "", nil, err
		case userCount >= r.maxPerUser:
			err := &PendingLimitError{Scope: "user", Limit: r.maxPerUser, Current: userCount}
			r.mu.Unlock()
			return "", nil, err
		case turnCount >= r.maxPerTurn:
			err := &PendingLimitError{Scope: "turn", Limit: r.maxPerTurn, Current: turnCount}
			r.mu.Unlock()
			return "", nil, err
		}

		entry := &Pending{
			Scope:    scope,
			Deadline: deadline,
			registry: r,
			events:   make(chan pendingNotification, 1),
			cancel:   make(chan struct{}),
			state:    pendingActive,
			active:   true,
		}
		r.entries[key] = entry
		r.activeGlobal++
		r.activeByUser[scope.UserID] = userCount + 1
		r.activeByTurn[turn] = turnCount + 1
		r.mu.Unlock()
		return token, entry, nil
	}
}

// BindGeneration associates the Laravel record id with a registered entry.
// A webhook can arrive before this method because the entry is registered
// before submission. Such a webhook is retained in the entry and is applied
// immediately here once its generation id matches.
func (r *Registry) BindGeneration(token, generationID string) error {
	if generationID == "" {
		return fmt.Errorf("imagegen: bind generation: empty generation id")
	}
	key := hashCapabilityToken(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cleanupLocked(time.Now())
	entry, ok := r.entries[key]
	if !ok || entry.state == pendingExpired || entry.state == pendingCancelled {
		return ErrUnknownToken
	}
	if entry.state == pendingResolved {
		if entry.generationID != generationID {
			return ErrIDMismatch
		}
		return nil
	}
	if entry.generationID != "" {
		if entry.generationID != generationID {
			return ErrIDMismatch
		}
		return nil
	}
	if entry.early != nil && entry.early.generationID != "" && entry.early.generationID != generationID {
		return ErrIDMismatch
	}
	entry.generationID = generationID
	if entry.early != nil {
		notification := *entry.early
		entry.early = nil
		r.resolveLocked(entry, notification)
	}
	return nil
}

// Notify resolves a registered waiter. Notifications received before
// BindGeneration are stored rather than rejected, closing the webhook-before-
// bind race. Duplicate notifications for a resolved entry are idempotent when
// their generation id matches; cancelled and expired entries are unknown.
func (r *Registry) Notify(token, generationID, status string) error {
	key := hashCapabilityToken(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cleanupLocked(time.Now())
	entry, ok := r.entries[key]
	if !ok || entry.state == pendingExpired || entry.state == pendingCancelled {
		return ErrUnknownToken
	}
	if entry.state == pendingResolved {
		if entry.generationID != generationID {
			return ErrIDMismatch
		}
		return nil
	}
	if entry.generationID == "" {
		if entry.early != nil {
			if entry.early.generationID != "" && entry.early.generationID != generationID {
				return ErrIDMismatch
			}
			return nil
		}
		entry.early = &pendingNotification{generationID: generationID, status: status}
		return nil
	}
	if entry.generationID != generationID {
		return ErrIDMismatch
	}
	r.resolveLocked(entry, pendingNotification{generationID: generationID, status: status})
	return nil
}

// Wait blocks until Notify resolves entry, the caller context is cancelled,
// or the registered deadline expires. A deadline returns ErrTimeout and
// cancellation returns the context error.
func (r *Registry) Wait(ctx context.Context, entry *Pending) (string, error) {
	if r == nil {
		return "", fmt.Errorf("imagegen: nil registry")
	}
	if entry == nil {
		return "", fmt.Errorf("imagegen: nil pending entry")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	r.mu.Lock()
	r.cleanupLocked(time.Now())
	if entry.registry != r {
		r.mu.Unlock()
		return "", ErrUnknownToken
	}
	switch entry.state {
	case pendingResolved:
		status := entry.status
		r.mu.Unlock()
		return status, nil
	case pendingExpired:
		r.mu.Unlock()
		return "", ErrTimeout
	case pendingCancelled:
		r.mu.Unlock()
		return "", ErrUnknownToken
	}
	deadline := entry.Deadline
	events := entry.events
	cancel := entry.cancel
	r.mu.Unlock()

	var timer *time.Timer
	var timerC <-chan time.Time
	if !deadline.IsZero() {
		duration := time.Until(deadline)
		if duration <= 0 {
			return r.expire(entry)
		}
		timer = time.NewTimer(duration)
		defer timer.Stop()
		timerC = timer.C
	}

	select {
	case <-events:
		r.mu.Lock()
		defer r.mu.Unlock()
		if entry.state == pendingResolved {
			return entry.status, nil
		}
		if entry.state == pendingExpired {
			return "", ErrTimeout
		}
		return "", ErrUnknownToken
	case <-cancel:
		return "", ErrUnknownToken
	case <-ctx.Done():
		r.cancelEntry(entry)
		return "", ctx.Err()
	case <-timerC:
		return r.expire(entry)
	}
}

// Cancel drops every pending entry belonging to the supplied turn. It also
// tombstones resolved entries for that turn so late webhooks cannot wake a
// waiter after the turn has ended.
func (r *Registry) Cancel(scope Request) {
	if r == nil || scope.TurnID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, entry := range r.entries {
		if sameTurn(entry.Scope, scope) {
			r.cancelLocked(entry)
		}
	}
}

func (r *Registry) forget(token string) {
	key := hashCapabilityToken(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry, ok := r.entries[key]; ok {
		r.cancelLocked(entry)
	}
}

func (r *Registry) cancelEntry(entry *Pending) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancelLocked(entry)
}

func (r *Registry) expire(entry *Pending) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry.registry != r {
		return "", ErrUnknownToken
	}
	switch entry.state {
	case pendingResolved:
		return entry.status, nil
	case pendingExpired:
		return "", ErrTimeout
	case pendingCancelled:
		return "", ErrUnknownToken
	default:
		r.expireLocked(entry)
		return "", ErrTimeout
	}
}

func (r *Registry) resolveLocked(entry *Pending, notification pendingNotification) {
	if entry.state != pendingActive {
		return
	}
	entry.state = pendingResolved
	entry.active = false
	entry.status = notification.status
	if notification.generationID != "" {
		entry.generationID = notification.generationID
	}
	r.releaseCountsLocked(entry)
	entry.events <- notification
	close(entry.events)
}

func (r *Registry) expireLocked(entry *Pending) {
	if entry.state != pendingActive {
		return
	}
	entry.state = pendingExpired
	entry.active = false
	r.releaseCountsLocked(entry)
	close(entry.cancel)
}

func (r *Registry) cancelLocked(entry *Pending) {
	if entry.state == pendingCancelled || entry.state == pendingExpired {
		return
	}
	if entry.active {
		entry.active = false
		r.releaseCountsLocked(entry)
	}
	entry.state = pendingCancelled
	close(entry.cancel)
}

func (r *Registry) releaseCountsLocked(entry *Pending) {
	if r.activeGlobal > 0 {
		r.activeGlobal--
	}
	userID := entry.Scope.UserID
	if count := r.activeByUser[userID]; count <= 1 {
		delete(r.activeByUser, userID)
	} else {
		r.activeByUser[userID] = count - 1
	}
	turn := makeTurnKey(entry.Scope)
	if count := r.activeByTurn[turn]; count <= 1 {
		delete(r.activeByTurn, turn)
	} else {
		r.activeByTurn[turn] = count - 1
	}
}

func (r *Registry) cleanupLocked(now time.Time) {
	for key, entry := range r.entries {
		if entry.state == pendingActive && !entry.Deadline.IsZero() && !now.Before(entry.Deadline) {
			r.expireLocked(entry)
		}
		if entry.state != pendingActive && !entry.Deadline.IsZero() && !now.Before(entry.Deadline) {
			delete(r.entries, key)
		}
	}
}

func makeTurnKey(scope Request) turnKey {
	return turnKey{
		userID:      scope.UserID,
		workspaceID: scope.WorkspaceID,
		chatID:      scope.ChatID,
		turnID:      scope.TurnID,
	}
}

func sameTurn(left, right Request) bool {
	if right.TurnID == "" || left.TurnID != right.TurnID {
		return false
	}
	if right.UserID != "" && left.UserID != right.UserID {
		return false
	}
	if right.WorkspaceID != "" && left.WorkspaceID != right.WorkspaceID {
		return false
	}
	if right.ChatID != "" && left.ChatID != right.ChatID {
		return false
	}
	return true
}

func newCapabilityToken() (string, [sha256.Size]byte, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", [sha256.Size]byte{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(bytes[:])
	return token, sha256.Sum256([]byte(token)), nil
}

func hashCapabilityToken(token string) [sha256.Size]byte {
	return sha256.Sum256([]byte(token))
}
