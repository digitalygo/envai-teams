package pii

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fileAnalyzerFunc func(context.Context, []FileInput, string, map[string]string) (FileResult, error)

func (f fileAnalyzerFunc) AnalyzeFiles(ctx context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
	return f(ctx, files, text, dictionary)
}

func (f fileAnalyzerFunc) IsPinned() bool {
	return true
}

type unpinnedFileAnalyzerFunc fileAnalyzerFunc

func (f unpinnedFileAnalyzerFunc) AnalyzeFiles(ctx context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
	return fileAnalyzerFunc(f)(ctx, files, text, dictionary)
}

func (f unpinnedFileAnalyzerFunc) IsPinned() bool {
	return false
}

func fileServiceTurn(t *testing.T, store *memoryStore, files FileAnalyzer, seed map[string]string) (*Turn, *Service) {
	t.Helper()
	service, err := NewServiceWithFileAnalyzer(emailAnalyzer(t), files, store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, seed)
	if err != nil {
		t.Fatal(err)
	}
	return turn, service
}

func TestTurnFilesSavesCombinedDeltaOnce(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	analyzer := fileAnalyzerFunc(func(_ context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
		if len(files) != 2 || text != "" {
			t.Errorf("files=%d text=%q", len(files), text)
		}
		return FileResult{Files: []string{"First [EMAIL_1] value", "Second [EMAIL_1] value"}, Delta: map[string]string{"[EMAIL_1]": "synthetic@example.test"}}, nil
	})
	turn, _ := fileServiceTurn(t, store, analyzer, nil)
	observedCalls := 0
	var observedDelta map[string]string
	var observedRevision int64
	turn.SetObserver(func(delta map[string]string, revision int64) error {
		observedCalls++
		observedDelta = copyMapping(delta)
		observedRevision = revision
		return nil
	})
	result, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-1")}, {MIME: "application/pdf", Data: []byte("%PDF-2")}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 2 || result.Files[0] != "First [EMAIL_1] value" {
		t.Fatalf("result = %+v", result)
	}
	if store.saveCalls != 1 {
		t.Fatalf("saveCalls = %d, want 1", store.saveCalls)
	}
	if turn.Revision() != 2 {
		t.Fatalf("revision = %d, want 2", turn.Revision())
	}
	if observedCalls != 1 || observedDelta["[EMAIL_1]"] != "synthetic@example.test" || observedRevision != 2 {
		t.Fatalf("observer calls=%d delta=%+v rev=%d", observedCalls, observedDelta, observedRevision)
	}
	if turn.Delta()["[EMAIL_1]"] != "synthetic@example.test" {
		t.Fatalf("delta = %+v", turn.Delta())
	}
}

func TestTurnFilesEmptyDeltaIsIdempotent(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	analyzer := fileAnalyzerFunc(func(_ context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"No personal data"}, Delta: map[string]string{}}, nil
	})
	turn, _ := fileServiceTurn(t, store, analyzer, nil)
	calls := 0
	turn.SetObserver(func(delta map[string]string, revision int64) error {
		calls++
		return nil
	})
	result, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-clean")}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Files[0] != "No personal data" {
		t.Fatalf("result = %+v", result)
	}
	if store.saveCalls != 1 || calls != 0 || turn.Revision() != 2 || !turn.PinRequired() {
		t.Fatalf("saveCalls=%d observer=%d revision=%d pinRequired=%v", store.saveCalls, calls, turn.Revision(), turn.PinRequired())
	}
	if _, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-clean")}}, ""); err != nil {
		t.Fatal(err)
	}
	if store.saveCalls != 1 || calls != 0 || turn.Revision() != 2 || !turn.PinRequired() {
		t.Fatalf("pinned saveCalls=%d observer=%d revision=%d pinRequired=%v", store.saveCalls, calls, turn.Revision(), turn.PinRequired())
	}
}

