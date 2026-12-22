package auth_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/redis/go-redis/v9"
)

const (
	streamProjectID = "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	streamKeyOne    = "key_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	streamKeyTwo    = "key_01ARZ3NDEKTSV4RRFFQ69G5FAW"
	streamSigningID = "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	streamDenyKey   = "envai-auth:denied-jti"
)

type streamResolver struct{}

func (streamResolver) ResolveTeam(context.Context, string, string, string) (orchestrator.TeamDefinition, error) {
	return orchestrator.TeamDefinition{ID: "team_test", Orchestrator: orchestrator.AgentDefinition{ID: "agt_test", Name: "orchestrator", Mode: orchestrator.ModePrimary}}, nil
}

func (streamResolver) ResolveOrchestratorModel(context.Context, string, orchestrator.AgentDefinition) (string, error) {
	return "model_test", nil
}

func (streamResolver) ResolveMemberModel(context.Context, orchestrator.AgentDefinition, string) (string, error) {
	return "model_test", nil
}

func (streamResolver) ModelContextWindow(context.Context, string) (int, error) {
	return 128000, nil
}

type streamRecorder struct {
	begins atomic.Int32
}

func (r *streamRecorder) Begin(context.Context, usage.Intent) error {
	r.begins.Add(1)
	return nil
}

func (*streamRecorder) Finish(context.Context, usage.Intent, usage.Observation) error { return nil }

type streamProvider struct{}

func (streamProvider) Chat(context.Context, string, []orchestrator.Message, []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	return orchestrator.ProviderResponse{Message: orchestrator.AssistantMessage{Role: "assistant", Content: "ok"}}, nil
}

type observedStreamResponse struct {
	*httptest.ResponseRecorder
	writes chan []byte
}

func (w *observedStreamResponse) Write(body []byte) (int, error) {
	written, err := w.ResponseRecorder.Write(body)
	if err == nil {
		select {
		case w.writes <- append([]byte(nil), body...):
		default:
		}
	}
	return written, err
}

