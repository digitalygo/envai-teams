package completions

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

// Exercises real PostgreSQL receipt storage and ordinary idempotent journal
// admission on the same live chat row, including exact prefix and rollback.
func TestClientContextImportRealPG(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	store := chatcontext.NewStore(pool)
	seed := []byte(`[{"role":"user","content":"selected fixture"},{"role":"assistant","content":"prior answer"}]`)
	digest := strings.Repeat("a", 64)
	if err := store.ImportFresh(ctx, r.ProjectID, r.WorkspaceID, r.ChatID, r.TeamID, r.APIKeyID, digest, seed); err != nil {
		t.Fatal(err)
	}
	if state, err := store.ReadImport(ctx, r.ProjectID, r.WorkspaceID, r.ChatID); err != nil || !state.Pending || state.Digest != digest {
		t.Fatalf("pending receipt: %v", err)
	}
	if err := store.ImportFresh(ctx, r.ProjectID, r.WorkspaceID, r.ChatID, r.TeamID, r.APIKeyID, digest, seed); err != nil {
		t.Fatal("exact import replay", err)
	}
	if err := store.ImportFresh(ctx, r.ProjectID, r.WorkspaceID, r.ChatID, r.TeamID, r.APIKeyID, strings.Repeat("b", 64), seed); !errors.Is(err, chatcontext.ErrImportConflict) {
		t.Fatalf("changed import accepted: %v", err)
	}
	if err := store.Upsert(ctx, r.ProjectID, r.WorkspaceID, r.ChatID, []byte(`[]`), nil); err == nil {
		t.Fatal("pending seed overwritten")
	}
	if _, err := j.Accept(ctx, r); !errors.Is(err, ErrContextImportConflict) {
		t.Fatalf("missing digest/admission accepted: %v", err)
	}
	inputID := usage.ID("cmi_")
	if _, err := pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,snapshot_state,retention_days,created_at,updated_at)
VALUES($1,$2,$3,$4,$5,'fixture-key',repeat('c',64),$6,'new user','new user','[]','ready',14,now(),now())`, inputID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.ID); err != nil {
		t.Fatal(err)
	}
	good := []byte(`[{"role":"user","content":"selected fixture"},{"role":"assistant","content":"prior answer"},{"role":"user","content":"new user"}]`)
	bad := []byte(`[{"role":"user","content":"wrong branch"},{"role":"assistant","content":"prior answer"},{"role":"user","content":"new user"}]`)
	r.ContextDigest = strings.Repeat("b", 64)
	if _, err := j.AcceptInput(ctx, r, inputID, good); !errors.Is(err, ErrContextImportConflict) {
		t.Fatalf("wrong digest accepted: %v", err)
	}
	r.ContextDigest = digest
	if _, err := j.AcceptInput(ctx, r, inputID, bad); !errors.Is(err, ErrContextImportConflict) {
		t.Fatalf("wrong context prefix accepted: %v", err)
	}
	var accepted bool
	if err := pool.QueryRow(ctx, `SELECT accepted_at IS NOT NULL FROM chat_message_inputs WHERE id=$1`, inputID).Scan(&accepted); err != nil || accepted {
		t.Fatalf("rejected admission mutated input: %v", err)
	}
	if state, err := store.ReadImport(ctx, r.ProjectID, r.WorkspaceID, r.ChatID); err != nil || !state.Pending {
		t.Fatalf("rejected seed consumed: %v", err)
	}
	claim, err := j.AcceptInput(ctx, r, inputID, good)
	if err != nil || claim.Replayed {
		t.Fatalf("valid exact import admission: %v", err)
	}
	if state, err := store.ReadImport(ctx, r.ProjectID, r.WorkspaceID, r.ChatID); err != nil || state.Pending || state.Digest != digest {
		t.Fatalf("receipt not consumed: %v", err)
	}
	if replay, err := j.AcceptInput(ctx, r, inputID, good); err != nil || !replay.Replayed {
		t.Fatalf("accepted replay: %v", err)
	}
	if err := store.ImportFresh(ctx, r.ProjectID, r.WorkspaceID, r.ChatID, r.TeamID, r.APIKeyID, digest, seed); !errors.Is(err, chatcontext.ErrImportConflict) {
		t.Fatalf("consumed import reinitialized: %v", err)
	}
	if err := j.Finish(ctx, terminalFixture(r, claim)); err != nil {
		t.Fatal(err)
	}
	next := r
	next.ID = usage.ID("cmpl_")
	next.ContextDigest = ""
	if _, err := j.Accept(ctx, next); err != nil {
		t.Fatalf("ordinary following turn failed: %v", err)
	}
}

func TestClientContextImportConcurrentRealPG(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	store := chatcontext.NewStore(pool)
	seed := []byte(`[{"role":"user","content":"fixture"},{"role":"assistant","content":"answer"}]`)
	digests := []string{strings.Repeat("a", 64), strings.Repeat("b", 64)}
	type result struct {
		digest string
		err    error
	}
	out := make(chan result, 2)
	start := make(chan struct{})
	for _, digest := range digests {
		go func(d string) {
			<-start
			out <- result{d, store.ImportFresh(ctx, r.ProjectID, r.WorkspaceID, r.ChatID, r.TeamID, r.APIKeyID, d, seed)}
		}(digest)
	}
	close(start)
	a, b := <-out, <-out
	var winner string
	if a.err == nil && errors.Is(b.err, chatcontext.ErrImportConflict) {
		winner = a.digest
	} else if b.err == nil && errors.Is(a.err, chatcontext.ErrImportConflict) {
		winner = b.digest
	} else {
		t.Fatalf("concurrent import outcomes: %v %v", a.err, b.err)
	}
	r.ContextDigest = winner
	next := r
	next.ID = usage.ID("cmpl_")
	inputs := []string{usage.ID("cmi_"), usage.ID("cmi_")}
	for i, record := range []Record{r, next} {
		if _, err := pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,snapshot_state,retention_days,created_at,updated_at)
VALUES($1,$2,$3,$4,$5,$6,repeat('c',64),$7,'new','new','[]','ready',14,now(),now())`, inputs[i], r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, inputs[i], record.ID); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := []byte(`[{"role":"user","content":"fixture"},{"role":"assistant","content":"answer"},{"role":"user","content":"new"}]`)
	admissions := make(chan error, 2)
	admit := make(chan struct{})
	for i, record := range []Record{r, next} {
		go func(rec Record, input string) {
			<-admit
			_, err := j.AcceptInput(ctx, rec, input, snapshot)
			admissions <- err
		}(record, inputs[i])
	}
	close(admit)
	first, second := <-admissions, <-admissions
	if !((first == nil && errors.Is(second, ErrContextImportConflict)) || (second == nil && errors.Is(first, ErrContextImportConflict))) {
		t.Fatalf("dual admission outcomes: %v %v", first, second)
	}
	var journalCount, acceptedCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM execution_turn_journal WHERE chat_id=$1`, r.ChatID).Scan(&journalCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM chat_message_inputs WHERE chat_id=$1 AND accepted_at IS NOT NULL`, r.ChatID).Scan(&acceptedCount); err != nil {
		t.Fatal(err)
	}
	if journalCount != 1 || acceptedCount != 1 {
		t.Fatalf("duplicate paid admission: %d %d", journalCount, acceptedCount)
	}
}

