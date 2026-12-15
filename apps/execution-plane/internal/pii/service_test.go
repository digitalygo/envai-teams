package pii

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type memoryScope struct {
	scope       Scope
	revision    int64
	dictionary  map[string]string
	pinRequired bool
}

type memoryTurn struct {
	scope  Scope
	claim  Claim
	rev    int64
	seed   map[string]string
	delta  map[string]string
	closed bool
}

type memoryStore struct {
	mu        sync.Mutex
	scopes    map[string]*memoryScope
	turns     map[string]*memoryTurn
	failSave  error
	onSave    func(Snapshot)
	saveCalls int
}

func newMemoryStore() *memoryStore {
	return &memoryStore{scopes: map[string]*memoryScope{}, turns: map[string]*memoryTurn{}}
}

func (s *memoryStore) Begin(ctx context.Context, scope Scope, claim Claim, seed map[string]string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, found := s.scopes[scope.ChatID]
	if found && (record.scope.ProjectID != scope.ProjectID || record.scope.WorkspaceID != scope.WorkspaceID) {
		return Snapshot{}, ErrInvalidScope
	}
	if existing, exists := s.turns[claim.TurnID]; exists {
		if !found || existing.claim != claim || existing.scope != scope {
			return Snapshot{}, ErrClaim
		}
		if err := seedCompatible(existing.seed, seed); err != nil {
			return Snapshot{}, err
		}
		return Snapshot{TurnID: claim.TurnID, Dictionary: copyMapping(record.dictionary), Delta: copyMapping(existing.delta), Seed: copyMapping(existing.seed), Revision: record.revision, TurnRevision: existing.rev, PinRequired: record.pinRequired}, nil
	}
	base := map[string]string{}
	if found {
		base = record.dictionary
	}
	effective, err := mergeMappings(base, seed)
	if err != nil {
		return Snapshot{}, err
	}
	if !found {
		record = &memoryScope{scope: scope, revision: 1, dictionary: effective}
		s.scopes[scope.ChatID] = record
	} else if !maps.Equal(effective, record.dictionary) {
		record.revision++
		record.dictionary = copyMapping(effective)
	}
	s.turns[claim.TurnID] = &memoryTurn{scope: scope, claim: claim, rev: 1, seed: copyMapping(effective), delta: map[string]string{}}
	return Snapshot{TurnID: claim.TurnID, Dictionary: copyMapping(effective), Delta: map[string]string{}, Seed: copyMapping(effective), Revision: record.revision, TurnRevision: 1, PinRequired: record.pinRequired}, nil
}

func (s *memoryStore) Save(ctx context.Context, scope Scope, claim Claim, expected Snapshot, dictionary, delta map[string]string) (Snapshot, error) {
	return s.saveFiles(ctx, scope, claim, expected, dictionary, delta, false)
}

func (s *memoryStore) SaveFiles(ctx context.Context, scope Scope, claim Claim, expected Snapshot, dictionary, delta map[string]string) (Snapshot, error) {
	return s.saveFiles(ctx, scope, claim, expected, dictionary, delta, true)
}

func (s *memoryStore) saveFiles(ctx context.Context, scope Scope, claim Claim, expected Snapshot, dictionary, delta map[string]string, setPinRequired bool) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, found := s.scopes[scope.ChatID]
	if !found || record.scope != scope || record.revision != expected.Revision || !maps.Equal(record.dictionary, expected.Dictionary) {
		return Snapshot{}, ErrRevision
	}
	turn, found := s.turns[claim.TurnID]
	if !found || turn.claim != claim || turn.rev != expected.TurnRevision || !maps.Equal(turn.seed, expected.Seed) || !maps.Equal(turn.delta, expected.Delta) || turn.closed {
		return Snapshot{}, ErrClaim
	}
	if err := validateDelta(record.dictionary, delta); err != nil {
		return Snapshot{}, err
	}
	if err := validateAdvancingDelta(record.dictionary, delta); err != nil {
		return Snapshot{}, err
	}
	nextDictionary, err := mergeMappings(record.dictionary, delta)
	if err != nil {
		return Snapshot{}, err
	}
	if !maps.Equal(nextDictionary, dictionary) {
		return Snapshot{}, ErrDictionaryConflict
	}
	nextDelta, err := mergeMappings(turn.delta, delta)
	if err != nil {
		return Snapshot{}, err
	}
	if s.failSave != nil {
		return Snapshot{}, s.failSave
	}
	s.saveCalls++
	record.revision++
	record.dictionary = copyMapping(nextDictionary)
	record.pinRequired = record.pinRequired || setPinRequired
	turn.rev++
	turn.delta = copyMapping(nextDelta)
	snapshot := Snapshot{TurnID: claim.TurnID, Dictionary: copyMapping(nextDictionary), Delta: copyMapping(nextDelta), Seed: copyMapping(turn.seed), Revision: record.revision, TurnRevision: turn.rev, PinRequired: record.pinRequired}
	if s.onSave != nil {
		s.onSave(cloneSnapshot(snapshot))
	}
	return snapshot, nil
}