func TestTurnFilesKnownSeedEmptyDeltaPinsAndInherits(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	seed := map[string]string{"[EMAIL_1]": "known@example.test"}
	analyzer := fileAnalyzerFunc(func(_ context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"Contact [EMAIL_1] for details"}, Delta: map[string]string{}}, nil
	})
	turn, service := fileServiceTurn(t, store, analyzer, seed)
	calls := 0
	turn.SetObserver(func(delta map[string]string, revision int64) error {
		calls++
		return nil
	})
	result, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-known")}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Files[0] != "Contact [EMAIL_1] for details" || len(result.Delta) != 0 {
		t.Fatalf("result = %+v", result)
	}
	if store.saveCalls != 1 || calls != 0 || turn.Revision() != 2 || !turn.PinRequired() {
		t.Fatalf("saveCalls=%d observer=%d revision=%d pinRequired=%v", store.saveCalls, calls, turn.Revision(), turn.PinRequired())
	}
	if len(turn.Delta()) != 0 || turn.Dictionary()["[EMAIL_1]"] != "known@example.test" {
		t.Fatalf("delta=%+v dictionary=%+v", turn.Delta(), turn.Dictionary())
	}
	recovered, err := store.Recover(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, "")
	if err != nil || !recovered.PinRequired || recovered.Revision != 2 {
		t.Fatalf("recovered=%+v error=%v", recovered, err)
	}
	next, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_2", APIKeyID: "key_1", Token: "claim_2", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !next.PinRequired() || next.Dictionary()["[EMAIL_1]"] != "known@example.test" {
		t.Fatalf("next pinRequired=%v dictionary=%+v", next.PinRequired(), next.Dictionary())
	}
	forked, err := service.Fork(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_2"})
	if err != nil || !forked.PinRequired {
		t.Fatalf("forked=%+v error=%v", forked, err)
	}
}

func TestPostgresStoreSaveFilesEmptyDeltaPins(t *testing.T) {
	t.Parallel()
	db := &metadataTestDB{tx: &metadataTestTx{claim: Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}}}
	store, err := NewPostgresStore(db, testKeyring(t, "active", 1), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	claim := Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}
	begin, err := store.Begin(context.Background(), scope, claim, map[string]string{"[EMAIL_1]": "known@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := store.SaveFiles(context.Background(), scope, claim, begin, begin.Dictionary, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.PinRequired || saved.Revision != 2 || saved.TurnRevision != 2 || len(saved.Delta) != 0 || saved.Dictionary["[EMAIL_1]"] != "known@example.test" {
		t.Fatalf("saved=%+v", saved)
	}
	if len(db.tx.journalRevs) != 2 || db.tx.journalRevs[0] != 1 || db.tx.journalRevs[1] != 2 {
		t.Fatalf("journal revisions=%v", db.tx.journalRevs)
	}
}

func TestTurnFilesRepeatedDataRequiresOneMapping(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	analyzer := fileAnalyzerFunc(func(_ context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"Value [EMAIL_1] and [EMAIL_2]"}, Delta: map[string]string{"[EMAIL_1]": "same@example.test", "[EMAIL_2]": "same@example.test"}}, nil
	})
	turn, _ := fileServiceTurn(t, store, analyzer, nil)
	_, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-dup")}}, "")
	if err == nil {
		t.Fatal("duplicate mapping accepted")
	}
	if store.saveCalls != 0 {
		t.Fatalf("saveCalls = %d, want 0", store.saveCalls)
	}
}

func TestTurnFilesRejectsIncoherentSeed(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	analyzer := fileAnalyzerFunc(func(_ context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"Value [EMAIL_2]"}, Delta: map[string]string{"[EMAIL_2]": "known@example.test"}}, nil
	})
	turn, _ := fileServiceTurn(t, store, analyzer, map[string]string{"[EMAIL_1]": "known@example.test"})
	_, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-seed")}}, "")
	if err == nil {
		t.Fatal("incoherent seed delta accepted")
	}
	if store.saveCalls != 0 {
		t.Fatalf("saveCalls = %d, want 0", store.saveCalls)
	}
}

