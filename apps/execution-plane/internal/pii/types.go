package pii

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const (
	MaxEntries        = 10000
	MaxOriginalRunes  = 4096
	MaxAggregateRunes = 1048576
	MaxRequestBytes   = 8 << 20
	MaxResponseBytes  = 8 << 20
	MaxFileBytes      = 5 << 20
	MaxMultipartBytes = 20 << 20
	MaxAggregateChars = 100000
	DefaultRetention  = 14 * 24 * time.Hour
)

var (
	ErrInvalidScope            = errors.New("pii: invalid scope")
	ErrPinnedTransportRequired = errors.New("pii: pinned transport required")
	ErrInvalidConfig           = errors.New("pii: invalid configuration")
	ErrInvalidClaim            = errors.New("pii: invalid claim")
	ErrInvalidText             = errors.New("pii: invalid text")
	ErrInvalidDictionary       = errors.New("pii: invalid dictionary")
	ErrInvalidKey              = errors.New("pii: invalid dictionary key")
	ErrDictionaryConflict      = errors.New("pii: dictionary conflict")
	ErrDictionaryLimit         = errors.New("pii: dictionary limit exceeded")
	ErrPlaceholder             = errors.New("pii: placeholder reference conflict")
	ErrNotFound                = errors.New("pii: state not found")
	ErrExpired                 = errors.New("pii: state expired")
	ErrClaim                   = errors.New("pii: turn claim unavailable")
	ErrRevision                = errors.New("pii: revision conflict")
	ErrCorrupt                 = errors.New("pii: encrypted state invalid")
	ErrForkConflict            = errors.New("pii: fork destination not fresh")
	ErrUnauthorized            = errors.New("pii: unauthorized")
	ErrBusy                    = errors.New("pii: analysis busy")
	ErrUnavailable             = errors.New("pii: analysis unavailable")
	ErrStatus                  = errors.New("pii: upstream status")
	ErrInvalidResponse         = errors.New("pii: invalid analysis response")
	ErrUnsupportedJSON         = errors.New("pii: unsupported JSON value")
	ErrRequestTooLarge         = errors.New("pii: analysis request too large")
	ErrResponseTooLarge        = errors.New("pii: analysis response too large")
	ErrTransport               = errors.New("pii: analysis transport failure")
	ErrPrivacyBoundary         = errors.New("pii: privacy boundary failure")
	ErrInvalidFile             = errors.New("pii: invalid file")
	ErrFileTooLarge            = errors.New("pii: file too large")
)

type Scope struct {
	ProjectID   string
	WorkspaceID string
	ChatID      string
}

type Claim struct {
	TurnID   string
	APIKeyID string
	Token    string
	Fence    int64
}

type Snapshot struct {
	TurnID       string
	Dictionary   map[string]string
	Delta        map[string]string
	Seed         map[string]string
	Revision     int64
	TurnRevision int64
	PinRequired  bool
}

type Analyzer interface {
	Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error)
}

type FileInput struct {
	MIME string
	Data []byte
}

type FileResult struct {
	Files   []string
	Text    string
	HasText bool
	Delta   map[string]string
}

type FileAnalyzer interface {
	AnalyzeFiles(ctx context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error)
}

type Store interface {
	Begin(ctx context.Context, scope Scope, claim Claim, seed map[string]string) (Snapshot, error)
	Save(ctx context.Context, scope Scope, claim Claim, expected Snapshot, dictionary, delta map[string]string) (Snapshot, error)
	SaveFiles(ctx context.Context, scope Scope, claim Claim, expected Snapshot, dictionary, delta map[string]string) (Snapshot, error)
	Recover(ctx context.Context, scope Scope, turnID string) (Snapshot, error)
	Fork(ctx context.Context, source, destination Scope) (Snapshot, error)
}

type HTTPError struct {
	Status int
	Code   string
}

func (e *HTTPError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("pii: upstream status %d", e.Status)
	}
	return fmt.Sprintf("pii: upstream status %d (%s)", e.Status, e.Code)
}

func (e *HTTPError) Unwrap() error {
	switch e.Status {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusTooManyRequests:
		return ErrBusy
	case http.StatusServiceUnavailable:
		return ErrUnavailable
	case http.StatusRequestEntityTooLarge:
		return ErrRequestTooLarge
	default:
		return ErrStatus
	}
}

func (s Scope) validate() error {
	if s.ProjectID == "" || len(s.ProjectID) > 40 || s.WorkspaceID == "" || len(s.WorkspaceID) > 40 || s.ChatID == "" || len(s.ChatID) > 40 {
		return ErrInvalidScope
	}
	return nil
}

func (c Claim) validate() error {
	if c.TurnID == "" || len(c.TurnID) > 80 || c.APIKeyID == "" || len(c.APIKeyID) > 40 || c.Token == "" || len(c.Token) > 80 || c.Fence < 1 {
		return ErrInvalidClaim
	}
	return nil
}

func copyMapping(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func cloneSnapshot(snapshot Snapshot) Snapshot {
	return Snapshot{
		TurnID:       snapshot.TurnID,
		Dictionary:   copyMapping(snapshot.Dictionary),
		Delta:        copyMapping(snapshot.Delta),
		Seed:         copyMapping(snapshot.Seed),
		Revision:     snapshot.Revision,
		TurnRevision: snapshot.TurnRevision,
		PinRequired:  snapshot.PinRequired,
	}
}