func (s *memoryStore) Recover(ctx context.Context, scope Scope, turnID string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, found := s.scopes[scope.ChatID]
	if !found || record.scope != scope {
		return Snapshot{}, ErrNotFound
	}
	snapshot := Snapshot{Dictionary: copyMapping(record.dictionary), Delta: map[string]string{}, Seed: map[string]string{}, Revision: record.revision, PinRequired: record.pinRequired}
	if turnID == "" {
		return snapshot, nil
	}
	turn, found := s.turns[turnID]
	if !found || turn.scope != scope {
		return Snapshot{}, ErrNotFound
	}
	snapshot.TurnID = turnID
	snapshot.Delta = copyMapping(turn.delta)
	snapshot.Seed = copyMapping(turn.seed)
	snapshot.TurnRevision = turn.rev
	return snapshot, nil
}

func (s *memoryStore) Fork(ctx context.Context, source, destination Scope) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, found := s.scopes[source.ChatID]
	if !found || record.scope != source {
		return Snapshot{}, ErrNotFound
	}
	if source.ProjectID != destination.ProjectID || source.WorkspaceID != destination.WorkspaceID || source.ChatID == destination.ChatID {
		return Snapshot{}, ErrForkConflict
	}
	if _, exists := s.scopes[destination.ChatID]; exists {
		return Snapshot{}, ErrForkConflict
	}
	s.scopes[destination.ChatID] = &memoryScope{scope: destination, revision: 1, dictionary: copyMapping(record.dictionary), pinRequired: record.pinRequired}
	return Snapshot{Dictionary: copyMapping(record.dictionary), Delta: map[string]string{}, Seed: map[string]string{}, Revision: 1, PinRequired: record.pinRequired}, nil
}

func emailAnalyzer(t *testing.T) Analyzer {
	return AnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		if turn, ok := TurnFromContext(ctx); !ok || turn == nil {
			return "", nil, ErrInvalidText
		}
		if !strings.Contains(text, "@") {
			return text, map[string]string{}, nil
		}
		max := int64(0)
		for key := range dictionary {
			label, index, ok := parsePlaceholder(key)
			if ok && label == "EMAIL" && index > max {
				max = index
			}
		}
		placeholder := "[EMAIL_" + strconv.FormatInt(max+1, 10) + "]"
		return placeholder, map[string]string{placeholder: text}, nil
	})
}

type AnalyzerFunc func(context.Context, string, map[string]string) (string, map[string]string, error)

func (f AnalyzerFunc) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	return f(ctx, text, dictionary)
}

type pinnedAnalyzerFunc func(context.Context, string, map[string]string) (string, map[string]string, error)

func (f pinnedAnalyzerFunc) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	return f(ctx, text, dictionary)
}

func (f pinnedAnalyzerFunc) IsPinned() bool {
	return true
}

func serviceTurn(t *testing.T, store Store, seed map[string]string) (*Turn, *Service) {
	t.Helper()
	service, err := NewService(emailAnalyzer(t), store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, seed)
	if err != nil {
		t.Fatal(err)
	}
	return turn, service
}

func TestTurnPersistsBeforeObserverAndCopiesMaps(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	turn, _ := serviceTurn(t, store, nil)
	type observed struct {
		delta  map[string]string
		rev    int64
		saved  int64
		actual int64
	}
	events := make([]observed, 0, 1)
	store.onSave = func(snapshot Snapshot) {
		if snapshot.Revision != 2 {
			t.Errorf("saved revision = %d", snapshot.Revision)
		}
	}
	turn.SetObserver(func(delta map[string]string, revision int64) error {
		events = append(events, observed{delta: delta, rev: revision, saved: store.scopes["cht_1"].revision, actual: turn.Revision()})
		delta["[EMAIL_1]"] = "mutated"
		return nil
	})
	anonymized, err := turn.Text(context.Background(), "a@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if anonymized != "[EMAIL_1]" || len(events) != 1 || events[0].rev != 2 || events[0].saved != 2 || events[0].actual != 2 {
		t.Fatalf("%q %+v", anonymized, events)
	}
	if turn.Delta()["[EMAIL_1]"] != "a@example.com" || turn.Revision() != 2 {
		t.Fatal(turn.Snapshot())
	}
	if store.scopes["cht_1"].dictionary["[EMAIL_1]"] != "a@example.com" {
		t.Fatal("observer mutation reached store")
	}
}