func TestClientContextSummaryRealPG(t *testing.T) {
	pool, j, r := journalFixture(t)
	ctx := context.Background()
	store := chatcontext.NewStore(pool)
	if fresh, err := store.SummaryFresh(ctx, r.ProjectID, r.WorkspaceID, r.ChatID); err != nil || !fresh {
		t.Fatalf("fresh: %v %v", fresh, err)
	}
	r.ContextSummary = true
	input := usage.ID("cmi_")
	if _, err := pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,snapshot_state,retention_days,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'summary-key',repeat('c',64),$6,'summary','summary','[]','ready',14,now(),now())`, input, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ChatID, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := j.AcceptInput(ctx, r, input, []byte(`[{"role":"user","content":"first"},{"role":"user","content":"second"}]`)); !errors.Is(err, ErrContextImportConflict) {
		t.Fatalf("multiple messages admitted %v", err)
	}
	good := []byte(`[{"role":"user","content":"summary"}]`)
	claim, err := j.AcceptInput(ctx, r, input, good)
	if err != nil || claim.Replayed {
		t.Fatalf("summary admission %v", err)
	}
	if state, err := store.ReadImport(ctx, r.ProjectID, r.WorkspaceID, r.ChatID); err != nil || !state.SummaryConsumed {
		t.Fatalf("missing one-shot marker %v", err)
	}
	if replay, err := j.AcceptInput(ctx, r, input, good); err != nil || !replay.Replayed {
		t.Fatalf("idempotent summary replay: %v", err)
	}
	if err := j.Finish(ctx, terminalFixture(r, claim)); err != nil {
		t.Fatal(err)
	}
	if fresh, err := store.SummaryFresh(ctx, r.ProjectID, r.WorkspaceID, r.ChatID); err != nil || fresh {
		t.Fatalf("used chat fresh %v %v", fresh, err)
	}
	next := r
	next.ID = usage.ID("cmpl_")
	next.ContextSummary = false
	if _, err := j.Accept(ctx, next); !errors.Is(err, ErrContextImportConflict) {
		t.Fatalf("ordinary turn on one-shot chat: %v", err)
	}
}
