package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/gorilla/websocket"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	clientInferenceSimulationEnv             = "SMIDJA_PLAN_SIMULATION_ENABLED"
	clientInferenceSimulationProjectEnv      = "SMIDJA_PLAN_SIMULATION_PROJECT_ID"
	clientInferenceSimulationDeviceSHA256Env = "SMIDJA_PLAN_SIMULATION_DEVICE_SHA256"
	clientInferenceSimulatorDeviceHeader     = "X-Envai-Simulator-Device"
)

const (
	clientInferenceMaxFrameBytes      = 1 << 20
	clientInferenceMaxAggregateBytes  = 1 << 20
	clientInferenceMaxFrames          = 1024
	clientInferenceMaxDeltaFrames     = clientInferenceMaxFrames - 1
	clientInferenceBeginTimeout       = 30 * time.Second
	clientInferenceReadTimeout        = 2 * time.Minute
	clientInferenceWriteTimeout       = 10 * time.Second
	clientInferencePingInterval       = 30 * time.Second
	clientInferenceCallTimeout        = 5 * time.Minute
	clientInferenceReauthorizeTimeout = 5 * time.Second
	clientInferenceMaxConcurrency     = 64
	clientInferenceDeltaBuffer        = 64
)

var errClientInferenceUnavailable = errors.New("client inference unavailable")

type clientInferenceAuthError struct {
	Code string
}

func (e *clientInferenceAuthError) Error() string {
	return fmt.Sprintf("client inference: %s", e.Code)
}

var clientInferenceErrorCodes = map[string]struct{}{
	"session_unavailable": {},
	"model_unavailable":   {},
	"plan_exhausted":      {},
	"client_unavailable":  {},
	"malformed_response":  {},
	"incomplete_response": {},
	"cancelled":           {},
	"invalid_request":     {},
}

type clientInferenceStarter func(ctx context.Context, c *chat.Chat, message, rootSource, rootModel string, provider orchestrator.StreamingProvider) (string, error)

type clientInferenceTurn interface {
	StartTurnWithClientInference(ctx context.Context, message, rootSource, rootModel string, provider orchestrator.StreamingProvider) (string, error)
}

var _ clientInferenceTurn = (*chat.Chat)(nil)

func defaultClientInferenceStarter(ctx context.Context, c *chat.Chat, message, rootSource, rootModel string, provider orchestrator.StreamingProvider) (string, error) {
	starter, ok := any(c).(clientInferenceTurn)
	if !ok {
		return "", errClientInferenceUnavailable
	}
	return starter.StartTurnWithClientInference(ctx, message, rootSource, rootModel, provider)
}

type clientInferenceSimulatorSettings struct {
	projectID string
	digests   [][32]byte
}

func validClientInferenceProjectID(value string) bool {
	if !strings.HasPrefix(value, "prj_") {
		return false
	}
	rest := value[len("prj_"):]
	if len(rest) != auth.TokenULIDLength || rest[0] > '7' {
		return false
	}
	for _, character := range rest {
		if !strings.ContainsRune("0123456789ABCDEFGHJKMNPQRSTVWXYZ", character) {
			return false
		}
	}
	return true
}

func parseClientInferenceDeviceDigests(raw string) ([][32]byte, bool) {
	if raw == "" {
		return nil, false
	}
	parts := strings.Split(raw, ",")
	digests := make([][32]byte, 0, len(parts))
	for _, part := range parts {
		if len(part) != 64 {
			return nil, false
		}
		decoded, err := hex.DecodeString(part)
		if err != nil || len(decoded) != sha256.Size || hex.EncodeToString(decoded) != part {
			return nil, false
		}
		var digest [32]byte
		copy(digest[:], decoded)
		digests = append(digests, digest)
	}
	if len(digests) == 0 {
		return nil, false
	}
	return digests, true
}