func TestTurnFilesRejectsAnalyzerFailures(t *testing.T) {
	t.Parallel()
	boom := errors.New("analyzer unavailable")
	cases := []struct {
		name     string
		analyzer FileAnalyzer
		files    []FileInput
		text     string
	}{
		{name: "analyzer_error", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{}, ErrUnavailable
		}), files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-f")}}, text: ""},
		{name: "malformed_count", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{Files: []string{"Only"}, Delta: map[string]string{}}, nil
		}), files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-a")}, {MIME: "application/pdf", Data: []byte("%PDF-b")}}, text: ""},
		{name: "invalid_utf8", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{Files: []string{string([]byte{0xff})}, Delta: map[string]string{}}, nil
		}), files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-u")}}, text: ""},
		{name: "aggregate_too_large", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{Files: []string{strings.Repeat("a", MaxAggregateChars+1)}, Delta: map[string]string{}}, nil
		}), files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-L")}}, text: ""},
		{name: "unknown_placeholder", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{Files: []string{"Body [EMAIL_9]"}, Delta: map[string]string{}}, nil
		}), files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-p")}}, text: ""},
		{name: "delta_absent", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{Files: []string{"Body"}, Delta: map[string]string{"[EMAIL_1]": "synthetic@example.test"}}, nil
		}), files: []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-d")}}, text: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := newMemoryStore()
			turn, _ := fileServiceTurn(t, store, tc.analyzer, nil)
			if _, err := turn.Files(context.Background(), tc.files, tc.text); err == nil {
				t.Fatal("analyzer failure accepted")
			}
			if store.saveCalls != 0 {
				t.Fatalf("saveCalls = %d, want 0", store.saveCalls)
			}
			_ = boom
		})
	}
}

func TestTurnFilesRequiresFileAnalyzer(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	service, err := NewService(emailAnalyzer(t), store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-n")}}, ""); err == nil {
		t.Fatal("missing file analyzer accepted")
	}
	if store.saveCalls != 0 {
		t.Fatalf("saveCalls = %d, want 0", store.saveCalls)
	}
}

func TestTurnFilesRejectsBlankOutputs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		analyzer FileAnalyzer
		text     string
	}{
		{name: "blank_file", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{Files: []string{"   "}, Delta: map[string]string{}}, nil
		})},
		{name: "blank_text", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{Files: []string{"Body"}, Text: " ", HasText: true, Delta: map[string]string{}}, nil
		}), text: "Summarize"},
		{name: "nil_delta", analyzer: fileAnalyzerFunc(func(context.Context, []FileInput, string, map[string]string) (FileResult, error) {
			return FileResult{Files: []string{"Body"}}, nil
		})},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := newMemoryStore()
			turn, _ := fileServiceTurn(t, store, tc.analyzer, nil)
			if _, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-b")}}, tc.text); err == nil {
				t.Fatal("blank or unbounded analyzer output accepted")
			}
			if store.saveCalls != 0 {
				t.Fatalf("saveCalls = %d, want 0", store.saveCalls)
			}
		})
	}
}

func TestTurnFilesRejectsNonAdvancingDelta(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	analyzer := fileAnalyzerFunc(func(_ context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"Value [EMAIL_1]"}, Delta: map[string]string{"[EMAIL_1]": "synthetic@example.test"}}, nil
	})
	turn, _ := fileServiceTurn(t, store, analyzer, map[string]string{"[EMAIL_2]": "known@example.test"})
	if _, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-a")}}, ""); err == nil {
		t.Fatal("non-advancing file delta accepted")
	}
	if store.saveCalls != 0 {
		t.Fatalf("saveCalls = %d, want 0", store.saveCalls)
	}
}

