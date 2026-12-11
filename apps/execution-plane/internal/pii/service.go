package pii

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

type Observer func(delta map[string]string, revision int64) error

var ErrObserver = errors.New("pii: observer failed")

type Service struct {
	analyzer     Analyzer
	fileAnalyzer FileAnalyzer
	store        Store
}

type Turn struct {
	textMu       sync.Mutex
	mu           sync.RWMutex
	service      *Service
	scope        Scope
	claim        Claim
	dictionary   map[string]string
	delta        map[string]string
	seed         map[string]string
	revision     int64
	turnRevision int64
	pinRequired  bool
	observer     Observer
}

type turnContextKey struct{}

func NewService(analyzer Analyzer, store Store) (*Service, error) {
	return NewServiceWithFileAnalyzer(analyzer, nil, store)
}

func NewServiceWithFileAnalyzer(analyzer Analyzer, fileAnalyzer FileAnalyzer, store Store) (*Service, error) {
	if analyzer == nil || store == nil {
		return nil, ErrInvalidConfig
	}
	return &Service{analyzer: analyzer, fileAnalyzer: fileAnalyzer, store: store}, nil
}

func (s *Service) HasFileAnalyzer() bool {
	return s != nil && s.fileAnalyzer != nil
}

func (s *Service) RouteTag() string {
	if s == nil || s.analyzer == nil {
		return "other"
	}
	tagged, ok := s.analyzer.(interface{ RouteTag() string })
	if !ok || tagged == nil {
		return "other"
	}
	switch tag := tagged.RouteTag(); tag {
	case "local", "verda", "other":
		return tag
	default:
		return "other"
	}
}

func (s *Service) HasPinnedAnalyzer() bool {
	return s.analyzerPinned()
}

type pinnedChecker interface {
	IsPinned() bool
}

func analyzerIsPinned(analyzer any) bool {
	if analyzer == nil {
		return false
	}
	checker, ok := analyzer.(pinnedChecker)
	if !ok || checker == nil {
		return false
	}
	return checker.IsPinned()
}

func (s *Service) analyzerPinned() bool {
	if s == nil || s.analyzer == nil {
		return false
	}
	return analyzerIsPinned(s.analyzer)
}

func (s *Service) fileAnalyzerPinned() bool {
	if s == nil || s.fileAnalyzer == nil {
		return false
	}
	return analyzerIsPinned(s.fileAnalyzer)
}

func (s *Service) Begin(ctx context.Context, scope Scope, claim Claim, seed map[string]string) (*Turn, error) {
	if err := scope.validate(); err != nil {
		return nil, err
	}
	if err := claim.validate(); err != nil {
		return nil, err
	}
	if err := validateMapping(seed); err != nil {
		return nil, err
	}
	snapshot, err := s.store.Begin(ctx, scope, claim, copyMapping(seed))
	if err != nil {
		return nil, err
	}
	if err = validateSnapshot(snapshot); err != nil {
		return nil, err
	}
	if snapshot.TurnID != claim.TurnID {
		return nil, ErrCorrupt
	}
	return &Turn{
		service:      s,
		scope:        scope,
		claim:        claim,
		dictionary:   copyMapping(snapshot.Dictionary),
		delta:        copyMapping(snapshot.Delta),
		seed:         copyMapping(snapshot.Seed),
		revision:     snapshot.Revision,
		turnRevision: snapshot.TurnRevision,
		pinRequired:  snapshot.PinRequired,
	}, nil
}

func (s *Service) ValidateSeed(ctx context.Context, scope Scope, seed map[string]string) error {
	if s == nil || s.analyzer == nil || s.store == nil {
		return ErrInvalidConfig
	}
	if err := scope.validate(); err != nil {
		return err
	}
	if err := validateMapping(seed); err != nil {
		return err
	}
	if len(seed) == 0 {
		return nil
	}
	current, err := s.store.Recover(ctx, scope, "")
	if errors.Is(err, ErrNotFound) {
		current = Snapshot{Dictionary: map[string]string{}}
	} else {
		if err != nil {
			return err
		}
		if current.Revision < 1 || current.Dictionary == nil {
			return ErrCorrupt
		}
	}
	_, err = mergeMappings(current.Dictionary, seed)
	return err
}

