package pii

import (
	"context"
	"errors"
	"testing"
)

func validSnapshot() Snapshot {
	return Snapshot{
		TurnID:       "cmpl_1",
		Dictionary:   map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob"},
		Delta:        map[string]string{"[EMAIL_2]": "Bob"},
		Seed:         map[string]string{"[EMAIL_1]": "Alice"},
		Revision:     2,
		TurnRevision: 1,
	}
}

func TestValidateSnapshotBranches(t *testing.T) {
	t.Parallel()
	if err := validateSnapshot(validSnapshot()); err != nil {
		t.Fatal(err)
	}
	invalid := []Snapshot{}
	zeroRevision := validSnapshot()
	zeroRevision.Revision = 0
	invalid = append(invalid, zeroRevision)
	zeroTurn := validSnapshot()
	zeroTurn.TurnRevision = 0
	invalid = append(invalid, zeroTurn)
	nilDictionary := validSnapshot()
	nilDictionary.Dictionary = nil
	invalid = append(invalid, nilDictionary)
	nilSeed := validSnapshot()
	nilSeed.Seed = nil
	invalid = append(invalid, nilSeed)
	nilDelta := validSnapshot()
	nilDelta.Delta = nil
	invalid = append(invalid, nilDelta)
	badDictionary := validSnapshot()
	badDictionary.Dictionary = map[string]string{"bad": "Alice"}
	invalid = append(invalid, badDictionary)
	badSeed := validSnapshot()
	badSeed.Seed = map[string]string{"bad": "Alice"}
	invalid = append(invalid, badSeed)
	badDelta := validSnapshot()
	badDelta.Delta = map[string]string{"bad": "Bob"}
	invalid = append(invalid, badDelta)
	overlap := validSnapshot()
	overlap.Delta = map[string]string{"[EMAIL_1]": "Alice"}
	invalid = append(invalid, overlap)
	seedOutside := validSnapshot()
	seedOutside.Seed = map[string]string{"[EMAIL_3]": "Carol"}
	invalid = append(invalid, seedOutside)
	deltaOutside := validSnapshot()
	deltaOutside.Delta = map[string]string{"[EMAIL_3]": "Carol"}
	invalid = append(invalid, deltaOutside)
	for index, snapshot := range invalid {
		if err := validateSnapshot(snapshot); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("case %d error = %v", index, err)
		}
	}
}

func TestValidateSavedSnapshotBranches(t *testing.T) {
	t.Parallel()
	expected := validSnapshot()
	expected.Delta = map[string]string{"[EMAIL_2]": "Bob"}
	saved := validSnapshot()
	saved.Revision = expected.Revision + 1
	saved.TurnRevision = expected.TurnRevision + 1
	saved.Dictionary = map[string]string{"[EMAIL_1]": "Alice", "[EMAIL_2]": "Bob", "[CITY_1]": "Rome"}
	saved.Delta = map[string]string{"[EMAIL_2]": "Bob", "[CITY_1]": "Rome"}
	delta := map[string]string{"[CITY_1]": "Rome"}
	if err := validateSavedSnapshot(saved, expected, saved.Dictionary, delta, false); err != nil {
		t.Fatal(err)
	}
	pinnedSaved := saved
	pinnedSaved.PinRequired = true
	if err := validateSavedSnapshot(pinnedSaved, expected, saved.Dictionary, delta, true); err != nil {
		t.Fatal(err)
	}
	if err := validateSavedSnapshot(saved, expected, saved.Dictionary, delta, true); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	expected.PinRequired = true
	pinnedExpectedSaved := pinnedSaved
	if err := validateSavedSnapshot(pinnedExpectedSaved, expected, saved.Dictionary, delta, false); err != nil {
		t.Fatal(err)
	}
	expected.PinRequired = false
	mutations := []func(*Snapshot){
		func(value *Snapshot) { value.Revision-- },
		func(value *Snapshot) { value.TurnRevision-- },
		func(value *Snapshot) { value.Dictionary = nil },
		func(value *Snapshot) { value.Seed = nil },
		func(value *Snapshot) { value.Delta = map[string]string{"[EMAIL_2]": "Bob"} },
	}
	for index, mutate := range mutations {
		changed := saved
		changed.Dictionary = copyMapping(saved.Dictionary)
		changed.Delta = copyMapping(saved.Delta)
		changed.Seed = copyMapping(saved.Seed)
		mutate(&changed)
		if err := validateSavedSnapshot(changed, expected, saved.Dictionary, delta, false); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("case %d error = %v", index, err)
		}
	}
	if err := validateSavedSnapshot(saved, expected, saved.Dictionary, map[string]string{"[EMAIL_1]": "Alice"}, false); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
}

