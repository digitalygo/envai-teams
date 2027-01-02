package chat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const MaxContextImportBytes = 8 << 20
const MaxContextImportMessages = 4096
const MaxContextImportToolCalls = 64
const MaxContextImportToolResult = 128 << 10

var ErrInvalidContextImport = errors.New("chat: invalid client context import")
var ErrContextImportConflict = errors.New("chat: client context import conflict")
var ErrContextImportUnavailable = errors.New("chat: client context import unavailable")
var ErrContextImportPolicy = errors.New("chat: client context import policy unavailable")
var importAlias = regexp.MustCompile(`^pi_[0-9a-f]{40}$`)
var importCallID = regexp.MustCompile(`^[!-~]{1,128}$`)
var contextDigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidContextDigest(digest string) bool { return contextDigestPattern.MatchString(digest) }

type importCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}
type importMessage struct {
	Role       string       `json:"role"`
	Content    *string      `json:"content"`
	ToolCalls  []importCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

// DecodeImportedContext accepts only inert text history. Neither tool execution
// permission, system instructions, attachments, nor PII authority can be imported.
func DecodeImportedContext(raw json.RawMessage) ([]orchestrator.Message, string, error) {
	if len(raw) == 0 || len(raw) > MaxContextImportBytes {
		return nil, "", ErrInvalidContextImport
	}
	canonical, err := clienttools.CanonicalizeJSON(raw)
	if err != nil {
		return nil, "", ErrInvalidContextImport
	}
	var entries []importMessage
	dec := json.NewDecoder(bytes.NewReader(canonical))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&entries); err != nil || len(entries) == 0 || len(entries) > MaxContextImportMessages {
		return nil, "", ErrInvalidContextImport
	}
	// Re-encoding the exact accepted schema rejects null/empty optional fields,
	// case-insensitive aliases and unknown/missing property shapes. JCS rejects
	// duplicate keys, including within historical tool argument objects.
	normalized, err := json.Marshal(entries)
	if err != nil {
		return nil, "", ErrInvalidContextImport
	}
	normalized, err = clienttools.CanonicalizeJSON(normalized)
	if err != nil || !bytes.Equal(canonical, normalized) {
		return nil, "", ErrInvalidContextImport
	}
	if entries[0].Role != "user" {
		return nil, "", ErrInvalidContextImport
	}
	seen := map[string]bool{}
	pending := map[string]bool{}
	msgs := make([]orchestrator.Message, 0, len(entries))
	for _, e := range entries {
		if e.Content == nil || pii.HasPlaceholderReferences(*e.Content) {
			return nil, "", ErrInvalidContextImport
		}
		m := orchestrator.Message{Role: e.Role, Content: *e.Content}
		if len(pending) > 0 && e.Role != "tool" {
			return nil, "", ErrInvalidContextImport
		}
		switch e.Role {
		case "user":
			if strings.TrimSpace(*e.Content) == "" || len(e.ToolCalls) > 0 || e.ToolCallID != "" {
				return nil, "", ErrInvalidContextImport
			}
		case "assistant":
			if e.ToolCallID != "" || len(e.ToolCalls) > MaxContextImportToolCalls || (strings.TrimSpace(*e.Content) == "" && len(e.ToolCalls) == 0) {
				return nil, "", ErrInvalidContextImport
			}
			for _, call := range e.ToolCalls {
				if !importCallID.MatchString(call.ID) || seen[call.ID] || pii.HasPlaceholderReferences(call.ID) || !importAlias.MatchString(call.Name) || len(call.Arguments) == 0 || call.Arguments[0] != '{' || pii.HasPlaceholderReferences(string(call.Arguments)) {
					return nil, "", ErrInvalidContextImport
				}
				// Canonical argument objects retain their values without granting
				// any execution binding or historical scoped signature.
				args, err := clienttools.CanonicalizeJSON(call.Arguments)
				if err != nil {
					return nil, "", ErrInvalidContextImport
				}
				seen[call.ID] = true
				pending[call.ID] = true
				m.ToolCalls = append(m.ToolCalls, orchestrator.ToolCall{ID: call.ID, Name: call.Name, Arguments: string(args)})
			}
		case "tool":
			if len(e.ToolCalls) > 0 || !pending[e.ToolCallID] || len(*e.Content) > MaxContextImportToolResult {
				return nil, "", ErrInvalidContextImport
			}
			delete(pending, e.ToolCallID)
			m.ToolCallID = e.ToolCallID
		default:
			return nil, "", ErrInvalidContextImport
		}
		msgs = append(msgs, m)
	}
	if len(pending) > 0 {
		return nil, "", ErrInvalidContextImport
	}
	digest := sha256.Sum256(canonical)
	return msgs, hex.EncodeToString(digest[:]), nil
}