func (s *Service) Recover(ctx context.Context, scope Scope, turnID string) (Snapshot, error) {
	return s.store.Recover(ctx, scope, turnID)
}

func (s *Service) Fork(ctx context.Context, source, destination Scope) (Snapshot, error) {
	return s.store.Fork(ctx, source, destination)
}

func (t *Turn) Text(ctx context.Context, text string) (string, error) {
	t.textMu.Lock()
	defer t.textMu.Unlock()
	if !utf8.ValidString(text) || !hasNonSpace(text) {
		return "", ErrInvalidText
	}
	t.mu.RLock()
	dictionary := copyMapping(t.dictionary)
	seed := copyMapping(t.seed)
	pinRequired := t.pinRequired
	expected := Snapshot{
		TurnID:       t.claim.TurnID,
		Dictionary:   dictionary,
		Delta:        copyMapping(t.delta),
		Seed:         seed,
		Revision:     t.revision,
		TurnRevision: t.turnRevision,
		PinRequired:  pinRequired,
	}
	t.mu.RUnlock()
	if pinRequired && !t.service.analyzerPinned() {
		return "", ErrPinnedTransportRequired
	}
	if err := ValidatePlaceholderReferences(text, dictionary); err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	anonymized, newDelta, err := t.service.analyzer.Analyze(WithTurn(ctx, t), text, dictionary)
	if err != nil {
		return "", err
	}
	nextDictionary, err := validateTurnMapping(dictionary, text, anonymized, newDelta)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	if len(newDelta) == 0 {
		return anonymized, nil
	}
	next, err := t.service.store.Save(ctx, t.scope, t.claim, expected, nextDictionary, newDelta)
	if err != nil {
		return "", fmt.Errorf("pii: persist turn delta: %w", err)
	}
	if err = validateSavedSnapshot(next, expected, nextDictionary, newDelta, false); err != nil {
		return "", err
	}
	t.mu.Lock()
	t.dictionary = copyMapping(next.Dictionary)
	t.delta = copyMapping(next.Delta)
	t.seed = copyMapping(next.Seed)
	t.revision = next.Revision
	t.turnRevision = next.TurnRevision
	t.pinRequired = next.PinRequired
	observer := t.observer
	t.mu.Unlock()
	if observer != nil {
		if err = observer(copyMapping(newDelta), next.Revision); err != nil {
			return "", observerFailure(ctx, err)
		}
	}
	return anonymized, nil
}

