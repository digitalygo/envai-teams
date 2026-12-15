package completions

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
)

func TestProtectedAttachmentInputSkipsRawContextAndReplaysMetadataOnly(t *testing.T) {
	pool, journal, record := journalFixture(t)
	record.Anonymize = true
	ctx := context.Background()
	input, _ := attachmentInputFixture(t, pool, record)
	claim, err := journal.AcceptProtectedInput(ctx, record, input)
	if err != nil {
		t.Fatal(err)
	}
	if claim.TurnID != record.ID || claim.Token == "" || claim.Replayed {
		t.Fatalf("protected claim = %+v", claim)
	}
	var contexts int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM chat_contexts WHERE chat_id=$1`, record.ChatID).Scan(&contexts); err != nil || contexts != 0 {
		t.Fatalf("protected admission context rows = %d error=%v", contexts, err)
	}
	var accepted bool
	if err = pool.QueryRow(ctx, `SELECT accepted_at IS NOT NULL FROM chat_message_inputs WHERE id=$1`, input).Scan(&accepted); err != nil || !accepted {
		t.Fatalf("message input accepted = %v error=%v", accepted, err)
	}
	var reservationPayload, completionPayload []byte
	if err = pool.QueryRow(ctx, `SELECT completion_payload FROM execution_turn_journal WHERE turn_id=$1`, record.ID).Scan(&completionPayload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(completionPayload), "alice@example.test") || strings.Contains(string(completionPayload), "raw context") {
		t.Fatalf("protected completion payload retained raw content: %s", completionPayload)
	}
	entry, err := journal.Spool.Entry(ctx, "turn_"+record.ID)
	if err != nil || len(entry) == 0 {
		t.Fatalf("protected spool reservation = %s error=%v", entry, err)
	}
	reservationPayload = entry
	if strings.Contains(string(reservationPayload), "alice@example.test") {
		t.Fatalf("protected spool reservation retained raw content: %s", reservationPayload)
	}
	var reservation Terminal
	if err = json.Unmarshal(reservationPayload, &reservation); err != nil || !reservation.Record.Anonymize {
		t.Fatalf("protected spool reservation metadata = %+v error=%v", reservation.Record, err)
	}
	replay, err := journal.AcceptProtectedInput(ctx, record, input)
	if err != nil || !replay.Replayed || replay.TurnID != record.ID {
		t.Fatalf("protected replay = %+v error=%v", replay, err)
	}
	terminal := terminalFixture(record, claim)
	var terminalPayload []byte
	terminal.Record.Anonymize = true
	terminal.Record.DictionaryRevision = 7
	terminal.Payload, err = json.Marshal(map[string]any{
		"v":      3,
		"data":   map[string]any{"turn_id": record.ID, "anonymize": true, "dictionary_revision": int64(7), "usage": map[string]any{}, "cost": nil},
		"event":  "turn.completed",
		"amount": 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = journal.Finish(ctx, terminal); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = pool.QueryRow(ctx, `SELECT status,terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, record.ID).Scan(&status, &terminalPayload); err != nil || status != "completed" {
		t.Fatalf("protected terminal status = %q error=%v", status, err)
	}
	if strings.Contains(string(terminalPayload), "dictionary_delta") || strings.Contains(string(terminalPayload), "alice@example.test") {
		t.Fatalf("protected terminal payload retained a dictionary: %s", terminalPayload)
	}
	var metadata struct {
		Data map[string]any `json:"data"`
	}
	if err = json.Unmarshal(terminalPayload, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Data["anonymize"] != true || int64(metadata.Data["dictionary_revision"].(float64)) != 7 {
		t.Fatalf("protected terminal metadata = %+v", metadata.Data)
	}
	entry, err = journal.Spool.Entry(ctx, "turn_"+record.ID)
	if err != nil || len(entry) != 0 {
		t.Fatalf("protected spool terminal was not cleared: %s error=%v", entry, err)
	}
	replay, err = journal.AcceptProtectedInput(ctx, record, input)
	if err != nil || !replay.Replayed {
		t.Fatalf("protected replay after finish = %+v error=%v", replay, err)
	}
	var turns, completions int
	if err = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM execution_turn_journal WHERE chat_id=$1),(SELECT count(*) FROM completions WHERE chat_id=$1)`, record.ChatID).Scan(&turns, &completions); err != nil || turns != 1 || completions != 1 {
		t.Fatalf("protected replay rows: turns=%d completions=%d error=%v", turns, completions, err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM chat_contexts WHERE chat_id=$1`, record.ChatID).Scan(&contexts); err != nil || contexts != 0 {
		t.Fatalf("protected replay context rows = %d error=%v", contexts, err)
	}
}