func TestTurnObserverFailureHidesTextAndKeepsCommittedDelta(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	turn, service := serviceTurn(t, store, nil)
	var observedDelta map[string]string
	var observedTurnDelta map[string]string
	var observedRevision, observedTurnRevision int64
	turn.SetObserver(func(delta map[string]string, revision int64) error {
		observedDelta = copyMapping(delta)
		observedRevision = revision
		observedTurnDelta = turn.Delta()
		observedTurnRevision = turn.Revision()
		return errors.New("observer rejected a@example.com and [EMAIL_1]")
	})
	anonymized, err := turn.Text(context.Background(), "a@example.com")
	if anonymized != "" {
		t.Fatalf("returned protected text %q", anonymized)
	}
	if !errors.Is(err, ErrObserver) || err.Error() != ErrObserver.Error() {
		t.Fatalf("error = %v", err)
	}
	if observedRevision != 2 || observedTurnRevision != 2 || observedDelta["[EMAIL_1]"] != "a@example.com" || observedTurnDelta["[EMAIL_1]"] != "a@example.com" {
		t.Fatalf("observer delta = %v revision = %d turn delta = %v turn revision = %d", observedDelta, observedRevision, observedTurnDelta, observedTurnRevision)
	}
	if turn.Delta()["[EMAIL_1]"] != "a@example.com" || turn.Revision() != 2 {
		t.Fatal(turn.Snapshot())
	}
	recovered, recoverErr := service.Recover(context.Background(), turn.Scope(), turn.Claim().TurnID)
	if recoverErr != nil || recovered.Delta["[EMAIL_1]"] != "a@example.com" || recovered.Dictionary["[EMAIL_1]"] != "a@example.com" || recovered.Revision != 2 {
		t.Fatalf("recovered = %+v error = %v", recovered, recoverErr)
	}
}

func TestTurnObserverFailurePreservesContextCancellation(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name   string
		err    error
		target error
	}{
		{name: "canceled", err: fmt.Errorf("observer saw a@example.com: %w", context.Canceled), target: context.Canceled},
		{name: "deadline", err: fmt.Errorf("observer saw a@example.com: %w", context.DeadlineExceeded), target: context.DeadlineExceeded},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			store := newMemoryStore()
			turn, _ := serviceTurn(t, store, nil)
			turn.SetObserver(func(delta map[string]string, revision int64) error {
				if turn.Delta()["[EMAIL_1]"] != "a@example.com" {
					t.Errorf("turn delta = %v", turn.Delta())
				}
				return testCase.err
			})
			anonymized, err := turn.Text(context.Background(), "a@example.com")
			if anonymized != "" {
				t.Fatalf("returned protected text %q", anonymized)
			}
			if !errors.Is(err, ErrObserver) || !errors.Is(err, testCase.target) || strings.Contains(err.Error(), "a@example.com") {
				t.Fatalf("error = %v", err)
			}
			if turn.Delta()["[EMAIL_1]"] != "a@example.com" || turn.Revision() != 2 {
				t.Fatal(turn.Snapshot())
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	store := newMemoryStore()
	turn, _ := serviceTurn(t, store, nil)
	turn.SetObserver(func(map[string]string, int64) error {
		return errors.New("observer saw a@example.com")
	})
	anonymized, err := turn.Text(ctx, "a@example.com")
	if anonymized != "" || !errors.Is(err, ErrObserver) || !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "a@example.com") {
		t.Fatal(anonymized, err)
	}
}