func (t *Turn) Files(ctx context.Context, files []FileInput, text string) (FileResult, error) {
	t.textMu.Lock()
	defer t.textMu.Unlock()
	if err := validateFileInputs(files); err != nil {
		return FileResult{}, err
	}
	if text != "" {
		if !utf8.ValidString(text) || !hasNonSpace(text) {
			return FileResult{}, ErrInvalidText
		}
	}
	if !t.service.HasFileAnalyzer() {
		return FileResult{}, ErrUnavailable
	}
	if !t.service.fileAnalyzerPinned() {
		return FileResult{}, ErrPinnedTransportRequired
	}
	t.mu.RLock()
	dictionary := copyMapping(t.dictionary)
	pinRequired := t.pinRequired
	expected := Snapshot{
		TurnID:       t.claim.TurnID,
		Dictionary:   dictionary,
		Delta:        copyMapping(t.delta),
		Seed:         copyMapping(t.seed),
		Revision:     t.revision,
		TurnRevision: t.turnRevision,
		PinRequired:  pinRequired,
	}
	t.mu.RUnlock()
	if text != "" {
		if err := ValidatePlaceholderReferences(text, dictionary); err != nil {
			return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
		}
	}
	result, err := t.service.fileAnalyzer.AnalyzeFiles(WithTurn(ctx, t), files, text, dictionary)
	if err != nil {
		return FileResult{}, err
	}
	if len(result.Files) != len(files) {
		return FileResult{}, ErrInvalidResponse
	}
	if text != "" && !result.HasText {
		return FileResult{}, ErrInvalidResponse
	}
	if text == "" && result.HasText {
		return FileResult{}, ErrInvalidResponse
	}
	outputs := append([]string(nil), result.Files...)
	if result.HasText {
		outputs = append(outputs, result.Text)
	}
	aggregate := 0
	for _, output := range outputs {
		if !utf8.ValidString(output) || !hasNonSpace(output) {
			return FileResult{}, ErrInvalidResponse
		}
		aggregate += utf8.RuneCountInString(output)
		if aggregate > MaxAggregateChars {
			return FileResult{}, ErrResponseTooLarge
		}
	}
	if result.Delta == nil {
		return FileResult{}, ErrInvalidResponse
	}
	if err := validateDelta(dictionary, result.Delta); err != nil {
		return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	if err := validateAdvancingDelta(dictionary, result.Delta, text); err != nil {
		return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	nextDictionary, err := mergeMappings(dictionary, result.Delta)
	if err != nil {
		return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	for _, output := range outputs {
		if err := ValidatePlaceholderReferences(output, nextDictionary); err != nil {
			return FileResult{}, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
		}
	}
	for key := range result.Delta {
		found := false
		for _, output := range outputs {
			if strings.Contains(output, key) {
				found = true
				break
			}
		}
		if !found {
			return FileResult{}, ErrInvalidResponse
		}
	}
	if len(result.Delta) == 0 && pinRequired {
		return result, nil
	}
	next, err := t.service.store.SaveFiles(ctx, t.scope, t.claim, expected, nextDictionary, result.Delta)
	if err != nil {
		return FileResult{}, fmt.Errorf("pii: persist turn delta: %w", err)
	}
	if err := validateSavedSnapshot(next, expected, nextDictionary, result.Delta, true); err != nil {
		return FileResult{}, err
	}
	t.mu.Lock()
	t.dictionary = copyMapping(next.Dictionary)
	t.delta = copyMapping(next.Delta)
	t.seed = copyMapping(next.Seed)
	t.revision = next.Revision
	t.turnRevision = next.TurnRevision
	t.pinRequired = next.PinRequired
	observer := t.observer
	t.mu.Unlock()
	if len(result.Delta) > 0 && observer != nil {
		if err := observer(copyMapping(result.Delta), next.Revision); err != nil {
			return FileResult{}, observerFailure(ctx, err)
		}
	}
	return result, nil
}

func observerFailure(ctx context.Context, err error) error {
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: %w", ErrObserver, context.Canceled)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrObserver, context.DeadlineExceeded)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("%w: %w", ErrObserver, ctxErr)
	}
	return ErrObserver
}

func (t *Turn) Delta() map[string]string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return copyMapping(t.delta)
}

func (t *Turn) Revision() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.revision
}

func (t *Turn) Dictionary() map[string]string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return copyMapping(t.dictionary)
}

func (t *Turn) ResolveLocal(text string) (string, error) {
	dictionary := t.Dictionary()
	if err := ValidatePlaceholderReferences(text, dictionary); err != nil {
		return "", err
	}
	keys := make([]string, 0, len(dictionary))
	for key := range dictionary {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	resolved := text
	for _, key := range keys {
		resolved = strings.ReplaceAll(resolved, key, dictionary[key])
	}
	return resolved, nil
}

func (t *Turn) Snapshot() Snapshot {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return Snapshot{
		TurnID:       t.claim.TurnID,
		Dictionary:   copyMapping(t.dictionary),
		Delta:        copyMapping(t.delta),
		Seed:         copyMapping(t.seed),
		Revision:     t.revision,
		TurnRevision: t.turnRevision,
		PinRequired:  t.pinRequired,
	}
}

func (t *Turn) PinRequired() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.pinRequired
}