func TestProtectedAttachmentInputRollbackKeepsContextAbsent(t *testing.T) {
	pool, journal, record := journalFixture(t)
	record.Anonymize = true
	ctx := context.Background()
	input, file := attachmentInputFixture(t, pool, record)
	if _, err := pool.Exec(ctx, `UPDATE chat_attachments SET withdrawn_at=clock_timestamp() WHERE id=$1`, file); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.AcceptProtectedInput(ctx, record, input); err == nil {
		t.Fatal("withdrawn attachment accepted")
	}
	var contexts, journals int
	var accepted bool
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_contexts WHERE chat_id=$1),(SELECT count(*) FROM execution_turn_journal WHERE chat_id=$1),accepted_at IS NOT NULL FROM chat_message_inputs WHERE id=$2`, record.ChatID, input).Scan(&contexts, &journals, &accepted); err != nil || contexts != 0 || journals != 0 || accepted {
		t.Fatalf("protected rollback: contexts=%d journals=%d accepted=%v error=%v", contexts, journals, accepted, err)
	}
	if terminal, err := journal.Spool.Entry(ctx, "turn_"+record.ID); err != nil || len(terminal) != 0 {
		t.Fatalf("protected rollback left a spool reservation: %s error=%v", terminal, err)
	}
}

type failAfterFirstBeginDB struct {
	usage.DB
	mu     sync.Mutex
	fail   bool
	begins int
}

func (d *failAfterFirstBeginDB) Begin(ctx context.Context) (pgx.Tx, error) {
	d.mu.Lock()
	d.begins++
	fail := d.fail && d.begins > 1
	d.mu.Unlock()
	if fail {
		return nil, errors.New("database unavailable")
	}
	return d.DB.Begin(ctx)
}

func (d *failAfterFirstBeginDB) setFailure(fail bool) {
	d.mu.Lock()
	d.fail = fail
	d.begins = 0
	d.mu.Unlock()
}

func TestProtectedTerminalSpoolCarriesOnlyFlagAndRevision(t *testing.T) {
	pool, journal, record := journalFixture(t)
	ctx := context.Background()
	record.Anonymize = true
	record.DictionaryRevision = 7
	claim, err := journal.Accept(ctx, record)
	if err != nil {
		t.Fatal(err)
	}
	terminal := terminalFixture(record, claim)
	terminal.Record.Anonymize = true
	terminal.Record.DictionaryRevision = 7
	terminal.Payload, err = json.Marshal(map[string]any{
		"v":           3,
		"event_id":    "evt_protected_spool",
		"event_type":  "turn.completed",
		"occurred_at": time.Now().UTC(),
		"data":        map[string]any{"turn_id": record.ID, "anonymize": true, "dictionary_revision": int64(7), "usage": map[string]any{}, "cost": nil},
	})
	if err != nil {
		t.Fatal(err)
	}
	wrapped := &failAfterFirstBeginDB{DB: journal.DB, fail: true}
	protectedJournal := &Journal{DB: wrapped, Spool: journal.Spool}
	if err = protectedJournal.Finish(ctx, terminal); !errors.Is(err, ErrTurnPending) {
		t.Fatalf("protected finish during outage = %v, want %v", err, ErrTurnPending)
	}
	entry, err := journal.Spool.Entry(ctx, "turn_"+record.ID)
	if err != nil || len(entry) == 0 {
		t.Fatalf("protected spool terminal = %s error=%v", entry, err)
	}
	if strings.Contains(string(entry), "dictionary_delta") || strings.Contains(string(entry), "envelope") || strings.Contains(string(entry), "ciphertext") {
		t.Fatalf("protected spool terminal carries a dictionary: %s", entry)
	}
	var spooled Terminal
	if err = json.Unmarshal(entry, &spooled); err != nil {
		t.Fatal(err)
	}
	if !spooled.Record.Anonymize || spooled.Record.DictionaryRevision != 7 || spooled.EventType != "turn.completed" {
		t.Fatalf("protected spool terminal metadata = %+v", spooled.Record)
	}
	var status string
	var terminalPayload []byte
	if err = pool.QueryRow(ctx, `SELECT status,terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, record.ID).Scan(&status, &terminalPayload); err != nil || status != "running" || len(terminalPayload) != 0 {
		t.Fatalf("journal before recovery: status=%q terminal=%s error=%v", status, terminalPayload, err)
	}
	wrapped.setFailure(false)
	if err = protectedJournal.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	entry, err = journal.Spool.Entry(ctx, "turn_"+record.ID)
	if err != nil || len(entry) != 0 {
		t.Fatalf("protected spool terminal not cleaned: %s error=%v", entry, err)
	}
	if err = pool.QueryRow(ctx, `SELECT status,terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, record.ID).Scan(&status, &terminalPayload); err != nil || status != "completed" {
		t.Fatalf("journal after recovery: status=%q error=%v", status, err)
	}
	var metadata struct {
		Data map[string]any `json:"data"`
	}
	if err = json.Unmarshal(terminalPayload, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Data["anonymize"] != true || int64(metadata.Data["dictionary_revision"].(float64)) != 7 {
		t.Fatalf("recovered protected terminal metadata = %+v", metadata.Data)
	}
	var completionPayload []byte
	if err = pool.QueryRow(ctx, `SELECT completion_payload FROM execution_turn_journal WHERE turn_id=$1`, record.ID).Scan(&completionPayload); err != nil {
		t.Fatal(err)
	}
	var stored Record
	if err = json.Unmarshal(completionPayload, &stored); err != nil {
		t.Fatal(err)
	}
	if !stored.Anonymize || stored.DictionaryRevision != 7 {
		t.Fatalf("recovered protected completion record = %+v", stored)
	}
}