func TestTurnConcurrentAllocationAndObserverOrdering(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	turn, _ := serviceTurn(t, store, nil)
	var mutex sync.Mutex
	revisions := make([]int64, 0, 32)
	turn.SetObserver(func(delta map[string]string, revision int64) error {
		if len(delta) != 1 {
			t.Errorf("observer delta = %v", delta)
		}
		_ = turn.Delta()
		_ = turn.Dictionary()
		mutex.Lock()
		revisions = append(revisions, revision)
		mutex.Unlock()
		return nil
	})
	var wait sync.WaitGroup
	errorsChannel := make(chan error, 32)
	for index := 0; index < 32; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			anonymized, err := turn.Text(context.Background(), "user"+strconv.Itoa(index)+"@example.com")
			if err == nil && !strings.HasPrefix(anonymized, "[EMAIL_") {
				err = fmt.Errorf("unexpected anonymized %q", anonymized)
			}
			errorsChannel <- err
		}(index)
	}
	wait.Wait()
	close(errorsChannel)
	for err := range errorsChannel {
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(turn.Delta()) != 32 || turn.Revision() != 33 {
		t.Fatal(len(turn.Delta()), turn.Revision())
	}
	mutex.Lock()
	defer mutex.Unlock()
	if len(revisions) != 32 {
		t.Fatal(revisions)
	}
	for index, revision := range revisions {
		if revision != int64(index+2) {
			t.Fatalf("observer order = %v", revisions)
		}
	}
}

func TestTurnPersistenceFailureDoesNotExposeText(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	turn, _ := serviceTurn(t, store, nil)
	store.failSave = errors.New("disk unavailable")
	observed := 0
	turn.SetObserver(func(map[string]string, int64) error { observed++; return nil })
	anonymized, err := turn.Text(context.Background(), "a@example.com")
	if anonymized != "" || err == nil || !strings.Contains(err.Error(), "disk unavailable") {
		t.Fatal(anonymized, err)
	}
	if len(turn.Delta()) != 0 || turn.Revision() != 1 || observed != 0 {
		t.Fatal(turn.Snapshot(), observed)
	}
	store.failSave = nil
	anonymized, err = turn.Text(context.Background(), "a@example.com")
	if err != nil || anonymized != "[EMAIL_1]" || turn.Delta()["[EMAIL_1]"] != "a@example.com" || turn.Revision() != 2 || observed != 1 {
		t.Fatal(anonymized, err, turn.Snapshot(), observed)
	}
}

func TestTurnRejectsRebindingEchoAndUnknownReferences(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	service, err := NewService(AnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		return "[EMAIL_2]", map[string]string{"[EMAIL_1]": "Alice"}, nil
	}), store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	anonymized, err := turn.Text(context.Background(), "Alice")
	if anonymized != "" || !errors.Is(err, ErrInvalidResponse) || !errors.Is(err, ErrDictionaryConflict) {
		t.Fatal(anonymized, err)
	}
	if store.saveCalls != 0 || len(turn.Delta()) != 0 {
		t.Fatal(store.saveCalls, turn.Snapshot())
	}
	service, err = NewService(AnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		return "[EMAIL_9]", map[string]string{"[EMAIL_2]": "Bob"}, nil
	}), store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err = service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_2", APIKeyID: "key_1", Token: "claim_2", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	anonymized, err = turn.Text(context.Background(), "Bob")
	if anonymized != "" || !errors.Is(err, ErrInvalidResponse) || !errors.Is(err, ErrPlaceholder) {
		t.Fatal(anonymized, err)
	}
}

func TestTurnRejectsKnownPlaceholderDeanonymization(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	service, err := NewService(AnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		return "Alice", map[string]string{}, nil
	}), store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, map[string]string{"[EMAIL_1]": "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	observed := 0
	turn.SetObserver(func(map[string]string, int64) error { observed++; return nil })
	anonymized, err := turn.Text(context.Background(), "[EMAIL_1]")
	if anonymized != "" || !errors.Is(err, ErrInvalidResponse) || !errors.Is(err, ErrPlaceholder) {
		t.Fatal(anonymized, err)
	}
	if store.saveCalls != 0 || observed != 0 || len(turn.Delta()) != 0 || turn.Revision() != 1 {
		t.Fatal(store.saveCalls, observed, turn.Snapshot())
	}
}

func TestTurnNoDeltaSkipsSaveAndObserver(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	service, err := NewService(AnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		return text, map[string]string{}, nil
	}), store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	observed := 0
	turn.SetObserver(func(map[string]string, int64) error { observed++; return nil })
	anonymized, err := turn.Text(context.Background(), "plain text")
	if err != nil || anonymized != "plain text" || observed != 0 || store.saveCalls != 0 || turn.Revision() != 1 {
		t.Fatal(anonymized, err, observed, store.saveCalls, turn.Revision())
	}
}