func (t *Turn) Scope() Scope {
	return t.scope
}

func (t *Turn) Claim() Claim {
	return t.claim
}

func (t *Turn) SetObserver(observer Observer) {
	t.mu.Lock()
	t.observer = observer
	t.mu.Unlock()
}

func (t *Turn) AnonymizeJSON(ctx context.Context, value any) (any, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case string:
		if !utf8.ValidString(typed) {
			return nil, ErrInvalidText
		}
		if !hasNonSpace(typed) {
			return typed, nil
		}
		return t.Text(ctx, typed)
	case map[string]any:
		result := make(map[string]any, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			converted, err := t.AnonymizeJSON(ctx, typed[key])
			if err != nil {
				return nil, err
			}
			result[key] = converted
		}
		return result, nil
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			converted, err := t.AnonymizeJSON(ctx, item)
			if err != nil {
				return nil, err
			}
			result[index] = converted
		}
		return result, nil
	case map[string]string:
		result := make(map[string]string, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			converted, err := t.AnonymizeJSON(ctx, typed[key])
			if err != nil {
				return nil, err
			}
			result[key] = converted.(string)
		}
		return result, nil
	case []string:
		result := make([]string, len(typed))
		for index, item := range typed {
			converted, err := t.AnonymizeJSON(ctx, item)
			if err != nil {
				return nil, err
			}
			result[index] = converted.(string)
		}
		return result, nil
	case bool, float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
		return value, nil
	default:
		return nil, ErrUnsupportedJSON
	}
}

func WithTurn(ctx context.Context, turn *Turn) context.Context {
	return context.WithValue(ctx, turnContextKey{}, turn)
}

func TurnFromContext(ctx context.Context) (*Turn, bool) {
	turn, ok := ctx.Value(turnContextKey{}).(*Turn)
	return turn, ok
}

func validateSnapshot(snapshot Snapshot) error {
	if snapshot.Revision < 1 || snapshot.TurnRevision < 1 {
		return ErrCorrupt
	}
	if snapshot.Dictionary == nil || snapshot.Seed == nil || snapshot.Delta == nil {
		return ErrCorrupt
	}
	if err := validateMapping(snapshot.Dictionary); err != nil {
		return ErrCorrupt
	}
	if err := validateMapping(snapshot.Seed); err != nil {
		return ErrCorrupt
	}
	if err := validateMapping(snapshot.Delta); err != nil {
		return ErrCorrupt
	}
	if err := validateDelta(snapshot.Seed, snapshot.Delta); err != nil {
		return ErrCorrupt
	}
	if !mappingSubset(snapshot.Seed, snapshot.Dictionary) || !mappingSubset(snapshot.Delta, snapshot.Dictionary) {
		return ErrCorrupt
	}
	return nil
}

func validateSavedSnapshot(saved, expected Snapshot, dictionary map[string]string, delta map[string]string, setPinRequired bool) error {
	if saved.TurnID != expected.TurnID {
		return ErrCorrupt
	}
	if saved.Revision != expected.Revision+1 || saved.TurnRevision != expected.TurnRevision+1 {
		return ErrCorrupt
	}
	if !maps.Equal(saved.Dictionary, dictionary) || !maps.Equal(saved.Seed, expected.Seed) {
		return ErrCorrupt
	}
	if saved.PinRequired != (expected.PinRequired || setPinRequired) {
		return ErrCorrupt
	}
	expectedDelta, err := mergeMappings(expected.Delta, delta)
	if err != nil || !maps.Equal(saved.Delta, expectedDelta) {
		return ErrCorrupt
	}
	return nil
}