type contextImportStore interface {
	ReadImport(context.Context, string, string, string) (chatcontext.ImportState, error)
	ImportFresh(context.Context, string, string, string, string, string, string, []byte) error
}

func (m *Manager) ContextImportAvailable() bool {
	_, ok := m.cfg.ContextStore.(contextImportStore)
	return ok && m.rt.HasJournal()
}

func (c *Chat) importStore() (contextImportStore, bool) {
	s, ok := c.manager.cfg.ContextStore.(contextImportStore)
	return s, ok
}

// The first version explicitly serves Pi-like single-orchestrator client-tool
// teams. Default-present server permissions cannot be smuggled via history.
func (c *Chat) validateImportTeam(ctx context.Context) error {
	team, err := c.manager.resolver.ResolveTeam(ctx, c.projectID, c.workspaceID, c.chatID)
	if err != nil {
		return ErrContextImportUnavailable
	}
	if team.ID != c.teamID || !orchestrator.SupportsClientContextImport(team) {
		return ErrContextImportPolicy
	}
	return nil
}

func (c *Chat) ImportClientContext(ctx context.Context, raw json.RawMessage) (string, error) {
	msgs, digest, err := DecodeImportedContext(raw)
	if err != nil {
		return "", err
	}
	store, ok := c.importStore()
	if !ok || !c.manager.rt.HasJournal() {
		return "", ErrContextImportUnavailable
	}
	identity, ok := auth.IdentityFromContext(ctx)
	if !ok || identity.ProjectID != c.projectID || identity.KeyID == "" {
		return "", auth.ErrInvalidClaims
	}
	if auth.HasReauthorization(ctx) {
		if err := auth.Reauthorize(ctx); err != nil {
			return "", err
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invalidated {
		return "", ErrChatNotFound
	}
	if c.turnInProgress || len(c.knownTurns) > 0 || c.forkInitialized {
		return "", ErrContextImportConflict
	}
	if err := c.validateImportTeam(ctx); err != nil {
		return "", err
	}
	// An existing dictionary may belong to a protected execution. Import
	// must not treat a client's plaintext as already-anonymized history.
	if c.manager.cfg.PIIService != nil {
		_, err := c.manager.cfg.PIIService.Recover(ctx, pii.Scope{ProjectID: c.projectID, WorkspaceID: c.workspaceID, ChatID: c.chatID}, "")
		if err == nil || !errors.Is(err, pii.ErrNotFound) {
			return "", ErrContextImportPolicy
		}
	}
	if len(c.history) > 0 {
		state, err := store.ReadImport(ctx, c.projectID, c.workspaceID, c.chatID)
		if err != nil {
			return "", ErrContextImportUnavailable
		}
		if !state.Pending || state.Digest != digest || state.APIKeyID != identity.KeyID {
			return "", ErrContextImportConflict
		}
	}
	encoded, err := encodeContext(msgs)
	if err != nil {
		return "", ErrInvalidContextImport
	}
	if err = store.ImportFresh(ctx, c.projectID, c.workspaceID, c.chatID, c.teamID, identity.KeyID, digest, encoded); err != nil {
		if errors.Is(err, chatcontext.ErrImportConflict) {
			return "", ErrContextImportConflict
		}
		return "", ErrContextImportUnavailable
	}
	c.history = cloneMessages(msgs)
	return digest, nil
}

// ValidateClientContext is a read-only preflight before mutable preparation.
// Existing stores in older test fixtures lack this feature; explicit usage
// always fails closed. Production stores verify even omitted receipts.
func (c *Chat) ValidateClientContext(ctx context.Context, digest, key string, anonymize bool, hasAttachments bool) error {
	store, ok := c.importStore()
	if !ok {
		if digest != "" {
			return ErrContextImportUnavailable
		}
		return nil
	}
	state, err := store.ReadImport(ctx, c.projectID, c.workspaceID, c.chatID)
	if err != nil {
		return ErrContextImportUnavailable
	}
	if state.SummaryConsumed {
		return ErrContextImportConflict
	}
	if state.Digest != "" && (anonymize || hasAttachments) {
		return ErrContextImportPolicy
	}
	if state.Pending {
		if digest == "" || digest != state.Digest || key != state.APIKeyID {
			return ErrContextImportConflict
		}
		return c.validateImportTeam(ctx)
	}
	if digest != "" {
		return ErrContextImportConflict
	}
	return nil
}

// reloadImportedContextLocked refreshes a seeded history from its durable
// receipt before building the admitted provider transcript. The journal
// compares and consumes the receipt under the same chats-row lock.
func (c *Chat) reloadImportedContextLocked(ctx context.Context, digest, key string, anonymize, hasAttachments bool) error {
	store, ok := c.importStore()
	if !ok {
		if digest != "" {
			return ErrContextImportUnavailable
		}
		return nil
	}
	state, err := store.ReadImport(ctx, c.projectID, c.workspaceID, c.chatID)
	if err != nil {
		return ErrContextImportUnavailable
	}
	if state.SummaryConsumed {
		return ErrContextImportConflict
	}
	if state.Digest != "" && (anonymize || hasAttachments) {
		return ErrContextImportPolicy
	}
	if !state.Pending {
		if digest != "" {
			return ErrContextImportConflict
		}
		return nil
	}
	if digest == "" || digest != state.Digest || key != state.APIKeyID {
		return ErrContextImportConflict
	}
	if err := c.validateImportTeam(ctx); err != nil {
		return err
	}
	msgs, err := decodeContext(state.Context)
	if err != nil || len(msgs) == 0 {
		return ErrContextImportUnavailable
	}
	var restored []importMessage
	for _, m := range msgs {
		if m.Compact || m.Attachment || len(m.Files) > 0 || m.PIIPreparedTail != 0 || m.PIIPreparedToolResult {
			return ErrContextImportUnavailable
		}
		content := m.Content
		entry := importMessage{Role: m.Role, Content: &content, ToolCallID: m.ToolCallID}
		for _, call := range m.ToolCalls {
			entry.ToolCalls = append(entry.ToolCalls, importCall{ID: call.ID, Name: call.Name, Arguments: json.RawMessage(call.Arguments)})
		}
		restored = append(restored, entry)
	}
	encoded, err := json.Marshal(restored)
	if err != nil {
		return ErrContextImportUnavailable
	}
	_, verified, err := DecodeImportedContext(encoded)
	if err != nil || verified != digest {
		return ErrContextImportUnavailable
	}
	c.history = cloneMessages(msgs)
	return nil
}

// Imported chat generations are immutable to legacy full-context mutations.
func (c *Chat) guardLegacyContextMutation(ctx context.Context) error {
	store, ok := c.importStore()
	if !ok {
		return nil
	}
	state, err := store.ReadImport(ctx, c.projectID, c.workspaceID, c.chatID)
	if err != nil {
		return ErrContextImportUnavailable
	}
	if state.Digest != "" || state.SummaryConsumed {
		return ErrContextImportConflict
	}
	return nil
}

func (c *Chat) ValidateClientContextSummary(ctx context.Context, model, message string, maxOutput int) error {
	store, ok := c.manager.cfg.ContextStore.(interface {
		SummaryFresh(context.Context, string, string, string) (bool, error)
	})
	if !ok || !c.manager.ContextImportAvailable() {
		return ErrContextImportUnavailable
	}
	fresh, err := store.SummaryFresh(ctx, c.projectID, c.workspaceID, c.chatID)
	if err != nil {
		return ErrContextImportUnavailable
	}
	if !fresh {
		return ErrContextImportConflict
	}
	if c.manager.cfg.PIIService != nil {
		_, err := c.manager.cfg.PIIService.Recover(ctx, pii.Scope{ProjectID: c.projectID, WorkspaceID: c.workspaceID, ChatID: c.chatID}, "")
		if err == nil || !errors.Is(err, pii.ErrNotFound) {
			return ErrContextImportPolicy
		}
	}
	team, err := c.manager.resolver.ResolveTeam(ctx, c.projectID, c.workspaceID, c.chatID)
	if err != nil {
		return ErrContextImportUnavailable
	}
	if team.ID != c.teamID {
		return ErrContextImportPolicy
	}
	if err = c.manager.rt.ValidateContextSummary(ctx, team, model, []orchestrator.Message{{Role: "user", Content: message}}, maxOutput, orchestrator.ClientTurnContextFromContext(ctx)); err != nil {
		return ErrContextImportPolicy
	}
	return nil
}

func (c *Chat) ValidateClientTurnContext(ctx context.Context, value *orchestrator.ClientTurnContext) error {
	team, err := c.manager.resolver.ResolveTeam(ctx, c.projectID, c.workspaceID, c.chatID)
	if err != nil {
		return err
	}
	if team.ID != c.teamID {
		return orchestrator.ErrClientTurnContext
	}
	return orchestrator.ValidateClientTurnContext(team, value)
}