func TestTurnContextAndSnapshotCopies(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	var captured *Turn
	service, err := NewService(AnalyzerFunc(func(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		turn, ok := TurnFromContext(ctx)
		if !ok || turn != captured {
			return "", nil, ErrInvalidText
		}
		return text, map[string]string{}, nil
	}), store)
	if err != nil {
		t.Fatal(err)
	}
	captured, err = service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = captured.Text(context.Background(), "plain"); err != nil {
		t.Fatal(err)
	}
	ctx := WithTurn(context.Background(), captured)
	if got, ok := TurnFromContext(ctx); !ok || got != captured {
		t.Fatal(got, ok)
	}
	if _, ok := TurnFromContext(context.Background()); ok {
		t.Fatal("turn found in empty context")
	}
	snapshot := captured.Snapshot()
	dictionary := captured.Dictionary()
	delta := captured.Delta()
	dictionary["[EMAIL_1]"] = "mutated"
	delta["[EMAIL_1]"] = "mutated"
	snapshot.Dictionary["[EMAIL_1]"] = "mutated"
	if len(captured.Dictionary()) != 0 || len(captured.Delta()) != 0 || captured.Scope().ChatID != "cht_1" || captured.Claim().TurnID != "cmpl_1" {
		t.Fatal(captured.Snapshot())
	}
}

func TestBeginValidationRecoverForkAndJSON(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	service, err := NewService(emailAnalyzer(t), store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.Begin(context.Background(), Scope{}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil); !errors.Is(err, ErrInvalidScope) {
		t.Fatal(err)
	}
	if _, err = service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{}, nil); !errors.Is(err, ErrInvalidClaim) {
		t.Fatal(err)
	}
	if _, err = service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, map[string]string{"bad": "x"}); !errors.Is(err, ErrInvalidDictionary) {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	value := map[string]any{
		"role":    "user",
		"content": "write to a@example.com",
		"nested":  []any{map[string]any{"role": "assistant", "content": "second"}},
		"count":   4,
	}
	converted, err := turn.AnonymizeJSON(context.Background(), value)
	if err != nil {
		t.Fatal(err)
	}
	result := converted.(map[string]any)
	if result["role"] != "user" || result["content"] != "[EMAIL_1]" || result["count"] != 4 {
		t.Fatal(result)
	}
	nested := result["nested"].([]any)[0].(map[string]any)
	if nested["role"] != "assistant" || nested["content"] != "second" {
		t.Fatal(nested)
	}
	if value["content"] != "write to a@example.com" {
		t.Fatal("JSON helper mutated the input")
	}
	stringMap, err := turn.AnonymizeJSON(context.Background(), map[string]string{"a": "b@example.com", "b": "plain"})
	if err != nil || stringMap.(map[string]string)["a"] != "[EMAIL_2]" || stringMap.(map[string]string)["b"] != "plain" {
		t.Fatal(stringMap, err)
	}
	stringSlice, err := turn.AnonymizeJSON(context.Background(), []string{"c@example.com", "plain"})
	if err != nil || stringSlice.([]string)[0] != "[EMAIL_3]" || stringSlice.([]string)[1] != "plain" {
		t.Fatal(stringSlice, err)
	}
	recovered, err := service.Recover(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, "cmpl_1")
	if err != nil || recovered.Delta["[EMAIL_1]"] != "write to a@example.com" || len(recovered.Dictionary) != 3 {
		t.Fatal(recovered, err)
	}
	forked, err := service.Fork(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_2"})
	if err != nil || len(forked.Dictionary) != 3 {
		t.Fatal(forked, err)
	}
	if _, err = service.Fork(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_2"}); !errors.Is(err, ErrForkConflict) {
		t.Fatal(err)
	}
}

type validateSeedStore struct {
	Store
	snapshot    Snapshot
	recoverErr  error
	recoverCall int
	turnID      string
}

func (s *validateSeedStore) Recover(_ context.Context, _ Scope, turnID string) (Snapshot, error) {
	s.recoverCall++
	s.turnID = turnID
	return s.snapshot, s.recoverErr
}

func TestValidateSeedTreatsMissingScopeAsFreshAndSkipsEmptyOverlay(t *testing.T) {
	t.Parallel()
	store := &validateSeedStore{recoverErr: ErrNotFound}
	service, err := NewService(AnalyzerFunc(func(context.Context, string, map[string]string) (string, map[string]string, error) {
		return "", nil, nil
	}), store)
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	seed := map[string]string{"[EMAIL_1]": "alice@example.test"}
	if err = service.ValidateSeed(context.Background(), scope, seed); err != nil {
		t.Fatal(err)
	}
	if store.recoverCall != 1 || store.turnID != "" {
		t.Fatalf("recover calls=%d turnID=%q", store.recoverCall, store.turnID)
	}
	if err = service.ValidateSeed(context.Background(), scope, nil); err != nil {
		t.Fatal(err)
	}
	if store.recoverCall != 1 {
		t.Fatalf("empty seed made %d Recover calls", store.recoverCall-1)
	}
}

func TestValidateSeedChecksCurrentScopeWithoutMutatingMappings(t *testing.T) {
	t.Parallel()
	base := map[string]string{"[EMAIL_1]": "Alice@example.test"}
	store := &validateSeedStore{snapshot: Snapshot{Dictionary: base, Revision: 4}}
	service, err := NewService(AnalyzerFunc(func(context.Context, string, map[string]string) (string, map[string]string, error) {
		return "", nil, nil
	}), store)
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	for _, test := range []struct {
		name string
		seed map[string]string
		want error
	}{
		{name: "placeholder rebind", seed: map[string]string{"[EMAIL_1]": "bob@example.test"}, want: ErrDictionaryConflict},
		{name: "normalized alias", seed: map[string]string{"[FULLNAME_1]": "  ALICE@example.test  "}, want: ErrDictionaryConflict},
		{name: "valid extension", seed: map[string]string{"[ORG_1]": "Envai"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := cloneSnapshot(store.snapshot)
			seedBefore := make(map[string]string, len(test.seed))
			for key, value := range test.seed {
				seedBefore[key] = value
			}
			err := service.ValidateSeed(context.Background(), scope, test.seed)
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("validation error=%v, want %v", err, test.want)
			}
			if test.want == nil && err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(store.snapshot.Dictionary, before.Dictionary) || !maps.Equal(test.seed, seedBefore) {
				t.Fatal("validation mutated an input mapping")
			}
		})
	}
}

