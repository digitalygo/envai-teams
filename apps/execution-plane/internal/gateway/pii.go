package gateway

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultPIIAnalysisTimeout = 90 * time.Second

func piiServiceFromEnv(pool *pgxpool.Pool) (*pii.Service, error) {
	baseURL := strings.TrimSpace(os.Getenv("PII_API_URL"))
	token := os.Getenv("PII_API_TOKEN")
	kek := os.Getenv("PII_DICTIONARY_KEK")
	if baseURL == "" && token == "" && kek == "" {
		return nil, nil
	}
	if pool == nil || baseURL == "" || token == "" || kek == "" {
		return nil, pii.ErrInvalidConfig
	}
	keyID := strings.TrimSpace(os.Getenv("PII_DICTIONARY_KEY_ID"))
	if keyID == "" {
		keyID = "v1"
	}
	previous := map[string]string{}
	if raw := os.Getenv("PII_DICTIONARY_PREVIOUS_KEYS"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &previous); err != nil || previous == nil {
			return nil, pii.ErrInvalidConfig
		}
	}
	keyring, err := pii.NewKeyringWithPrevious(keyID, kek, previous)
	if err != nil {
		return nil, pii.ErrInvalidConfig
	}
	days := 14
	if raw := os.Getenv("PII_DICTIONARY_RETENTION_DAYS"); raw != "" {
		days, err = strconv.Atoi(raw)
		maxDays := int64((1<<63 - 1) / int64(24*time.Hour))
		if err != nil || days < 1 || int64(days) > maxDays {
			return nil, pii.ErrInvalidConfig
		}
	}
	timeout := defaultPIIAnalysisTimeout
	if raw := os.Getenv("PII_ANALYSIS_TIMEOUT"); raw != "" {
		timeout, err = time.ParseDuration(raw)
		if err != nil || timeout <= 0 || timeout > 5*time.Minute {
			return nil, pii.ErrInvalidConfig
		}
	}
	analyzer, err := pii.NewClient(pii.ClientConfig{BaseURL: baseURL, Token: token, Timeout: timeout})
	if err != nil {
		return nil, pii.ErrInvalidConfig
	}
	store, err := pii.NewPostgresStore(pool, keyring, time.Duration(days)*24*time.Hour)
	if err != nil {
		return nil, pii.ErrInvalidConfig
	}
	var fileAnalyzer pii.FileAnalyzer
	if pin := strings.TrimSpace(os.Getenv("PII_PROTECTED_FILE_IP")); pin != "" {
		if strictAnalyzer, strictErr := pii.NewClient(pii.ClientConfig{BaseURL: baseURL, Token: token, Timeout: timeout, PinnedIP: pin}); strictErr == nil {
			analyzer = strictAnalyzer
			if os.Getenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED") == "true" {
				if candidate, candidateErr := pii.NewFileClient(pii.ClientConfig{BaseURL: baseURL, Token: token, Timeout: timeout, PinnedIP: pin}); candidateErr == nil {
					fileAnalyzer = candidate
				}
			}
		}
	}
	service, err := pii.NewServiceWithFileAnalyzer(analyzer, fileAnalyzer, store)
	if err != nil {
		return nil, pii.ErrInvalidConfig
	}
	return service, nil
}

type privacyDecisionProvider struct {
	provider decisions.Provider
}

func (p privacyDecisionProvider) Decide(ctx context.Context, request decisions.Request) (decisions.Response, error) {
	turn, ok := pii.TurnFromContext(ctx)
	if !ok {
		return p.provider.Decide(ctx, request)
	}
	state, err := protectDecisionQueryState(ctx, turn, request.State)
	if err != nil {
		return decisions.Response{}, orchestrator.PrivacyBoundaryError(err)
	}
	protected := request
	protected.State = state
	protected.Questions = make(map[string]decisions.Question, len(request.Questions))
	for name, question := range request.Questions {
		instructions, err := protectDecisionText(ctx, turn, question.Instructions)
		if err != nil {
			return decisions.Response{}, orchestrator.PrivacyBoundaryError(err)
		}
		question.Instructions = instructions
		question.Criteria, err = protectDecisionCriteria(ctx, turn, question.Criteria)
		if err != nil {
			return decisions.Response{}, orchestrator.PrivacyBoundaryError(err)
		}
		protected.Questions[name] = question
	}
	return p.provider.Decide(ctx, protected)
}

