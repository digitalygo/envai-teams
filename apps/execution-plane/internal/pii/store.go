package pii

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type DB interface {
	Begin(context.Context) (pgx.Tx, error)
}

type PostgresStore struct {
	db        DB
	keys      *Keyring
	retention time.Duration
	now       func() time.Time
}

type turnState struct {
	Seed  map[string]string `json:"seed"`
	Delta map[string]string `json:"delta"`
}

type scopeState struct {
	exists      bool
	live        bool
	revision    int64
	dictionary  map[string]string
	pinRequired bool
}

type turnRow struct {
	exists   bool
	live     bool
	apiKeyID string
	token    string
	fence    int64
	revision int64
	state    turnState
}

func NewPostgresStore(db DB, keys *Keyring, retention time.Duration) (*PostgresStore, error) {
	if db == nil || keys == nil {
		return nil, ErrInvalidConfig
	}
	if retention == 0 {
		retention = DefaultRetention
	}
	if retention < 0 {
		return nil, ErrInvalidConfig
	}
	return &PostgresStore{db: db, keys: keys, retention: retention, now: time.Now}, nil
}

func (s *PostgresStore) Begin(ctx context.Context, scope Scope, claim Claim, seed map[string]string) (Snapshot, error) {
	if err := scope.validate(); err != nil {
		return Snapshot{}, err
	}
	if err := claim.validate(); err != nil {
		return Snapshot{}, err
	}
	if err := validateMapping(seed); err != nil {
		return Snapshot{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("pii: begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockChat(ctx, tx, scope); err != nil {
		return Snapshot{}, err
	}
	if err = lockJournal(ctx, tx, scope, claim); err != nil {
		return Snapshot{}, err
	}
	current, err := s.loadScope(ctx, tx, scope, true)
	if err != nil {
		return Snapshot{}, err
	}
	recovery, certified := verifiedRecovery(ctx, scope, seed)
	if certified {
		seed = copyMapping(recovery.dictionary)
	}
	if current.exists && !current.live && !certified {
		return Snapshot{}, ErrExpired
	}
	existingTurn, err := s.loadTurn(ctx, tx, scope, claim.TurnID, true)
	if err != nil {
		return Snapshot{}, err
	}
	if existingTurn.exists {
		if !current.exists {
			return Snapshot{}, ErrCorrupt
		}
		if !existingTurn.live {
			return Snapshot{}, ErrExpired
		}
		if existingTurn.apiKeyID != claim.APIKeyID || existingTurn.token != claim.Token || existingTurn.fence != claim.Fence {
			return Snapshot{}, ErrClaim
		}
		if existingTurn.state.Seed == nil || existingTurn.state.Delta == nil {
			return Snapshot{}, ErrCorrupt
		}
		if err = seedCompatible(existingTurn.state.Seed, seed); err != nil {
			return Snapshot{}, err
		}
		if !mappingSubset(existingTurn.state.Seed, current.dictionary) || !mappingSubset(existingTurn.state.Delta, current.dictionary) {
			return Snapshot{}, ErrCorrupt
		}
		if err = updateJournalPrivacyMetadata(ctx, tx, scope, claim, current.revision); err != nil {
			return Snapshot{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return Snapshot{}, fmt.Errorf("pii: commit begin replay: %w", err)
		}
		return Snapshot{
			TurnID:       claim.TurnID,
			Dictionary:   copyMapping(current.dictionary),
			Delta:        copyMapping(existingTurn.state.Delta),
			Seed:         copyMapping(existingTurn.state.Seed),
			Revision:     current.revision,
			TurnRevision: existingTurn.revision,
			PinRequired:  current.pinRequired,
		}, nil
	}
	if certified {
		if err = checkContextFreshness(ctx, tx, scope, recovery.turnID); err != nil {
			return Snapshot{}, err
		}
	}

	if certified && current.exists {
		if current.revision < recovery.revision {
			return Snapshot{}, ErrRevision
		}
		if _, err = mergeMappings(current.dictionary, seed); err != nil {
			return Snapshot{}, err
		}
	}

	effective, err := mergeMappings(current.dictionary, seed)
	if err != nil {
		return Snapshot{}, err
	}
	expires := s.expiresAt()
	scopeRevision := current.revision
	if !current.exists {
		history, historyErr := hasTurnHistory(ctx, tx, scope)
		if historyErr != nil {
			return Snapshot{}, historyErr
		}
		if history && !certified {
			return Snapshot{}, ErrCorrupt
		}
		initialRevision := int64(1)
		if certified {
			initialRevision = recovery.revision
			current.pinRequired = recovery.pinned
			if recovery.overlayExpanded {
				initialRevision++
				current.pinRequired = true
			}
		}
		sealed, sealErr := s.keys.encrypt(recordScope, scope, "", initialRevision, effective)
		if sealErr != nil {
			return Snapshot{}, sealErr
		}
		if _, err = tx.Exec(ctx, `INSERT INTO pii_dictionary_scopes(chat_id,project_id,workspace_id,revision,envelope,expires_at,created_at,updated_at,pin_required) VALUES($1,$2,$3,$6,$4,$5,clock_timestamp(),clock_timestamp(),$7)`, scope.ChatID, scope.ProjectID, scope.WorkspaceID, sealed, expires, initialRevision, current.pinRequired); err != nil {
			return Snapshot{}, fmt.Errorf("pii: insert scope: %w", err)
		}
		scopeRevision = initialRevision
	} else if !maps.Equal(effective, current.dictionary) {
		scopeRevision = current.revision + 1
		sealed, sealErr := s.keys.encrypt(recordScope, scope, "", scopeRevision, effective)
		if sealErr != nil {
			return Snapshot{}, sealErr
		}
		if err = updateScope(ctx, tx, scope, current.revision, scopeRevision, sealed, expires, current.pinRequired); err != nil {
			return Snapshot{}, err
		}
	} else if _, err = tx.Exec(ctx, `UPDATE pii_dictionary_scopes SET expires_at=$2,updated_at=clock_timestamp() WHERE chat_id=$1 AND project_id=$3 AND workspace_id=$4 AND revision=$5`, scope.ChatID, expires, scope.ProjectID, scope.WorkspaceID, current.revision); err != nil {
		return Snapshot{}, fmt.Errorf("pii: refresh scope: %w", err)
	}
	turnPayload := turnState{Seed: copyMapping(effective), Delta: map[string]string{}}
	sealedTurn, err := s.keys.encrypt(recordTurn, scope, claim.TurnID, 1, turnPayload)
	if err != nil {
		return Snapshot{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO pii_dictionary_turns(turn_id,chat_id,project_id,workspace_id,api_key_id,claim_token,claim_fence,revision,envelope,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,1,$8,$9,clock_timestamp(),clock_timestamp())`, claim.TurnID, scope.ChatID, scope.ProjectID, scope.WorkspaceID, claim.APIKeyID, claim.Token, claim.Fence, sealedTurn, expires); err != nil {
		return Snapshot{}, fmt.Errorf("pii: insert turn: %w", err)
	}
	if err = updateJournalPrivacyMetadata(ctx, tx, scope, claim, scopeRevision); err != nil {
		return Snapshot{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Snapshot{}, fmt.Errorf("pii: commit begin: %w", err)
	}
	return Snapshot{
		TurnID:       claim.TurnID,
		Dictionary:   copyMapping(effective),
		Delta:        map[string]string{},
		Seed:         copyMapping(effective),
		Revision:     scopeRevision,
		TurnRevision: 1,
		PinRequired:  current.pinRequired,
	}, nil
}

func (s *PostgresStore) Save(ctx context.Context, scope Scope, claim Claim, expected Snapshot, dictionary, delta map[string]string) (Snapshot, error) {
	return s.save(ctx, scope, claim, expected, dictionary, delta, false)
}

func (s *PostgresStore) SaveFiles(ctx context.Context, scope Scope, claim Claim, expected Snapshot, dictionary, delta map[string]string) (Snapshot, error) {
	return s.save(ctx, scope, claim, expected, dictionary, delta, true)
}

func (s *PostgresStore) save(ctx context.Context, scope Scope, claim Claim, expected Snapshot, dictionary, delta map[string]string, setPinRequired bool) (Snapshot, error) {
	if err := scope.validate(); err != nil {
		return Snapshot{}, err
	}
	if err := claim.validate(); err != nil {
		return Snapshot{}, err
	}
	if expected.Revision < 1 || expected.TurnRevision < 1 {
		return Snapshot{}, ErrRevision
	}
	if expected.TurnID != "" && expected.TurnID != claim.TurnID {
		return Snapshot{}, ErrRevision
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("pii: begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockChat(ctx, tx, scope); err != nil {
		return Snapshot{}, err
	}
	if err = lockJournal(ctx, tx, scope, claim); err != nil {
		return Snapshot{}, err
	}
	current, err := s.loadScope(ctx, tx, scope, true)
	if err != nil {
		return Snapshot{}, err
	}
	if !current.exists {
		return Snapshot{}, ErrNotFound
	}
	if !current.live {
		return Snapshot{}, ErrExpired
	}
	if current.revision != expected.Revision || !maps.Equal(current.dictionary, expected.Dictionary) {
		return Snapshot{}, ErrRevision
	}
	existingTurn, err := s.loadTurn(ctx, tx, scope, claim.TurnID, true)
	if err != nil {
		return Snapshot{}, err
	}
	if !existingTurn.exists {
		return Snapshot{}, ErrNotFound
	}
	if !existingTurn.live {
		return Snapshot{}, ErrExpired
	}
	if existingTurn.apiKeyID != claim.APIKeyID || existingTurn.token != claim.Token || existingTurn.fence != claim.Fence {
		return Snapshot{}, ErrClaim
	}
	if existingTurn.revision != expected.TurnRevision || !maps.Equal(existingTurn.state.Seed, expected.Seed) || !maps.Equal(existingTurn.state.Delta, expected.Delta) {
		return Snapshot{}, ErrRevision
	}
	if err = validateDelta(current.dictionary, delta); err != nil {
		return Snapshot{}, err
	}
	if err = validateAdvancingDelta(current.dictionary, delta); err != nil {
		return Snapshot{}, err
	}
	nextDictionary, err := mergeMappings(current.dictionary, delta)
	if err != nil {
		return Snapshot{}, err
	}
	nextDelta, err := mergeMappings(existingTurn.state.Delta, delta)
	if err != nil {
		return Snapshot{}, err
	}
	if !maps.Equal(nextDictionary, dictionary) {
		return Snapshot{}, ErrDictionaryConflict
	}
	scopeRevision := current.revision + 1
	turnRevision := existingTurn.revision + 1
	sealedScope, err := s.keys.encrypt(recordScope, scope, "", scopeRevision, nextDictionary)
	if err != nil {
		return Snapshot{}, err
	}
	sealedTurn, err := s.keys.encrypt(recordTurn, scope, claim.TurnID, turnRevision, turnState{Seed: copyMapping(existingTurn.state.Seed), Delta: nextDelta})
	if err != nil {
		return Snapshot{}, err
	}
	expires := s.expiresAt()
	if err = updateScope(ctx, tx, scope, current.revision, scopeRevision, sealedScope, expires, current.pinRequired || setPinRequired); err != nil {
		return Snapshot{}, err
	}
	tag, err := tx.Exec(ctx, `UPDATE pii_dictionary_turns SET revision=$2,envelope=$3,expires_at=$4,updated_at=clock_timestamp() WHERE turn_id=$1 AND chat_id=$5 AND project_id=$6 AND workspace_id=$7 AND api_key_id=$8 AND claim_token=$9 AND claim_fence=$10 AND revision=$11`, claim.TurnID, turnRevision, sealedTurn, expires, scope.ChatID, scope.ProjectID, scope.WorkspaceID, claim.APIKeyID, claim.Token, claim.Fence, existingTurn.revision)
	if err != nil {
		return Snapshot{}, fmt.Errorf("pii: update turn: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return Snapshot{}, ErrRevision
	}
	if err = updateJournalPrivacyMetadata(ctx, tx, scope, claim, scopeRevision); err != nil {
		return Snapshot{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Snapshot{}, fmt.Errorf("pii: commit save: %w", err)
	}
	return Snapshot{
		TurnID:       claim.TurnID,
		Dictionary:   copyMapping(nextDictionary),
		Delta:        copyMapping(nextDelta),
		Seed:         copyMapping(existingTurn.state.Seed),
		Revision:     scopeRevision,
		TurnRevision: turnRevision,
		PinRequired:  current.pinRequired || setPinRequired,
	}, nil
}

func (s *PostgresStore) Recover(ctx context.Context, scope Scope, turnID string) (Snapshot, error) {
	if err := scope.validate(); err != nil {
		return Snapshot{}, err
	}
	if len(turnID) > 80 {
		return Snapshot{}, ErrInvalidClaim
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("pii: begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockChat(ctx, tx, scope); err != nil {
		return Snapshot{}, err
	}
	current, err := s.loadScope(ctx, tx, scope, true)
	if err != nil {
		return Snapshot{}, err
	}
	if !current.exists {
		return Snapshot{}, ErrNotFound
	}
	if !current.live {
		return Snapshot{}, ErrExpired
	}
	if turnID == "" {
		if err = tx.Commit(ctx); err != nil {
			return Snapshot{}, fmt.Errorf("pii: commit recover: %w", err)
		}
		return Snapshot{
			Dictionary:  copyMapping(current.dictionary),
			Delta:       map[string]string{},
			Seed:        map[string]string{},
			Revision:    current.revision,
			PinRequired: current.pinRequired,
		}, nil
	}
	existingTurn, err := s.loadTurn(ctx, tx, scope, turnID, true)
	if err != nil {
		return Snapshot{}, err
	}
	if !existingTurn.exists {
		return Snapshot{}, ErrNotFound
	}
	if !existingTurn.live {
		return Snapshot{}, ErrExpired
	}
	if existingTurn.state.Seed == nil || existingTurn.state.Delta == nil {
		return Snapshot{}, ErrCorrupt
	}
	if !mappingSubset(existingTurn.state.Seed, current.dictionary) || !mappingSubset(existingTurn.state.Delta, current.dictionary) {
		return Snapshot{}, ErrCorrupt
	}
	if err = tx.Commit(ctx); err != nil {
		return Snapshot{}, fmt.Errorf("pii: commit recover turn: %w", err)
	}
	return Snapshot{
		TurnID:       turnID,
		Dictionary:   copyMapping(current.dictionary),
		Delta:        copyMapping(existingTurn.state.Delta),
		Seed:         copyMapping(existingTurn.state.Seed),
		Revision:     current.revision,
		TurnRevision: existingTurn.revision,
		PinRequired:  current.pinRequired,
	}, nil
}

func (s *PostgresStore) Fork(ctx context.Context, source, destination Scope) (Snapshot, error) {
	if err := source.validate(); err != nil {
		return Snapshot{}, err
	}
	if err := destination.validate(); err != nil {
		return Snapshot{}, err
	}
	if source.ProjectID != destination.ProjectID || source.WorkspaceID != destination.WorkspaceID || source.ChatID == destination.ChatID {
		return Snapshot{}, ErrForkConflict
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("pii: begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = lockChatPair(ctx, tx, source, destination); err != nil {
		return Snapshot{}, err
	}
	sourceState, err := s.loadScope(ctx, tx, source, true)
	if err != nil {
		return Snapshot{}, err
	}
	if !sourceState.exists {
		history, historyErr := hasTurnHistory(ctx, tx, source)
		if historyErr != nil {
			return Snapshot{}, historyErr
		}
		if history {
			return Snapshot{}, ErrCorrupt
		}
		return Snapshot{}, ErrNotFound
	}
	if !sourceState.live {
		return Snapshot{}, ErrExpired
	}
	destinationState, err := s.loadScope(ctx, tx, destination, true)
	if err != nil {
		return Snapshot{}, err
	}
	if destinationState.exists {
		return Snapshot{}, ErrForkConflict
	}
	history, err := hasTurnHistory(ctx, tx, destination)
	if err != nil {
		return Snapshot{}, err
	}
	if history {
		return Snapshot{}, fmt.Errorf("%w: %w", ErrForkConflict, ErrCorrupt)
	}
	sealed, err := s.keys.encrypt(recordScope, destination, "", 1, sourceState.dictionary)
	if err != nil {
		return Snapshot{}, err
	}
	expires := s.expiresAt()
	if _, err = tx.Exec(ctx, `INSERT INTO pii_dictionary_scopes(chat_id,project_id,workspace_id,revision,pin_required,envelope,expires_at,created_at,updated_at) VALUES($1,$2,$3,1,$4,$5,$6,clock_timestamp(),clock_timestamp())`, destination.ChatID, destination.ProjectID, destination.WorkspaceID, sourceState.pinRequired, sealed, expires); err != nil {
		var postgresError *pgconn.PgError
		if errors.As(err, &postgresError) && postgresError.Code == "23505" {
			return Snapshot{}, ErrForkConflict
		}
		return Snapshot{}, fmt.Errorf("pii: insert fork scope: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return Snapshot{}, fmt.Errorf("pii: commit fork: %w", err)
	}
	return Snapshot{
		Dictionary:  copyMapping(sourceState.dictionary),
		Delta:       map[string]string{},
		Seed:        map[string]string{},
		Revision:    1,
		PinRequired: sourceState.pinRequired,
	}, nil
}

func (s *PostgresStore) expiresAt() time.Time {
	return s.now().UTC().Add(s.retention)
}

func (s *PostgresStore) loadScope(ctx context.Context, tx pgx.Tx, scope Scope, lock bool) (scopeState, error) {
	query := `SELECT revision,pin_required,envelope,expires_at>clock_timestamp() FROM pii_dictionary_scopes WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3`
	if lock {
		query += " FOR UPDATE"
	}
	var state scopeState
	var sealed string
	if err := tx.QueryRow(ctx, query, scope.ChatID, scope.ProjectID, scope.WorkspaceID).Scan(&state.revision, &state.pinRequired, &sealed, &state.live); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return scopeState{exists: false}, nil
		}
		return scopeState{}, fmt.Errorf("pii: load scope: %w", err)
	}
	state.exists = true
	var dictionary map[string]string
	if err := s.keys.decrypt(recordScope, scope, "", state.revision, sealed, &dictionary); err != nil {
		return scopeState{}, ErrCorrupt
	}
	if dictionary == nil {
		dictionary = map[string]string{}
	}
	if err := validateMapping(dictionary); err != nil {
		return scopeState{}, ErrCorrupt
	}
	state.dictionary = dictionary
	return state, nil
}

func (s *PostgresStore) loadTurn(ctx context.Context, tx pgx.Tx, scope Scope, turnID string, lock bool) (turnRow, error) {
	query := `SELECT api_key_id,claim_token,claim_fence,revision,envelope,expires_at>clock_timestamp() FROM pii_dictionary_turns WHERE turn_id=$1 AND chat_id=$2 AND project_id=$3 AND workspace_id=$4`
	if lock {
		query += " FOR UPDATE"
	}
	var row turnRow
	var sealed string
	if err := tx.QueryRow(ctx, query, turnID, scope.ChatID, scope.ProjectID, scope.WorkspaceID).Scan(&row.apiKeyID, &row.token, &row.fence, &row.revision, &sealed, &row.live); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return turnRow{exists: false}, nil
		}
		return turnRow{}, fmt.Errorf("pii: load turn: %w", err)
	}
	row.exists = true
	var state turnState
	if err := s.keys.decrypt(recordTurn, scope, turnID, row.revision, sealed, &state); err != nil {
		return turnRow{}, ErrCorrupt
	}
	if state.Seed == nil {
		state.Seed = map[string]string{}
	}
	if state.Delta == nil {
		state.Delta = map[string]string{}
	}
	if err := validateMapping(state.Seed); err != nil {
		return turnRow{}, ErrCorrupt
	}
	if err := validateMapping(state.Delta); err != nil {
		return turnRow{}, ErrCorrupt
	}
	if err := validateDelta(state.Seed, state.Delta); err != nil {
		return turnRow{}, ErrCorrupt
	}
	row.state = state
	return row, nil
}

func lockChat(ctx context.Context, tx pgx.Tx, scope Scope) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT c.id FROM chats c JOIN workspaces w ON w.id=c.workspace_id AND w.project_id=c.project_id JOIN projects p ON p.id=c.project_id JOIN companies co ON co.id=p.company_id WHERE c.id=$1 AND c.project_id=$2 AND c.workspace_id=$3 AND c.deleted_at IS NULL AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND co.deleted_at IS NULL FOR UPDATE OF c`, scope.ChatID, scope.ProjectID, scope.WorkspaceID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidScope
	}
	if err != nil {
		return fmt.Errorf("pii: lock chat: %w", err)
	}
	return nil
}

func lockChatPair(ctx context.Context, tx pgx.Tx, first, second Scope) error {
	scopes := []Scope{first, second}
	sort.Slice(scopes, func(i, j int) bool { return scopes[i].ChatID < scopes[j].ChatID })
	for _, scope := range scopes {
		if err := lockChat(ctx, tx, scope); err != nil {
			return err
		}
	}
	return nil
}

func lockJournal(ctx context.Context, tx pgx.Tx, scope Scope, claim Claim) error {
	var apiKeyID, token, status string
	var fence int64
	var live bool
	err := tx.QueryRow(ctx, `SELECT api_key_id,claim_token,fence,status,lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND workspace_id=$3 AND chat_id=$4 FOR UPDATE`, claim.TurnID, scope.ProjectID, scope.WorkspaceID, scope.ChatID).Scan(&apiKeyID, &token, &fence, &status, &live)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrClaim
	}
	if err != nil {
		return fmt.Errorf("pii: lock turn journal: %w", err)
	}
	if apiKeyID != claim.APIKeyID || token != claim.Token || fence != claim.Fence || status != "running" || !live {
		return ErrClaim
	}
	return nil
}

func updateJournalPrivacyMetadata(ctx context.Context, tx pgx.Tx, scope Scope, claim Claim, revision int64) error {
	tag, err := tx.Exec(ctx, `UPDATE execution_turn_journal SET completion_payload=jsonb_set(jsonb_set(COALESCE(completion_payload,'{}'::jsonb),'{anonymize}','true'::jsonb,true),'{dictionary_revision}',to_jsonb($5::bigint),true),updated_at=clock_timestamp() WHERE turn_id=$1 AND chat_id=$2 AND project_id=$3 AND workspace_id=$4 AND claim_token=$6 AND fence=$7 AND api_key_id=$8 AND status='running' AND lease_expires_at>clock_timestamp()`, claim.TurnID, scope.ChatID, scope.ProjectID, scope.WorkspaceID, revision, claim.Token, claim.Fence, claim.APIKeyID)
	if err != nil {
		return fmt.Errorf("pii: update turn privacy metadata: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrClaim
	}
	return nil
}

func updateScope(ctx context.Context, tx pgx.Tx, scope Scope, expectedRevision, nextRevision int64, sealed string, expires time.Time, pinRequired bool) error {
	tag, err := tx.Exec(ctx, `UPDATE pii_dictionary_scopes SET revision=$2,pin_required=$3,envelope=$4,expires_at=$5,updated_at=clock_timestamp() WHERE chat_id=$1 AND project_id=$6 AND workspace_id=$7 AND revision=$8`, scope.ChatID, nextRevision, pinRequired, sealed, expires, scope.ProjectID, scope.WorkspaceID, expectedRevision)
	if err != nil {
		return fmt.Errorf("pii: update scope: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrRevision
	}
	return nil
}

func hasTurnHistory(ctx context.Context, tx pgx.Tx, scope Scope) (bool, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pii_dictionary_turns WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3)`, scope.ChatID, scope.ProjectID, scope.WorkspaceID).Scan(&exists); err != nil {
		return false, fmt.Errorf("pii: check turn history: %w", err)
	}
	return exists, nil
}

func mappingSubset(subset, full map[string]string) bool {
	for key, value := range subset {
		existing, found := full[key]
		if !found || existing != value {
			return false
		}
	}
	return true
}

func checkContextFreshness(ctx context.Context, tx pgx.Tx, scope Scope, expectedTurn string) error {
	var stale bool
	err := tx.QueryRow(ctx, `WITH completed AS (
 SELECT turn_id, COALESCE((terminal_payload->>'occurred_at')::timestamptz, finished_at) AS finished
 FROM execution_turn_journal WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3 AND status='completed'
 ), expected AS (SELECT finished FROM completed WHERE turn_id=$4)
 SELECT EXISTS(SELECT 1 FROM completed WHERE turn_id<>$4 AND (NOT EXISTS(SELECT 1 FROM expected) OR finished>(SELECT finished FROM expected)))`, scope.ChatID, scope.ProjectID, scope.WorkspaceID, expectedTurn).Scan(&stale)
	if err != nil {
		return err
	}
	if stale {
		return ErrRevision
	}
	return nil
}

func (s *PostgresStore) CheckContextFreshness(ctx context.Context, scope Scope, expectedTurn string) error {
	if err := scope.validate(); err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return checkContextFreshness(ctx, tx, scope, expectedTurn)
}