func TestValidateSeedRejectsInvalidInputBeforeRecovery(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		scope Scope
		seed  map[string]string
		want  error
	}{
		{name: "invalid scope", scope: Scope{}, seed: map[string]string{"[EMAIL_1]": "alice@example.test"}, want: ErrInvalidScope},
		{name: "invalid mapping", scope: Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, seed: map[string]string{"bad": "alice@example.test"}, want: ErrInvalidDictionary},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &validateSeedStore{}
			service, err := NewService(AnalyzerFunc(func(context.Context, string, map[string]string) (string, map[string]string, error) {
				return "", nil, nil
			}), store)
			if err != nil {
				t.Fatal(err)
			}
			if err = service.ValidateSeed(context.Background(), test.scope, test.seed); !errors.Is(err, test.want) {
				t.Fatalf("validation error=%v, want %v", err, test.want)
			}
			if store.recoverCall != 0 {
				t.Fatalf("invalid input made %d Recover calls", store.recoverCall)
			}
		})
	}
}

func TestValidateSeedFailsClosedOnUnavailableOrInvalidCurrentState(t *testing.T) {
	t.Parallel()
	storeFailure := errors.New("store unavailable")
	for _, test := range []struct {
		name     string
		snapshot Snapshot
		storeErr error
		wantErr  error
	}{
		{name: "corrupt", storeErr: ErrCorrupt, wantErr: ErrCorrupt},
		{name: "expired", storeErr: ErrExpired, wantErr: ErrExpired},
		{name: "store failure", storeErr: storeFailure, wantErr: storeFailure},
		{name: "invalid snapshot", snapshot: Snapshot{Dictionary: nil, Revision: 1}, wantErr: ErrCorrupt},
		{name: "missing revision", snapshot: Snapshot{Dictionary: map[string]string{}}, wantErr: ErrCorrupt},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := &validateSeedStore{snapshot: test.snapshot, recoverErr: test.storeErr}
			service, err := NewService(AnalyzerFunc(func(context.Context, string, map[string]string) (string, map[string]string, error) {
				return "", nil, nil
			}), store)
			if err != nil {
				t.Fatal(err)
			}
			seed := map[string]string{"[EMAIL_1]": "alice@example.test"}
			err = service.ValidateSeed(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, seed)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("validation error=%v, want %v", err, test.wantErr)
			}
			if store.recoverCall != 1 {
				t.Fatalf("recover calls=%d", store.recoverCall)
			}
		})
	}
}