// Only the internal, typed category query for this exact protected retrieval turn
// may carry the server's catalog category revision as protocol metadata. Generic
// maps, unrelated scopes, and all other numbers/text retain normal protection.
func protectDecisionQueryState(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	state, ok := value.(map[string]any)
	if !ok || len(state) != 3 {
		return protectDecisionState(ctx, turn, value)
	}
	category, typedCategory := state["category"].(wiki.Category)
	entries, typedEntries := state["entries"].([]wiki.Entry)
	question, typedQuestion := state["request"].(string)
	scope, scoped := usage.FromContext(ctx)
	privacyScope, claim := turn.Scope(), turn.Claim()
	if !typedCategory || !typedEntries || !typedQuestion || !scoped ||
		scope.Purpose != "category_query" || scope.OriginType != "turn" ||
		scope.ProjectID != privacyScope.ProjectID || scope.WorkspaceID != privacyScope.WorkspaceID || scope.ChatID != privacyScope.ChatID ||
		scope.OriginID != claim.TurnID || scope.APIKeyID != claim.APIKeyID || scope.ClaimFence != claim.Fence || scope.ClaimToken != claim.Token {
		return protectDecisionState(ctx, turn, value)
	}
	if category.Revision < 0 || category.Revision > 1<<53-1 {
		return nil, pii.ErrUnsupportedJSON
	}
	projected, err := protectDecisionState(ctx, turn, map[string]any{
		"request": question,
		"entries": entries,
		"category": map[string]any{
			"category_id": category.ID,
			"name":        category.Name,
			"description": category.Description,
		},
	})
	if err != nil {
		return nil, err
	}
	row, ok := projected.(map[string]any)
	if !ok {
		return nil, pii.ErrUnsupportedJSON
	}
	protectedCategory, ok := row["category"].(map[string]any)
	if !ok {
		return nil, pii.ErrUnsupportedJSON
	}
	if _, exists := protectedCategory["revision"]; exists {
		return nil, pii.ErrUnsupportedJSON
	}
	protectedCategory["revision"] = json.Number(strconv.FormatInt(category.Revision, 10))
	return row, nil
}

func protectDecisionState(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, pii.ErrUnsupportedJSON
	}
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.UseNumber()
	var decoded any
	if err = decoder.Decode(&decoded); err != nil {
		return nil, pii.ErrUnsupportedJSON
	}
	return protectDecisionValue(ctx, turn, decoded)
}

func protectDecisionCriteria(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	switch criteria := value.(type) {
	case map[string]string:
		result := make(map[string]string, len(criteria))
		for key, item := range criteria {
			protected, err := protectDecisionText(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[key] = protected
		}
		return result, nil
	default:
		return protectDecisionState(ctx, turn, value)
	}
}

func protectDecisionValue(ctx context.Context, turn *pii.Turn, value any) (any, error) {
	switch typed := value.(type) {
	case nil, bool:
		return value, nil
	case string:
		return protectDecisionText(ctx, turn, typed)
	case json.Number:
		if decisionLongNumber(typed.String()) {
			return nil, pii.ErrUnsupportedJSON
		}
		protected, err := protectDecisionText(ctx, turn, typed.String())
		if err != nil || protected != typed.String() {
			return nil, pii.ErrUnsupportedJSON
		}
		return typed, nil
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			protected, err := protectDecisionValue(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[index] = protected
		}
		return result, nil
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			protectedKey := key
			if !decisionStructuralKey(key) {
				var err error
				protectedKey, err = protectDecisionText(ctx, turn, key)
				if err != nil {
					return nil, err
				}
			}
			if _, exists := result[protectedKey]; exists {
				return nil, pii.ErrUnsupportedJSON
			}
			protectedValue, err := protectDecisionValue(ctx, turn, item)
			if err != nil {
				return nil, err
			}
			result[protectedKey] = protectedValue
		}
		return result, nil
	default:
		return nil, pii.ErrUnsupportedJSON
	}
}

func protectDecisionText(ctx context.Context, turn *pii.Turn, value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return value, nil
	}
	if pii.ContainsDataURI(value) || (len(value) >= 128 && pii.IsBase64Payload(value)) {
		return "", pii.ErrUnsupportedJSON
	}
	return turn.Text(ctx, value)
}

func decisionStructuralKey(key string) bool {
	switch key {
	case "categories", "documents", "file_id", "path", "content", "name", "description", "request", "category", "entries", "id", "type", "instructions", "criteria", "true", "false", "new_category", "revision", "catalog_revision", "score", "status", "url", "source_id", "artifact_id":
		return true
	default:
		return false
	}
}

func decisionLongNumber(value string) bool {
	digits := 0
	for _, r := range value {
		if r >= '0' && r <= '9' {
			digits++
			if digits >= 7 {
				return true
			}
			continue
		}
		if r != '.' && r != '-' && r != '+' && r != 'e' && r != 'E' {
			return false
		}
	}
	return false
}