func clientInferenceSimulatorConfig() (clientInferenceSimulatorSettings, bool) {
	if os.Getenv(clientInferenceSimulationEnv) != "true" {
		return clientInferenceSimulatorSettings{}, false
	}
	projectID := os.Getenv(clientInferenceSimulationProjectEnv)
	if !validClientInferenceProjectID(projectID) {
		return clientInferenceSimulatorSettings{}, false
	}
	digests, ok := parseClientInferenceDeviceDigests(os.Getenv(clientInferenceSimulationDeviceSHA256Env))
	if !ok {
		return clientInferenceSimulatorSettings{}, false
	}
	return clientInferenceSimulatorSettings{projectID: projectID, digests: digests}, true
}

func clientInferenceEnabled() bool {
	_, ok := clientInferenceSimulatorConfig()
	return ok
}

func simulatorDeviceAuthorized(r *http.Request, digests [][32]byte) bool {
	values, ok := r.Header[http.CanonicalHeaderKey(clientInferenceSimulatorDeviceHeader)]
	if !ok || len(values) != 1 {
		return false
	}
	value := values[0]
	if len(value) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(decoded) != 32 || base64.RawURLEncoding.EncodeToString(decoded) != value {
		return false
	}
	digest := sha256.Sum256([]byte(value))
	matched := false
	for _, allowed := range digests {
		if subtle.ConstantTimeCompare(digest[:], allowed[:]) == 1 {
			matched = true
		}
	}
	return matched
}

func mapClientInferenceAuthError(err error) error {
	switch {
	case errors.Is(err, auth.ErrDatabase):
		return &clientInferenceAuthError{Code: "auth_unavailable"}
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, auth.ErrKeyRevoked), errors.Is(err, auth.ErrKeyExpired), errors.Is(err, auth.ErrTokenExpired), errors.Is(err, auth.ErrKeyNotFound), errors.Is(err, auth.ErrKeyProjectMismatch), errors.Is(err, auth.ErrKeyHashMismatch), errors.Is(err, auth.ErrProjectUnavailable), errors.Is(err, auth.ErrChatNotFound), errors.Is(err, auth.ErrInvalidClaims):
		return &clientInferenceAuthError{Code: "key_revoked"}
	default:
		return &clientInferenceAuthError{Code: "auth_unavailable"}
	}
}

type clientInferenceBegin struct {
	Type       string          `json:"type"`
	Mode       string          `json:"mode"`
	Message    string          `json:"message"`
	RootSource string          `json:"root_source"`
	RootModel  json.RawMessage `json:"root_model"`
}

func decodeClientInferenceBegin(raw []byte) (message, rootSource, rootModel string, modelSet, ok bool) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var begin clientInferenceBegin
	if err := decoder.Decode(&begin); err != nil {
		return "", "", "", false, false
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err == nil {
		return "", "", "", false, false
	}
	if begin.Type != "begin" || begin.Mode != "simulation" || strings.TrimSpace(begin.Message) == "" {
		return "", "", "", false, false
	}
	if begin.RootSource != "project" && begin.RootSource != "chatgpt_plan" {
		return "", "", "", false, false
	}
	if len(begin.RootModel) > 0 {
		if string(begin.RootModel) == "null" {
			return "", "", "", false, false
		}
		if err := json.Unmarshal(begin.RootModel, &rootModel); err != nil || rootModel == "" || strings.TrimSpace(rootModel) != rootModel {
			return "", "", "", false, false
		}
		modelSet = true
	}
	return begin.Message, begin.RootSource, rootModel, modelSet, true
}

type clientInferenceClientFrame struct {
	Type         string                    `json:"type"`
	ID           string                    `json:"id"`
	Delta        string                    `json:"delta"`
	Text         string                    `json:"text"`
	ToolCalls    []clientInferenceToolCall `json:"tool_calls"`
	InputTokens  *int                      `json:"input_tokens"`
	OutputTokens *int                      `json:"output_tokens"`
	Code         string                    `json:"code"`
}

type clientInferenceToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type clientInferenceMessage struct {
	Role       string                    `json:"role"`
	Content    string                    `json:"content"`
	ToolCalls  []clientInferenceToolCall `json:"tool_calls,omitempty"`
	ToolCallID string                    `json:"tool_call_id,omitempty"`
}

type clientInferenceTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type clientInferenceInferFrame struct {
	Type     string                   `json:"type"`
	ID       string                   `json:"id"`
	Model    string                   `json:"model"`
	Messages []clientInferenceMessage `json:"messages"`
	Tools    []clientInferenceTool    `json:"tools"`
}

type clientInferenceAcceptedFrame struct {
	Type   string `json:"type"`
	TurnID string `json:"turn_id"`
}

type clientInferenceCancelFrame struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type clientInferenceErrorFrame struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`
	Code string `json:"code"`
}

type clientInferenceTerminal struct {
	text         string
	toolCalls    []orchestrator.ToolCall
	inputTokens  int
	outputTokens int
	code         string
}

type clientInferenceCallEvent struct {
	delta    string
	terminal *clientInferenceTerminal
}

type clientInferenceCall struct {
	id             string
	model          string
	tools          []orchestrator.Tool
	ctx            context.Context
	events         chan clientInferenceCallEvent
	aggregateBytes int
	frameCount     int
}

type clientInferenceBroker struct {
	conn         *websocket.Conn
	pingInterval time.Duration
	writeMu      sync.Mutex
	gate         chan struct{}
	gateOnce     sync.Once
	done         chan struct{}
	doneOnce     sync.Once
	mu           sync.Mutex
	pending      map[string]*clientInferenceCall
}

func newClientInferenceBroker(conn *websocket.Conn) *clientInferenceBroker {
	return newClientInferenceBrokerWithPingInterval(conn, clientInferencePingInterval)
}

func newClientInferenceBrokerWithPingInterval(conn *websocket.Conn, interval time.Duration) *clientInferenceBroker {
	if interval <= 0 {
		interval = clientInferencePingInterval
	}
	return &clientInferenceBroker{conn: conn, pingInterval: interval, gate: make(chan struct{}), done: make(chan struct{}), pending: map[string]*clientInferenceCall{}}
}

func (b *clientInferenceBroker) openGate() {
	b.gateOnce.Do(func() { close(b.gate) })
}

func (b *clientInferenceBroker) close() {
	b.doneOnce.Do(func() { close(b.done) })
}

func (b *clientInferenceBroker) writeFrame(value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	if err := b.conn.SetWriteDeadline(time.Now().Add(clientInferenceWriteTimeout)); err != nil {
		return err
	}
	return b.conn.WriteMessage(websocket.TextMessage, raw)
}

func (b *clientInferenceBroker) writeGated(ctx context.Context, value any) error {
	select {
	case <-b.done:
		return errClientInferenceUnavailable
	default:
	}
	select {
	case <-b.gate:
	case <-ctx.Done():
		return ctx.Err()
	case <-b.done:
		return errClientInferenceUnavailable
	}
	return b.writeFrame(value)
}

func (b *clientInferenceBroker) writeErrorFrame(id, code string) {
	_ = b.writeFrame(clientInferenceErrorFrame{Type: "error", ID: id, Code: code})
}

func (b *clientInferenceBroker) sendCancel(id string) {
	_ = b.writeFrame(clientInferenceCancelFrame{Type: "cancel", ID: id})
}

func newClientInferenceID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "inf_" + hex.EncodeToString(raw), nil
}

func (b *clientInferenceBroker) register(ctx context.Context, model string, tools []orchestrator.Tool) (*clientInferenceCall, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.pending) >= clientInferenceMaxConcurrency {
		return nil, &clientInferenceProviderError{Code: "client_unavailable"}
	}
	for range 3 {
		id, err := newClientInferenceID()
		if err != nil {
			return nil, &clientInferenceProviderError{Code: "client_unavailable"}
		}
		if _, exists := b.pending[id]; exists {
			continue
		}
		call := &clientInferenceCall{id: id, model: model, tools: tools, ctx: ctx, events: make(chan clientInferenceCallEvent, clientInferenceDeltaBuffer)}
		b.pending[id] = call
		return call, nil
	}
	return nil, &clientInferenceProviderError{Code: "client_unavailable"}
}

func (b *clientInferenceBroker) lookup(id string) *clientInferenceCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pending[id]
}

func (b *clientInferenceBroker) complete(call *clientInferenceCall, terminal *clientInferenceTerminal) {
	b.mu.Lock()
	if current, ok := b.pending[call.id]; !ok || current != call {
		b.mu.Unlock()
		return
	}
	delete(b.pending, call.id)
	b.mu.Unlock()
	select {
	case call.events <- clientInferenceCallEvent{terminal: terminal}:
	case <-b.done:
	case <-call.ctx.Done():
	}
}

func clientInferenceClientResultBytes(frame clientInferenceClientFrame) int {
	total := len(frame.Text)
	for _, toolCall := range frame.ToolCalls {
		total += len(toolCall.ID) + len(toolCall.Name) + len(toolCall.Arguments)
	}
	return total
}

func clientInferenceTerminalBytes(terminal *clientInferenceTerminal) int {
	total := len(terminal.text)
	for _, toolCall := range terminal.toolCalls {
		total += len(toolCall.ID) + len(toolCall.Name) + len(toolCall.Arguments)
	}
	return total
}

func (b *clientInferenceBroker) route(frame clientInferenceClientFrame) bool {
	switch frame.Type {
	case "stop":
		return true
	case "begin":
		b.writeErrorFrame("", "invalid_request")
		return true
	case "delta", "result", "error":
		if frame.ID == "" {
			b.writeErrorFrame("", "invalid_request")
			return true
		}
		call := b.lookup(frame.ID)
		if call == nil {
			return false
		}
		switch frame.Type {
		case "delta":
			if frame.Delta != "" {
				if call.frameCount >= clientInferenceMaxDeltaFrames || call.aggregateBytes+len(frame.Delta) > clientInferenceMaxAggregateBytes {
					b.complete(call, &clientInferenceTerminal{code: "malformed_response"})
					return false
				}
				call.frameCount++
				call.aggregateBytes += len(frame.Delta)
				select {
				case call.events <- clientInferenceCallEvent{delta: frame.Delta}:
				case <-b.done:
					return true
				case <-call.ctx.Done():
				}
			}
		case "result":
			if call.frameCount >= clientInferenceMaxFrames || call.aggregateBytes+clientInferenceClientResultBytes(frame) > clientInferenceMaxAggregateBytes {
				b.complete(call, &clientInferenceTerminal{code: "malformed_response"})
				return false
			}
			call.frameCount++
			terminal, code := validateClientInferenceResult(call.tools, frame)
			if code != "" {
				terminal = &clientInferenceTerminal{code: code}
			}
			b.complete(call, terminal)
		case "error":
			if call.frameCount >= clientInferenceMaxFrames {
				b.complete(call, &clientInferenceTerminal{code: "malformed_response"})
				return false
			}
			call.frameCount++
			code := frame.Code
			if _, ok := clientInferenceErrorCodes[code]; !ok {
				code = "invalid_request"
			}
			b.complete(call, &clientInferenceTerminal{code: code})
		}
		return false
	default:
		if frame.ID != "" {
			if call := b.lookup(frame.ID); call != nil {
				b.complete(call, &clientInferenceTerminal{code: "invalid_request"})
			}
			return false
		}
		b.writeErrorFrame("", "invalid_request")
		return true
	}
}

func decodeClientInferenceClientFrame(raw []byte) (clientInferenceClientFrame, bool) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var frame clientInferenceClientFrame
	if err := decoder.Decode(&frame); err != nil {
		return clientInferenceClientFrame{}, false
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err == nil {
		return clientInferenceClientFrame{}, false
	}
	return frame, true
}

func validateClientInferenceResult(tools []orchestrator.Tool, frame clientInferenceClientFrame) (*clientInferenceTerminal, string) {
	if frame.InputTokens == nil || frame.OutputTokens == nil || *frame.InputTokens < 0 || *frame.OutputTokens < 0 {
		return nil, "malformed_response"
	}
	parameters := map[string]map[string]any{}
	for _, tool := range tools {
		parameters[tool.Name] = tool.Parameters
	}
	seen := map[string]struct{}{}
	toolCalls := make([]orchestrator.ToolCall, 0, len(frame.ToolCalls))
	for _, toolCall := range frame.ToolCalls {
		if toolCall.ID == "" {
			return nil, "malformed_response"
		}
		if _, duplicate := seen[toolCall.ID]; duplicate {
			return nil, "malformed_response"
		}
		seen[toolCall.ID] = struct{}{}
		schema, known := parameters[toolCall.Name]
		if !known {
			return nil, "malformed_response"
		}
		var arguments map[string]any
		if err := json.Unmarshal([]byte(toolCall.Arguments), &arguments); err != nil || arguments == nil {
			return nil, "malformed_response"
		}
		if len(schema) > 0 {
			if err := validateClientInferenceArguments(schema, arguments); err != nil {
				return nil, "malformed_response"
			}
		}
		toolCalls = append(toolCalls, orchestrator.ToolCall{ID: toolCall.ID, Name: toolCall.Name, Arguments: toolCall.Arguments})
	}
	if frame.Text == "" && len(toolCalls) == 0 {
		return nil, "incomplete_response"
	}
	return &clientInferenceTerminal{text: frame.Text, toolCalls: toolCalls, inputTokens: *frame.InputTokens, outputTokens: *frame.OutputTokens}, ""
}

func validateClientInferenceArguments(schema map[string]any, arguments map[string]any) error {
	raw, err := json.Marshal(schema)
	if err != nil {
		return err
	}
	document, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		return err
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("atp://client-inference-tool.json", document); err != nil {
		return err
	}
	compiled, err := compiler.Compile("atp://client-inference-tool.json")
	if err != nil {
		return err
	}
	return compiled.Validate(arguments)
}

type clientInferenceProviderError struct {
	Code string
}

func (e *clientInferenceProviderError) Error() string {
	return fmt.Sprintf("client inference: %s", e.Code)
}

type clientInferenceProvider struct {
	broker             *clientInferenceBroker
	reauthorize        func(context.Context) error
	callTimeout        time.Duration
	reauthorizeTimeout time.Duration
}

func (p *clientInferenceProvider) reauthorizeInfer(ctx context.Context) error {
	if p.reauthorize == nil {
		return &clientInferenceAuthError{Code: "auth_unavailable"}
	}
	reauthorizeTimeout := p.reauthorizeTimeout
	if reauthorizeTimeout <= 0 {
		reauthorizeTimeout = clientInferenceReauthorizeTimeout
	}
	authCtx, cancel := context.WithTimeout(ctx, reauthorizeTimeout)
	defer cancel()
	if err := p.reauthorize(authCtx); err != nil {
		return mapClientInferenceAuthError(err)
	}
	return nil
}

var _ orchestrator.StreamingProvider = (*clientInferenceProvider)(nil)

func (p *clientInferenceProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	return p.ChatStream(ctx, model, messages, tools, nil)
}

func (p *clientInferenceProvider) ChatStream(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool, onDelta func(delta string) error) (orchestrator.ProviderResponse, error) {
	callTimeout := p.callTimeout
	if callTimeout <= 0 {
		callTimeout = clientInferenceCallTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if err := p.reauthorizeInfer(callCtx); err != nil {
		p.broker.close()
		if p.broker.conn != nil {
			_ = p.broker.conn.Close()
		}
		return orchestrator.ProviderResponse{}, err
	}
	call, err := p.broker.register(callCtx, model, tools)
	if err != nil {
		return orchestrator.ProviderResponse{}, err
	}
	defer func() {
		p.broker.mu.Lock()
		delete(p.broker.pending, call.id)
		p.broker.mu.Unlock()
	}()
	infer := buildClientInferenceInfer(call.id, model, messages, tools)
	if err := p.broker.writeGated(callCtx, infer); err != nil {
		if ctxErr := callCtx.Err(); ctxErr != nil {
			return orchestrator.ProviderResponse{}, ctxErr
		}
		return orchestrator.ProviderResponse{}, err
	}
	var accumulated strings.Builder
	frameCount := 0
	for {
		select {
		case event := <-call.events:
			frameCount++
			if frameCount > clientInferenceMaxFrames {
				return orchestrator.ProviderResponse{}, &clientInferenceProviderError{Code: "malformed_response"}
			}
			if event.terminal != nil {
				if event.terminal.code != "" {
					return orchestrator.ProviderResponse{}, &clientInferenceProviderError{Code: event.terminal.code}
				}
				if accumulated.Len()+clientInferenceTerminalBytes(event.terminal) > clientInferenceMaxAggregateBytes {
					return orchestrator.ProviderResponse{}, &clientInferenceProviderError{Code: "malformed_response"}
				}
				content := event.terminal.text
				if content == "" {
					content = accumulated.String()
				}
				inputTokens := event.terminal.inputTokens
				outputTokens := event.terminal.outputTokens
				return orchestrator.ProviderResponse{
					Message:              orchestrator.AssistantMessage{Role: "assistant", Content: content, ToolCalls: event.terminal.toolCalls},
					PromptTokens:         inputTokens,
					CompletionTokens:     outputTokens,
					Model:                model,
					InputTokensObserved:  &inputTokens,
					OutputTokensObserved: &outputTokens,
				}, nil
			}
			if accumulated.Len()+len(event.delta) > clientInferenceMaxAggregateBytes {
				return orchestrator.ProviderResponse{}, &clientInferenceProviderError{Code: "malformed_response"}
			}
			accumulated.WriteString(event.delta)
			if onDelta != nil {
				if err := onDelta(event.delta); err != nil {
					return orchestrator.ProviderResponse{}, err
				}
			}
		case <-callCtx.Done():
			p.broker.sendCancel(call.id)
			return orchestrator.ProviderResponse{}, callCtx.Err()
		case <-p.broker.done:
			if ctxErr := callCtx.Err(); ctxErr != nil {
				return orchestrator.ProviderResponse{}, ctxErr
			}
			return orchestrator.ProviderResponse{}, &clientInferenceProviderError{Code: "client_unavailable"}
		}
	}
}

func buildClientInferenceInfer(id, model string, messages []orchestrator.Message, tools []orchestrator.Tool) clientInferenceInferFrame {
	wireMessages := make([]clientInferenceMessage, 0, len(messages))
	for _, message := range messages {
		wire := clientInferenceMessage{Role: message.Role, Content: message.Content, ToolCallID: message.ToolCallID}
		if len(message.ToolCalls) > 0 {
			wire.ToolCalls = make([]clientInferenceToolCall, 0, len(message.ToolCalls))
			for _, toolCall := range message.ToolCalls {
				wire.ToolCalls = append(wire.ToolCalls, clientInferenceToolCall{ID: toolCall.ID, Name: toolCall.Name, Arguments: toolCall.Arguments})
			}
		}
		wireMessages = append(wireMessages, wire)
	}
	wireTools := make([]clientInferenceTool, 0, len(tools))
	for _, tool := range tools {
		parameters := tool.Parameters
		if parameters == nil {
			parameters = map[string]any{}
		}
		wireTools = append(wireTools, clientInferenceTool{Name: tool.Name, Description: tool.Description, Parameters: parameters})
	}
	return clientInferenceInferFrame{Type: "infer", ID: id, Model: model, Messages: wireMessages, Tools: wireTools}
}

func clientInferenceAdmissionCode(err error) string {
	var denial *chat.BillingDenied
	switch {
	case errors.As(err, &denial):
		return "plan_exhausted"
	case errors.Is(err, chat.ErrClientInferenceUnavailable):
		return "invalid_request"
	case errors.Is(err, orchestrator.ErrUnknownModel), errors.Is(err, orchestrator.ErrModelUnavailable), errors.Is(err, orchestrator.ErrModelIncompatible), errors.Is(err, orchestrator.ErrModelCatalogUnavailable):
		return "model_unavailable"
	case errors.Is(err, chat.ErrInvalidMessage):
		return "invalid_request"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	default:
		return "session_unavailable"
	}
}

func hasClientInferenceURLCredential(r *http.Request) bool {
	query := r.URL.Query()
	for _, key := range []string{"token", "access_token", "api_key", "bearer"} {
		if query.Has(key) {
			return true
		}
	}
	return false
}

func (b *clientInferenceBroker) pingLoop() {
	interval := b.pingInterval
	if interval <= 0 {
		interval = clientInferencePingInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-b.done:
			return
		case <-ticker.C:
			b.writeMu.Lock()
			var err error
			if err = b.conn.SetWriteDeadline(time.Now().Add(clientInferenceWriteTimeout)); err == nil {
				err = b.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(clientInferenceWriteTimeout))
			}
			b.writeMu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

func isClientInferenceTerminal(event orchestrator.Event, turnID string) bool {
	if turnID == "" {
		return false
	}
	if event.TurnID == nil || *event.TurnID != turnID {
		return false
	}
	switch event.Type {
	case orchestrator.EventTurnCompleted, orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed:
		return true
	default:
		return false
	}
}

func (b *clientInferenceBroker) watchDetach(parent context.Context, events <-chan orchestrator.Event, turnID string, wasActive bool) {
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
			if wasActive && isClientInferenceTerminal(event, turnID) {
				_ = b.conn.Close()
				return
			}
		}
	}
}

func (b *clientInferenceBroker) serve(parent context.Context, events <-chan orchestrator.Event, turnID string, wasActive bool) {
	b.conn.SetReadLimit(clientInferenceMaxFrameBytes)
	_ = b.conn.SetReadDeadline(time.Now().Add(clientInferenceReadTimeout))
	b.conn.SetPongHandler(func(string) error {
		return b.conn.SetReadDeadline(time.Now().Add(clientInferenceReadTimeout))
	})
	go b.pingLoop()
	go b.watchDetach(parent, events, turnID, wasActive)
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
		frame, ok := decodeClientInferenceClientFrame(raw)
		if !ok {
			b.writeErrorFrame("", "invalid_request")
			return
		}
		if b.route(frame) {
			return
		}
	}
}

func (a *api) clientInferenceReauthorize(identity auth.Identity, target auth.ChatTarget) func(context.Context) error {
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

func liveClientInferenceEnabled() bool {
	value := os.Getenv("ENVAI_CLIENT_INFERENCE_RELAY_ENABLED")
	return value == "" || value == "true"
}

func (a *api) clientInferenceLiveChat(w http.ResponseWriter, r *http.Request) {
	a.serveClientInference(w, r, true)
}

func (a *api) clientInferenceChat(w http.ResponseWriter, r *http.Request) {
	a.serveClientInference(w, r, false)
}

func (a *api) serveClientInference(w http.ResponseWriter, r *http.Request, live bool) {
	config, configured := clientInferenceSimulatorConfig()
	if (live && !liveClientInferenceEnabled()) || (!live && !configured) {
		writeError(w, http.StatusNotFound, "not_found", "not found")
		return
	}
	if _, ok := negotiate(w, r, false); !ok {
		return
	}
	if len(r.Header[http.CanonicalHeaderKey("Origin")]) > 0 {
		writeError(w, http.StatusForbidden, "forbidden", "browser origin not allowed")
		return
	}
	if hasClientInferenceURLCredential(r) {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "missing bearer token")
		return
	}
	if !live && !simulatorDeviceAuthorized(r, config.digests) {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "simulator device authentication required")
		return
	}
	identity, target, ok := a.authorizedTarget(w, r)
	if !ok {
		return
	}
	if !live && (identity.ProjectID != config.projectID || target.ProjectID != config.projectID) {
		writeError(w, http.StatusForbidden, "forbidden", "simulator project mismatch")
		return
	}
	c, ok := a.loadChat(w, r, target, true)
	if !ok {
		return
	}
	if !live && a.startClientInference == nil {
		writeError(w, http.StatusServiceUnavailable, "server_error", "client inference unavailable")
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
	conn.SetReadLimit(clientInferenceMaxFrameBytes)
	if err := conn.SetReadDeadline(time.Now().Add(clientInferenceBeginTimeout)); err != nil {
		return
	}
	messageType, raw, err := conn.ReadMessage()
	if err != nil || messageType != websocket.TextMessage {
		return
	}
	var message, rootSource, rootModel, turnProof string
	var modelSet, valid bool
	var toolNames []string
	if live {
		rootSource = orchestrator.ClientInferenceSourcePlan
		message, rootModel, turnProof, toolNames, valid = decodeLiveClientInferenceBegin(raw)
	} else {
		message, rootSource, rootModel, modelSet, valid = decodeClientInferenceBegin(raw)
	}
	broker := newClientInferenceBrokerWithPingInterval(conn, a.clientInferencePingInterval)
	defer broker.close()
	if !valid {
		broker.writeErrorFrame("", "invalid_request")
		return
	}
	if rootSource == "project" && modelSet {
		if err := a.validateModelSelection(r.Context(), rootModel); err != nil {
			broker.writeErrorFrame("", clientInferenceAdmissionCode(err))
			return
		}
	}
	turnCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	provider := &clientInferenceProvider{broker: broker, reauthorize: a.clientInferenceReauthorize(identity, target)}
	var turnID string
	if live {
		turnID, err = c.StartTurnWithLiveClientInference(turnCtx, message, rootModel, provider, sha256.Sum256([]byte(turnProof)), toolNames)
	} else {
		turnID, err = a.startClientInference(turnCtx, c, message, rootSource, rootModel, provider)
	}
	if err != nil {
		broker.writeErrorFrame("", clientInferenceAdmissionCode(err))
		return
	}
	if live && turnID != "" {
		defer c.RevokeLiveClientInferenceTurnProof(turnID)
	}
	if turnID == "" {
		broker.writeErrorFrame("", "session_unavailable")
		return
	}
	wasActive := c.TurnInProgress()
	if wasActive && c.TurnID() != turnID {
		broker.writeErrorFrame("", "session_unavailable")
		return
	}
	events, unsubscribe := c.Subscribe()
	defer unsubscribe()
	if err := broker.writeFrame(clientInferenceAcceptedFrame{Type: "accepted", TurnID: turnID}); err != nil {
		return
	}
	if wasActive && !c.TurnInProgress() && c.TurnID() == turnID {
		log.Printf("client inference turn already terminal chat_id=%s turn_id=%s root_source=%s", c.ChatID(), turnID, rootSource)
		return
	}
	broker.openGate()
	log.Printf("client inference turn accepted chat_id=%s turn_id=%s root_source=%s", c.ChatID(), turnID, rootSource)
	broker.serve(r.Context(), events, turnID, wasActive)
}
