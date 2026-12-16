package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/gorilla/websocket"
)

const (
	localDelegationMaxFrameBytes       = 1 << 20
	localDelegationMaxMessageBytes     = 128 << 10
	localDelegationMaxAgentBytes       = 128
	localDelegationMaxModelBytes       = 512
	localDelegationBeginTimeout        = 30 * time.Second
	localDelegationReadTimeout         = 2 * time.Minute
	localDelegationWriteTimeout        = 10 * time.Second
	localDelegationPingInterval        = 30 * time.Second
	localDelegationCallTimeout         = 5 * time.Minute
	localDelegationReauthorizeTimeout  = 5 * time.Second
	localDelegationMaxConcurrency      = 16
	localDelegationDefaultPingInterval = localDelegationPingInterval
	localDelegationMinProofBytes       = 32
	localDelegationMaxProofBytes       = 128
	localDelegationTurnProofHeader     = "X-Envai-Turn-Proof"
)

var (
	errLocalDelegationUnavailable = errors.New("local delegation unavailable")
	errLocalDelegationInvalid     = errors.New("local delegation invalid assignment")
)

type localDelegationStarter func(ctx context.Context, c *chat.Chat, message, model string, modelSet bool, delegation *orchestrator.LocalDelegation) (string, error)

type localDelegationTurn interface {
	StartTurnWithLocalDelegation(ctx context.Context, message, model string, modelSet bool, delegation *orchestrator.LocalDelegation) (string, error)
}

var _ localDelegationTurn = (*chat.Chat)(nil)

func defaultLocalDelegationStarter(ctx context.Context, c *chat.Chat, message, model string, modelSet bool, delegation *orchestrator.LocalDelegation) (string, error) {
	starter, ok := any(c).(localDelegationTurn)
	if !ok {
		return "", errLocalDelegationUnavailable
	}
	return starter.StartTurnWithLocalDelegation(ctx, message, model, modelSet, delegation)
}

type localDelegationMemberFrame struct {
	Agent string `json:"agent"`
	Model string `json:"model"`
}

type localDelegationBeginFrame struct {
	Type             string                       `json:"type"`
	Message          string                       `json:"message"`
	Model            json.RawMessage              `json:"model"`
	TurnProof        string                       `json:"turn_proof,omitempty"`
	ShareFinalResult bool                         `json:"share_final_result,omitempty"`
	Members          []localDelegationMemberFrame `json:"members"`
}

type localDelegationDoneFrame struct {
	Type   string          `json:"type"`
	ID     string          `json:"id"`
	Status string          `json:"status"`
	Result json.RawMessage `json:"result,omitempty"`
}

type localDelegationAssignFrame struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Agent string `json:"agent"`
	Model string `json:"model"`
	Task  string `json:"task"`
}

type localDelegationAcceptedFrame struct {
	Type   string `json:"type"`
	TurnID string `json:"turn_id"`
}