func TestTurnFilesRequiresPinnedFileAnalyzer(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	analyzer := unpinnedFileAnalyzerFunc(func(_ context.Context, files []FileInput, text string, dictionary map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"Value [EMAIL_1]"}, Delta: map[string]string{"[EMAIL_1]": "synthetic@example.test"}}, nil
	})
	turn, _ := fileServiceTurn(t, store, analyzer, nil)
	if _, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-p")}}, ""); !errors.Is(err, ErrPinnedTransportRequired) {
		t.Fatalf("error = %v, want ErrPinnedTransportRequired", err)
	}
	if store.saveCalls != 0 {
		t.Fatalf("saveCalls = %d, want 0", store.saveCalls)
	}
}

func TestPinnedScopeRequiresPinnedTextAnalyzer(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	files := fileAnalyzerFunc(func(_ context.Context, _ []FileInput, _ string, _ map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"Contact [EMAIL_1] for details"}, Delta: map[string]string{"[EMAIL_1]": "synthetic@example.test"}}, nil
	})
	unpinnedService, err := NewServiceWithFileAnalyzer(emailAnalyzer(t), files, store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := unpinnedService.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-s")}}, ""); err != nil {
		t.Fatal(err)
	}
	if !turn.PinRequired() {
		t.Fatal("pinRequired = false, want true after file allocations")
	}
	if _, err := turn.Text(context.Background(), "plain follow-up"); !errors.Is(err, ErrPinnedTransportRequired) {
		t.Fatalf("follow-up error = %v, want ErrPinnedTransportRequired", err)
	}
	pinnedAnalyzer := pinnedAnalyzerFunc(func(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		return text, map[string]string{}, nil
	})
	pinnedService, err := NewServiceWithFileAnalyzer(pinnedAnalyzer, files, store)
	if err != nil {
		t.Fatal(err)
	}
	next, err := pinnedService.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_2", APIKeyID: "key_1", Token: "claim_2", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !next.PinRequired() {
		t.Fatal("next turn pinRequired = false, want true")
	}
	if _, err := next.Text(context.Background(), "plain follow-up"); err != nil {
		t.Fatalf("pinned follow-up error = %v", err)
	}
}

func TestForkPropagatesPinRequired(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	files := fileAnalyzerFunc(func(_ context.Context, _ []FileInput, _ string, _ map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"Contact [EMAIL_1] for details"}, Delta: map[string]string{"[EMAIL_1]": "synthetic@example.test"}}, nil
	})
	service, err := NewServiceWithFileAnalyzer(emailAnalyzer(t), files, store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := turn.Files(context.Background(), []FileInput{{MIME: "application/pdf", Data: []byte("%PDF-f")}}, ""); err != nil {
		t.Fatal(err)
	}
	forked, err := service.Fork(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_2"})
	if err != nil {
		t.Fatal(err)
	}
	if !forked.PinRequired {
		t.Fatal("forked pinRequired = false, want true")
	}
	recovered, err := store.Recover(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_2"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !recovered.PinRequired {
		t.Fatal("recovered fork pinRequired = false, want true")
	}
}

func TestTextSavePreservesPinRequired(t *testing.T) {
	t.Parallel()
	store := newMemoryStore()
	store.scopes["cht_1"] = &memoryScope{scope: Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, revision: 1, dictionary: map[string]string{}, pinRequired: true}
	files := fileAnalyzerFunc(func(_ context.Context, _ []FileInput, _ string, _ map[string]string) (FileResult, error) {
		return FileResult{Files: []string{"Body"}, Delta: map[string]string{}}, nil
	})
	pinnedAnalyzer := pinnedAnalyzerFunc(func(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		return "[EMAIL_1]", map[string]string{"[EMAIL_1]": "synthetic@example.test"}, nil
	})
	service, err := NewServiceWithFileAnalyzer(pinnedAnalyzer, files, store)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !turn.PinRequired() {
		t.Fatal("pinRequired = false, want true")
	}
	if _, err := turn.Text(context.Background(), "synthetic@example.test"); err != nil {
		t.Fatal(err)
	}
	if !turn.PinRequired() {
		t.Fatal("pinRequired cleared by text save")
	}
}