func TestNewServiceAndHTTPErrorBranches(t *testing.T) {
	t.Parallel()
	if _, err := NewService(nil, nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal(err)
	}
	if _, err := NewService(AnalyzerFunc(func(context.Context, string, map[string]string) (string, map[string]string, error) {
		return "", nil, nil
	}), nil); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal(err)
	}
	if err := (&HTTPError{Status: 500}).Error(); err != "pii: upstream status 500" {
		t.Fatal(err)
	}
	if err := (&HTTPError{Status: 400, Code: "invalid_request"}).Error(); err != "pii: upstream status 400 (invalid_request)" {
		t.Fatal(err)
	}
	if err := (&HTTPError{Status: 400}).Unwrap(); !errors.Is(err, ErrStatus) {
		t.Fatal(err)
	}
	if sanitizeCode("Valid") != "" || sanitizeCode("ok_code") != "" || sanitizeCode("invalid_request") != "invalid_request" {
		t.Fatal("sanitize")
	}
	if sanitizeCode(string(make([]byte, 65))) != "" {
		t.Fatal("long code")
	}
}

func TestAnonymizeJSONBranches(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	turn, _ := serviceTurn(t, store, nil)
	for _, value := range []any{nil, true, 4, map[string]any{}, []any{}, map[string]string{}, []string{}} {
		converted, err := turn.AnonymizeJSON(context.Background(), value)
		if err != nil {
			t.Fatal(err)
		}
		if value == nil && converted != nil {
			t.Fatal(converted)
		}
	}
	if _, err := turn.AnonymizeJSON(context.Background(), string([]byte{0xff})); !errors.Is(err, ErrInvalidText) {
		t.Fatal(err)
	}
	if converted, err := turn.AnonymizeJSON(context.Background(), "   "); err != nil || converted != "   " {
		t.Fatal(converted, err)
	}
	if _, err := turn.AnonymizeJSON(context.Background(), map[string]any{"bad": string([]byte{0xff})}); !errors.Is(err, ErrInvalidText) {
		t.Fatal(err)
	}
	if _, err := turn.AnonymizeJSON(context.Background(), []any{string([]byte{0xff})}); !errors.Is(err, ErrInvalidText) {
		t.Fatal(err)
	}
	if _, err := turn.AnonymizeJSON(context.Background(), map[string]string{"bad": string([]byte{0xff})}); !errors.Is(err, ErrInvalidText) {
		t.Fatal(err)
	}
	if _, err := turn.AnonymizeJSON(context.Background(), []string{string([]byte{0xff})}); !errors.Is(err, ErrInvalidText) {
		t.Fatal(err)
	}
	if _, err := turn.AnonymizeJSON(context.Background(), map[int]string{1: "value"}); !errors.Is(err, ErrUnsupportedJSON) {
		t.Fatal(err)
	}
}

func TestEnvelopeMarshalAndDecodeFailures(t *testing.T) {
	t.Parallel()
	keyring := testKeyring(t, "k1", 1)
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	if _, err := keyring.encrypt(recordScope, scope, "", 1, make(chan int)); !errors.Is(err, ErrCorrupt) {
		t.Fatal(err)
	}
	var opened map[string]string
	for _, sealed := range []string{"not json", `{"v":1,"kid":"k1","nonce":"!!!","ct":"!!!"}`, `{"v":1,"kid":"k1","nonce":"","ct":""}`} {
		if err := keyring.decrypt(recordScope, scope, "", 1, sealed, &opened); !errors.Is(err, ErrCorrupt) {
			t.Fatal(err)
		}
	}
}