type localDelegationErrorFrame struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`
	Code string `json:"code"`
}

func decodeLocalDelegationBegin(raw []byte) (message, model string, modelSet bool, members []localDelegationMemberFrame, turnProof string, shareFinalResult, ok bool) {
	if hasAmbiguousJSONKeys(raw) {
		return "", "", false, nil, "", false, false
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var begin localDelegationBeginFrame
	if err := decoder.Decode(&begin); err != nil {
		return "", "", false, nil, "", false, false
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return "", "", false, nil, "", false, false
	}
	if begin.Type != "begin" || strings.TrimSpace(begin.Message) == "" || len(begin.Message) > localDelegationMaxMessageBytes {
		return "", "", false, nil, "", false, false
	}
	if (begin.ShareFinalResult || begin.TurnProof != "") && !validLocalDelegationTurnProof(begin.TurnProof) {
		return "", "", false, nil, "", false, false
	}
	if len(begin.Model) > 0 {
		if string(begin.Model) == "null" {
			return "", "", false, nil, "", false, false
		}
		if err := json.Unmarshal(begin.Model, &model); err != nil || !validLocalDelegationWireName(model, localDelegationMaxModelBytes) {
			return "", "", false, nil, "", false, false
		}
		modelSet = true
	}
	if len(begin.Members) == 0 || len(begin.Members) > orchestrator.MaxLocalDelegationMembers {
		return "", "", false, nil, "", false, false
	}
	seen := make(map[string]struct{}, len(begin.Members))
	for _, member := range begin.Members {
		if !validLocalDelegationWireName(member.Agent, localDelegationMaxAgentBytes) || !validLocalDelegationWireName(member.Model, localDelegationMaxModelBytes) {
			return "", "", false, nil, "", false, false
		}
		if _, duplicate := seen[member.Agent]; duplicate {
			return "", "", false, nil, "", false, false
		}
		seen[member.Agent] = struct{}{}
	}
	return begin.Message, model, modelSet, begin.Members, begin.TurnProof, begin.ShareFinalResult, true
}

func validLocalDelegationTurnProof(value string) bool {
	if len(value) < localDelegationMinProofBytes || len(value) > localDelegationMaxProofBytes {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

func hasAmbiguousJSONKeys(raw []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var tokens int
	return scanLocalDelegationJSONValue(decoder, &tokens, 0)
}

func scanLocalDelegationJSONValue(decoder *json.Decoder, tokens *int, depth int) bool {
	*tokens += 1
	if *tokens > 10000 || depth > 8 {
		return true
	}
	token, err := decoder.Token()
	if err != nil {
		return true
	}
	delim, isDelim := token.(json.Delim)
	if !isDelim {
		return false
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return true
			}
			key, isString := keyToken.(string)
			if !isString {
				return true
			}
			folded := strings.ToLower(key)
			if _, duplicate := seen[folded]; duplicate {
				return true
			}
			seen[folded] = struct{}{}
			if scanLocalDelegationJSONValue(decoder, tokens, depth+1) {
				return true
			}
		}
		_, err := decoder.Token()
		return err != nil
	case '[':
		for decoder.More() {
			if scanLocalDelegationJSONValue(decoder, tokens, depth+1) {
				return true
			}
		}
		_, err := decoder.Token()
		return err != nil
	default:
		return true
	}
}

func validLocalDelegationWireName(value string, maxBytes int) bool {
	return value != "" && len(value) <= maxBytes && strings.TrimSpace(value) == value
}

func decodeLocalDelegationDone(raw []byte) (localDelegationDoneFrame, bool) {
	if !utf8.Valid(raw) || hasAmbiguousJSONKeys(raw) {
		return localDelegationDoneFrame{}, false
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var frame localDelegationDoneFrame
	if err := decoder.Decode(&frame); err != nil {
		return localDelegationDoneFrame{}, false
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return localDelegationDoneFrame{}, false
	}
	return frame, true
}

func validateLocalDelegationMembers(team orchestrator.TeamDefinition, members []localDelegationMemberFrame) (map[string]string, map[string]orchestrator.LocalDelegationMemberPin, bool) {
	validated := make(map[string]string, len(members))
	pins := make(map[string]orchestrator.LocalDelegationMemberPin, len(members))
	for _, declared := range members {
		member, ok := localDelegationSubagentByName(team, declared.Agent)
		if !ok {
			return nil, nil, false
		}
		model, present, malformed := orchestrator.ClientPlanModel(member.Agent)
		if malformed || !present || model != declared.Model {
			return nil, nil, false
		}
		pin, pinOK := orchestrator.NewLocalDelegationMemberPin(member)
		if !pinOK || pin.Model != model {
			return nil, nil, false
		}
		validated[declared.Agent] = model
		pins[declared.Agent] = pin
	}
	return validated, pins, true
}

func localDelegationSubagentByName(team orchestrator.TeamDefinition, name string) (orchestrator.Member, bool) {
	for _, member := range team.Subagents() {
		if member.Agent.Name == name {
			return member, true
		}
	}
	return orchestrator.Member{}, false
}

type localDelegationCall struct {
	id     string
	agent  string
	model  string
	result chan orchestrator.LocalDelegationResult
}

type localDelegationBroker struct {
	conn         *websocket.Conn
	pingInterval time.Duration
	members      map[string]string
	reauthorize  func(context.Context) error
	ackCtx       context.Context
	callTimeout  time.Duration
	onClose      func()

	writer           chan struct{}
	gate             chan struct{}
	gateOnce         sync.Once
	done             chan struct{}
	doneOnce         sync.Once
	shareFinalResult bool

	mu      sync.Mutex
	pending map[string]*localDelegationCall
}

func newLocalDelegationBroker(conn *websocket.Conn, members map[string]string, reauthorize func(context.Context) error, ackCtx context.Context) *localDelegationBroker {
	return &localDelegationBroker{
		conn:         conn,
		pingInterval: localDelegationDefaultPingInterval,
		members:      members,
		reauthorize:  reauthorize,
		ackCtx:       ackCtx,
		writer:       make(chan struct{}, 1),
		gate:         make(chan struct{}),
		done:         make(chan struct{}),
		pending:      make(map[string]*localDelegationCall),
	}
}

func (b *localDelegationBroker) openGate() {
	b.gateOnce.Do(func() { close(b.gate) })
}

func (b *localDelegationBroker) close() {
	b.doneOnce.Do(func() {
		close(b.done)
		if b.onClose != nil {
			b.onClose()
		}
	})
}

func (b *localDelegationBroker) acquireWriter(ctx context.Context) error {
	select {
	case b.writer <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-b.done:
		return errLocalDelegationUnavailable
	}
}

func (b *localDelegationBroker) releaseWriter() {
	<-b.writer
}

func (b *localDelegationBroker) writeRawLocked(raw []byte) error {
	if err := b.conn.SetWriteDeadline(time.Now().Add(localDelegationWriteTimeout)); err != nil {
		return err
	}
	return b.conn.WriteMessage(websocket.TextMessage, raw)
}

func (b *localDelegationBroker) writeFrame(value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	b.writer <- struct{}{}
	defer b.releaseWriter()
	return b.writeRawLocked(raw)
}

func (b *localDelegationBroker) writeAssign(ctx context.Context, frame localDelegationAssignFrame) error {
	raw, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	select {
	case <-b.done:
		return errLocalDelegationUnavailable
	default:
	}
	select {
	case <-b.gate:
	case <-ctx.Done():
		return ctx.Err()
	case <-b.done:
		return errLocalDelegationUnavailable
	}
	if err := b.acquireWriter(ctx); err != nil {
		return err
	}
	defer b.releaseWriter()
	select {
	case <-b.done:
		return errLocalDelegationUnavailable
	default:
	}
	if err := b.reauthorizeCall(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-b.done:
		return errLocalDelegationUnavailable
	default:
	}
	return b.writeRawLocked(raw)
}

func (b *localDelegationBroker) writeGated(ctx context.Context, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	select {
	case <-b.done:
		return errLocalDelegationUnavailable
	default:
	}
	select {
	case <-b.gate:
	case <-ctx.Done():
		return ctx.Err()
	case <-b.done:
		return errLocalDelegationUnavailable
	}
	if err := b.acquireWriter(ctx); err != nil {
		return err
	}
	defer b.releaseWriter()
	return b.writeRawLocked(raw)
}

func (b *localDelegationBroker) writeErrorFrame(id, code string) {
	_ = b.writeFrame(localDelegationErrorFrame{Type: "error", ID: id, Code: code})
}

func (b *localDelegationBroker) reauthorizeCall(ctx context.Context) error {
	if b.reauthorize == nil {
		return auth.ErrInvalidClaims
	}
	authCtx, cancel := context.WithTimeout(ctx, localDelegationReauthorizeTimeout)
	defer cancel()
	return b.reauthorize(authCtx)
}

func newLocalDelegationID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "ld_" + hex.EncodeToString(raw), nil
}

func (b *localDelegationBroker) Assign(ctx context.Context, assignment orchestrator.LocalDelegationAssignment) (orchestrator.LocalDelegationResult, error) {
	expectedModel, declared := b.members[assignment.Agent]
	if !declared || expectedModel != assignment.Model {
		return orchestrator.LocalDelegationResult{}, errLocalDelegationInvalid
	}
	if len(assignment.Task) == 0 || len(assignment.Task) > orchestrator.MaxLocalDelegationTaskBytes {
		return orchestrator.LocalDelegationResult{}, errLocalDelegationInvalid
	}
	select {
	case <-b.done:
		return orchestrator.LocalDelegationResult{}, errLocalDelegationUnavailable
	default:
	}
	if err := b.reauthorizeCall(ctx); err != nil {
		return orchestrator.LocalDelegationResult{}, err
	}
	callTimeout := b.callTimeout
	if callTimeout <= 0 {
		callTimeout = localDelegationCallTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	b.mu.Lock()
	if len(b.pending) >= localDelegationMaxConcurrency {
		b.mu.Unlock()
		return orchestrator.LocalDelegationResult{}, errLocalDelegationUnavailable
	}
	var call *localDelegationCall
	for range 3 {
		id, err := newLocalDelegationID()
		if err != nil {
			b.mu.Unlock()
			return orchestrator.LocalDelegationResult{}, errLocalDelegationUnavailable
		}
		if _, exists := b.pending[id]; exists {
			continue
		}
		call = &localDelegationCall{id: id, agent: assignment.Agent, model: assignment.Model, result: make(chan orchestrator.LocalDelegationResult, 1)}
		b.pending[id] = call
		break
	}
	b.mu.Unlock()
	if call == nil {
		return orchestrator.LocalDelegationResult{}, errLocalDelegationUnavailable
	}
	defer func() {
		b.mu.Lock()
		delete(b.pending, call.id)
		b.mu.Unlock()
	}()

	frame := localDelegationAssignFrame{Type: "assign", ID: call.id, Agent: assignment.Agent, Model: assignment.Model, Task: assignment.Task}
	if err := b.writeAssign(callCtx, frame); err != nil {
		if ctxErr := callCtx.Err(); ctxErr != nil && ctx.Err() != nil {
			return orchestrator.LocalDelegationResult{}, ctx.Err()
		}
		return orchestrator.LocalDelegationResult{}, err
	}
	select {
	case result := <-call.result:
		if err := callCtx.Err(); err != nil {
			return orchestrator.LocalDelegationResult{}, err
		}
		return result, nil
	case <-callCtx.Done():
		return orchestrator.LocalDelegationResult{}, callCtx.Err()
	case <-b.done:
		return orchestrator.LocalDelegationResult{}, errLocalDelegationUnavailable
	}
}

func (b *localDelegationBroker) routeDone(frame localDelegationDoneFrame) bool {
	result := orchestrator.LocalDelegationResult{Status: frame.Status}
	if b.shareFinalResult && frame.Status == orchestrator.LocalDelegationCompletedStatus {
		if json.Unmarshal(frame.Result, &result.FinalText) != nil || strings.TrimSpace(result.FinalText) == "" || len(result.FinalText) > orchestrator.MaxLocalDelegationResultBytes {
			return false
		}
	} else if frame.Result != nil {
		return false
	}
	select {
	case <-b.done:
		return false
	default:
	}
	b.mu.Lock()
	call, ok := b.pending[frame.ID]
	b.mu.Unlock()
	if !ok {
		return false
	}
	ackCtx := b.ackCtx
	if ackCtx == nil {
		ackCtx = context.Background()
	}
	if err := b.reauthorizeCall(ackCtx); err != nil {
		return false
	}
	b.mu.Lock()
	current, stillPending := b.pending[frame.ID]
	if !stillPending || current != call {
		b.mu.Unlock()
		return false
	}
	delete(b.pending, frame.ID)
	b.mu.Unlock()
	select {
	case call.result <- result:
	default:
	}
	return true
}

func (b *localDelegationBroker) pingLoop() {
	interval := b.pingInterval
	if interval <= 0 {
		interval = localDelegationPingInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-b.done:
			return
		case <-ticker.C:
			select {
			case b.writer <- struct{}{}:
			case <-b.done:
				return
			}
			var err error
			if err = b.conn.SetWriteDeadline(time.Now().Add(localDelegationWriteTimeout)); err == nil {
				err = b.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(localDelegationWriteTimeout))
			}
			b.releaseWriter()
			if err != nil {
				return
			}
		}
	}
}

func (b *localDelegationBroker) watchDetach(parent context.Context, events <-chan orchestrator.Event, turnID string) {
	for {
		select {
		case <-parent.Done():
			_ = b.conn.Close()
			return
		case <-b.done:
			return
		case event, ok := <-events:
			if !ok {
				_ = b.conn.Close()
				return
			}
			if isClientInferenceTerminal(event, turnID) {
				_ = b.conn.Close()
				return
			}
		}
	}
}

func (b *localDelegationBroker) serve(parent context.Context, events <-chan orchestrator.Event, turnID string) {
	b.conn.SetReadLimit(localDelegationMaxFrameBytes)
	_ = b.conn.SetReadDeadline(time.Now().Add(localDelegationReadTimeout))
	b.conn.SetPongHandler(func(string) error {
		return b.conn.SetReadDeadline(time.Now().Add(localDelegationReadTimeout))
	})
	go b.pingLoop()
	go b.watchDetach(parent, events, turnID)
	defer b.close()
	for {
		messageType, raw, err := b.conn.ReadMessage()
		if err != nil {
			return
		}
		if messageType != websocket.TextMessage {
			b.writeErrorFrame("", "invalid_request")
			return
		}
		frame, ok := decodeLocalDelegationDone(raw)
		if !ok || frame.Type != "done" || frame.ID == "" || (frame.Status != orchestrator.LocalDelegationCompletedStatus && frame.Status != orchestrator.LocalDelegationFailedStatus) {
			b.writeErrorFrame("", "invalid_request")
			return
		}
		if !b.routeDone(frame) {
			b.writeErrorFrame(frame.ID, "invalid_assignment")
			return
		}
	}
}

func (a *api) localDelegationReauthorize(identity auth.Identity, target auth.ChatTarget) func(context.Context) error {
	return func(ctx context.Context) error {
		if !auth.HasReauthorization(ctx) {
			return auth.ErrInvalidClaims
		}
		current, ok := auth.IdentityFromContext(ctx)
		if !ok || current.ProjectID != identity.ProjectID || current.KeyID != identity.KeyID || current.TokenHash != identity.TokenHash {
			return auth.ErrInvalidClaims
		}
		if err := auth.Reauthorize(ctx); err != nil {
			return err
		}
		if a.authDB == nil {
			return auth.ErrDatabase
		}
		fresh, err := a.authDB.ResolveChatTarget(ctx, target.ChatID, identity.ProjectID)
		if err != nil {
			return err
		}
		if fresh != target {
			return auth.ErrChatNotFound
		}
		return nil
	}
}

func localDelegationAdmissionCode(err error) string {
	var denial *chat.BillingDenied
	switch {
	case errors.As(err, &denial):
		return "billing_denied"
	case errors.Is(err, chat.ErrTurnInProgress):
		return "turn_in_progress"
	case errors.Is(err, chat.ErrLocalDelegationUnavailable), errors.Is(err, chat.ErrInvalidMessage):
		return "invalid_request"
	case errors.Is(err, orchestrator.ErrUnknownModel), errors.Is(err, orchestrator.ErrModelUnavailable), errors.Is(err, orchestrator.ErrModelIncompatible), errors.Is(err, orchestrator.ErrModelCatalogUnavailable), errors.Is(err, orchestrator.ErrStrictModelUnavailable):
		return "model_unavailable"
	case errors.Is(err, chat.ErrBillingUnavailable):
		return "billing_unavailable"
	case errors.Is(err, auth.ErrKeyRevoked), errors.Is(err, auth.ErrKeyExpired), errors.Is(err, auth.ErrTokenExpired), errors.Is(err, auth.ErrProjectUnavailable), errors.Is(err, auth.ErrKeyNotFound), errors.Is(err, auth.ErrKeyHashMismatch), errors.Is(err, auth.ErrKeyProjectMismatch), errors.Is(err, auth.ErrInvalidClaims):
		return "unauthorized"
	case errors.Is(err, auth.ErrDatabase):
		return "session_unavailable"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "cancelled"
	default:
		return "session_unavailable"
	}
}

func localDelegationModelCode(err error) string {
	_ = err
	return "model_unavailable"
}

func hasLocalDelegationURLCredential(r *http.Request) bool {
	query := r.URL.Query()
	for _, key := range []string{"token", "access_token", "api_key", "bearer"} {
		if query.Has(key) {
			return true
		}
	}
	return false
}

func (a *api) localDelegationChat(w http.ResponseWriter, r *http.Request) {
	version, ok := negotiate(w, r, false)
	if !ok {
		return
	}
	if !protocol.NativeTasksRequested(r, version) {
		writeErrorCode(w, http.StatusUnprocessableEntity, "validation_error", "native_tasks_required", "native-tasks-v1 extension is required")
		return
	}
	if len(r.Header[http.CanonicalHeaderKey("Origin")]) > 0 {
		writeError(w, http.StatusForbidden, "forbidden", "browser origin not allowed")
		return
	}
	if hasLocalDelegationURLCredential(r) {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}
	identity, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	c, ok := a.loadChat(w, r, target, true)
	if !ok {
		return
	}
	if a.startLocalDelegation == nil {
		writeError(w, http.StatusServiceUnavailable, "server_error", "local delegation unavailable")
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:   4096,
		WriteBufferSize:  4096,
		HandshakeTimeout: 10 * time.Second,
		CheckOrigin: func(request *http.Request) bool {
			return request.Header.Get("Origin") == ""
		},
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	conn.SetReadLimit(localDelegationMaxFrameBytes)
	if err := conn.SetReadDeadline(time.Now().Add(localDelegationBeginTimeout)); err != nil {
		return
	}
	messageType, raw, err := conn.ReadMessage()
	if err != nil || messageType != websocket.TextMessage {
		return
	}
	message, model, modelSet, declaredMembers, turnProof, shareFinalResult, valid := decodeLocalDelegationBegin(raw)
	startedTurnID := ""
	broker := newLocalDelegationBroker(conn, nil, a.localDelegationReauthorize(identity, target), r.Context())
	broker.onClose = func() { c.RevokeLocalDelegationTurnProof(startedTurnID) }
	defer broker.close()
	if !valid {
		broker.writeErrorFrame("", "invalid_request")
		return
	}
	team, err := a.boundTeam(r.Context(), target)
	if err != nil {
		broker.writeErrorFrame("", "session_unavailable")
		return
	}
	members, pins, membersOK := validateLocalDelegationMembers(team, declaredMembers)
	if !membersOK {
		broker.writeErrorFrame("", "invalid_request")
		return
	}
	broker.members = members
	broker.shareFinalResult = shareFinalResult
	if modelSet {
		if err := a.validateModelSelection(r.Context(), model); err != nil {
			broker.writeErrorFrame("", localDelegationModelCode(err))
			return
		}
	}
	events, unsubscribe := c.Subscribe()
	defer unsubscribe()
	var turnProofHash [sha256.Size]byte
	turnProofBound := turnProof != ""
	if turnProofBound {
		turnProofHash = sha256.Sum256([]byte(turnProof))
	}
	delegation := &orchestrator.LocalDelegation{Callback: broker, TeamID: team.ID, Members: members, Pins: pins, TurnProofHash: turnProofHash, TurnProofBound: turnProofBound, ShareFinalResult: shareFinalResult}
	turnID, err := a.startLocalDelegation(r.Context(), c, message, model, modelSet, delegation)
	if err != nil {
		broker.writeErrorFrame("", localDelegationAdmissionCode(err))
		return
	}
	if turnID == "" {
		broker.writeErrorFrame("", "session_unavailable")
		return
	}
	if c.TurnInProgress() && c.TurnID() != turnID {
		broker.writeErrorFrame("", "session_unavailable")
		return
	}
	startedTurnID = turnID
	if err := broker.writeFrame(localDelegationAcceptedFrame{Type: "accepted", TurnID: turnID}); err != nil {
		return
	}
	broker.openGate()
	broker.serve(r.Context(), events, turnID)
}