func TestSSERevocationClosesOnlyRevokedKeySubscriber(t *testing.T) {
	privateKey := streamPrivateKey(t)
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		key := map[string]string{
			"kty": "OKP",
			"crv": "Ed25519",
			"kid": streamSigningID,
			"alg": "EdDSA",
			"use": "sig",
			"x":   base64.RawURLEncoding.EncodeToString(privateKey.Public().(ed25519.PublicKey)),
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{key}})
	}))
	defer jwks.Close()
	redisServer := miniredis.RunT(t)
	db, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	defer func() {
		if err := redisClient.Close(); err != nil {
			t.Errorf("close redis client: %v", err)
		}
	}()
	authDB := auth.NewDBWithQueryRower(db)
	revoker := auth.NewRevocationChecker(redisClient, streamDenyKey, 10*time.Second, 16, authDB)
	middleware := auth.New(auth.NewJWKSClient(jwks.URL, time.Hour, jwks.Client()), revoker, authDB)
	manager := chat.NewManager(orchestrator.NewRuntime(streamResolver{}, streamProvider{}, subagent.Config{SubagentDepth: 1}), streamResolver{}, chat.DefaultConfig())
	defer manager.Close()
	conversation, err := manager.GetOrCreate(context.Background(), streamProjectID, "wsp_test", "cht_test")
	if err != nil {
		t.Fatal(err)
	}
	tokenOne := mintStreamKey(t, privateKey, streamKeyOne)
	tokenTwo := mintStreamKey(t, privateKey, streamKeyTwo)
	expectKeyAuthentication(t, db, streamKeyOne, tokenOne)
	expectKeyAttribution(t, db, streamKeyOne, tokenOne)
	expectKeyAuthentication(t, db, streamKeyTwo, tokenTwo)
	expectKeyAttribution(t, db, streamKeyTwo, tokenTwo)
	expectKeyAuthentication(t, db, streamKeyTwo, tokenTwo)
	usageRecorder := &streamRecorder{}

	entered := make(chan string, 2)
	reauthorized := make(chan string, 4)
	handler := middleware.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, ok := auth.IdentityFromContext(r.Context())
		if !ok {
			t.Error("authenticated identity missing")
			return
		}
		scope := usage.Scope{ProjectID: identity.ProjectID, APIKeyID: identity.KeyID, WorkspaceID: "wsp_test", ChatID: "cht_test", OriginType: "turn", OriginID: "cmpl_test", Purpose: "orchestrator"}
		if _, err := usage.Prepare(usage.WithScope(r.Context(), scope), usageRecorder, "provider", "account", "model", "logical"); err != nil {
			t.Error(err)
		}
		if identity.KeyID == streamKeyOne {
			if _, err := redisServer.SAdd(streamDenyKey, identity.KeyID); err != nil {
				t.Error(err)
			}
			if _, err := usage.Prepare(usage.WithScope(r.Context(), scope), usageRecorder, "provider", "account", "model", "retry"); !errors.Is(err, usage.ErrUntracked) {
				t.Errorf("paid admission after revocation error = %v", err)
			}
		}
		entered <- identity.KeyID
		request := r.WithContext(chat.WithTargetReauthorization(r.Context(), func(context.Context) error {
			reauthorized <- identity.KeyID
			return nil
		}))
		_ = conversation.StreamVersion(w, request, 0, protocol.Current)
	}))

	var cancelFirst, cancelSecond context.CancelFunc
	firstDone := make(chan struct{})
	secondDone := make(chan struct{})
	firstStarted, secondStarted := false, false
	defer func() {
		if cancelFirst != nil {
			cancelFirst()
		}
		if cancelSecond != nil {
			cancelSecond()
		}
		if firstStarted {
			select {
			case <-firstDone:
			case <-time.After(time.Second):
				t.Error("first stream did not stop during cleanup")
			}
		}
		if secondStarted {
			select {
			case <-secondDone:
			case <-time.After(time.Second):
				t.Error("second stream did not stop during cleanup")
			}
		}
	}()

	firstContext, cancel := context.WithCancel(context.Background())
	cancelFirst = cancel
	firstRequest := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_test/events", nil).WithContext(firstContext)
	firstRequest.Header.Set("Authorization", "Bearer "+tokenOne)
	firstResponse := httptest.NewRecorder()
	firstStarted = true
	go func() {
		handler.ServeHTTP(firstResponse, firstRequest)
		close(firstDone)
	}()
	select {
	case key := <-entered:
		if key != streamKeyOne {
			t.Fatalf("first stream key = %q", key)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("first stream did not open")
	}

	secondContext, cancel := context.WithCancel(context.Background())
	cancelSecond = cancel
	secondRequest := httptest.NewRequest(http.MethodGet, "/api/v1/chats/cht_test/events", nil).WithContext(secondContext)
	secondRequest.Header.Set("Authorization", "Bearer "+tokenTwo)
	secondResponse := &observedStreamResponse{ResponseRecorder: httptest.NewRecorder(), writes: make(chan []byte, 8)}
	secondStarted = true
	go func() {
		handler.ServeHTTP(secondResponse, secondRequest)
		close(secondDone)
	}()
	select {
	case key := <-entered:
		if key != streamKeyTwo {
			t.Fatalf("second stream key = %q", key)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second stream did not open")
	}

	select {
	case frame := <-secondResponse.writes:
		if !strings.Contains(string(frame), `"type":"ping"`) || !strings.Contains(string(frame), `"seq":0`) {
			t.Fatalf("authorized subscriber readiness frame = %q", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("authorized subscriber did not receive immediate readiness")
	}

	select {
	case <-firstDone:
	case <-time.After(6 * time.Second):
		t.Fatal("revoked key stream remained open past reauthorization interval")
	}
	select {
	case key := <-reauthorized:
		if key != streamKeyTwo {
			t.Fatalf("reauthorized key = %q, want live key %q", key, streamKeyTwo)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("live subscriber did not complete periodic reauthorization")
	}
	if err := conversation.StartTurn(auth.WithIdentity(context.Background(), auth.Identity{ProjectID: streamProjectID, KeyID: streamKeyTwo}), "live delivery"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	select {
	case frame := <-secondResponse.writes:
		if !strings.Contains(string(frame), "live delivery") {
			t.Fatalf("live frame = %q, missing new turn input", frame)
		}
	case <-time.After(time.Second):
		t.Fatal("valid subscriber did not receive a live event after reauthorization")
	}
	select {
	case <-secondDone:
		t.Fatal("valid key stream closed with revoked key stream")
	default:
	}
	cancelSecond()
	select {
	case <-secondDone:
	case <-time.After(time.Second):
		t.Fatal("valid stream did not close after client cancellation")
	}
	cancelFirst()
	select {
	case <-firstDone:
	case <-time.After(time.Second):
		t.Fatal("revoked stream did not remain joined")
	}
	if got := usageRecorder.begins.Load(); got != 2 {
		t.Fatalf("durable paid intent count = %d, want 2", got)
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func streamPrivateKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func mintStreamKey(t *testing.T, privateKey ed25519.PrivateKey, keyID string) string {
	t.Helper()
	ulid := strings.TrimPrefix(keyID, "key_")
	header, err := json.Marshal(map[string]string{"alg": "EdDSA", "kid": streamSigningID})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := json.Marshal(map[string]any{
		"sub":       streamProjectID,
		"jti":       keyID,
		"token_use": "project_api_key",
		"iss":       "envai-teams",
		"aud":       "envai-project-api",
		"scopes":    []string{auth.RequiredScope},
		"iat":       time.Now().Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	input := encode(header) + "." + encode(claims)
	signature := ed25519.Sign(privateKey, []byte(input))
	return auth.TokenPrefix + ulid + input + "." + encode(signature)
}

func expectKeyAttribution(t *testing.T, db pgxmock.PgxPoolIface, keyID, token string) {
	expectKeyAuthentication(t, db, keyID, token)
}

func expectKeyAuthentication(t *testing.T, db pgxmock.PgxPoolIface, keyID, token string) {
	t.Helper()
	_, raw, err := auth.SplitAPIKey(token)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(raw))
	hash := hex.EncodeToString(digest[:])
	db.ExpectQuery(regexp.QuoteMeta(`SELECT revoked_at IS NOT NULL FROM api_keys WHERE id = $1`)).
		WithArgs(keyID).
		WillReturnRows(pgxmock.NewRows([]string{"revoked"}).AddRow(false))
	db.ExpectQuery(regexp.QuoteMeta(`SELECT k.project_id, k.token_hash, k.expires_at IS NOT NULL AND k.expires_at <= clock_timestamp(), k.revoked_at IS NOT NULL, p.deleted_at IS NOT NULL, co.deleted_at IS NOT NULL FROM api_keys k JOIN projects p ON p.id = k.project_id JOIN companies co ON co.id = p.company_id WHERE k.id = $1`)).
		WithArgs(keyID).
		WillReturnRows(pgxmock.NewRows([]string{"project_id", "token_hash", "expired", "revoked", "project_deleted", "company_deleted"}).AddRow(streamProjectID, hash, false, false, false, false))
}
