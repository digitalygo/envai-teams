package orchestrator

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

// availability registers one ModelAvailable expectation in cascade order.
type availability struct {
	model string
	ok    bool // row present (true) or ErrNoRows (false)
}

// expectAvailability sets up mock expectations for the candidates and the
// platform defaults, if consulted.
func expectAvailability(mock pgxmock.PgxPoolIface, avail []availability, defaults map[string]string, afterDefaults ...availability) {
	for _, a := range avail {
		exp := expectQuery(mock, availableQuery).WithArgs(a.model)
		if a.ok {
			exp.WillReturnRows(pgxmock.NewRows(availCols).AddRow(1))
		} else {
			exp.WillReturnError(pgx.ErrNoRows)
		}
	}
	if defaults != nil {
		rows := pgxmock.NewRows(defaultsCols)
		for role, model := range defaults {
			rows = rows.AddRow(role, model)
		}
		expectQuery(mock, defaultsQuery).WillReturnRows(rows)
	}
	for _, a := range afterDefaults {
		exp := expectQuery(mock, chatCapabilityQuery).WithArgs(a.model)
		if a.ok {
			exp.WillReturnRows(pgxmock.NewRows(availCols).AddRow(1))
		} else {
			exp.WillReturnError(pgx.ErrNoRows)
		}
	}
}

func TestResolveOrchestratorModel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		requested string
		defModel  string
		avail     []availability
		defaults  map[string]string
		want      string
	}{
		{"request override", "req-model", "cfg-model", []availability{{"req-model", true}}, nil, "req-model"},
		{"config override", "", "cfg-model", []availability{{"cfg-model", true}}, nil, "cfg-model"},
		{"platform default", "", "", nil, map[string]string{RoleOrchestrator: "def-model"}, "def-model"},
		{"unavailable request falls back to config", "req-model", "cfg-model",
			[]availability{{"req-model", false}, {"cfg-model", true}}, nil, "cfg-model"},
		{"unavailable request and config fall back to default", "req-model", "cfg-model",
			[]availability{{"req-model", false}, {"cfg-model", false}},
			map[string]string{RoleOrchestrator: "def-model"}, "def-model"},
		{"decisions-only request falls back to config", "openai/gpt-6-luna-decisions", "cfg-model",
			[]availability{{"openai/gpt-6-luna-decisions", false}, {"cfg-model", true}}, nil, "cfg-model"},
		{"decisions-only request and unavailable config fall back to default", "openai/gpt-6-luna-decisions", "cfg-model",
			[]availability{{"openai/gpt-6-luna-decisions", false}, {"cfg-model", false}},
			map[string]string{RoleOrchestrator: "def-model"}, "def-model"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newStoreMock(t)
			store := NewStore(mock)
			var afterDefaults []availability
			if tt.defaults != nil {
				afterDefaults = []availability{{tt.defaults[RoleOrchestrator], true}}
			}
			expectAvailability(mock, tt.avail, tt.defaults, afterDefaults...)

			got, err := store.ResolveOrchestratorModel(context.Background(), tt.requested, AgentDefinition{Model: tt.defModel})
			if err != nil {
				t.Fatalf("ResolveOrchestratorModel() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("ResolveOrchestratorModel() = %q, want %q", got, tt.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestResolveOrchestratorModelMissingDefaults(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)
	expectQuery(mock, defaultsQuery).WillReturnRows(pgxmock.NewRows(defaultsCols))

	_, err := store.ResolveOrchestratorModel(context.Background(), "", AgentDefinition{})
	if !errors.Is(err, ErrModelDefaultsMissing) {
		t.Errorf("ResolveOrchestratorModel() error = %v, want ErrModelDefaultsMissing", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestResolveModelRejectsDecisionsOnlyPlatformDefaults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		role    string
		resolve func(*Store) error
	}{
		{"decisions-only orchestrator default", RoleOrchestrator, func(store *Store) error {
			_, err := store.ResolveOrchestratorModel(context.Background(), "", AgentDefinition{})
			return err
		}},
		{"decisions-only subagent default", RoleSubagent, func(store *Store) error {
			_, err := store.ResolveMemberModel(context.Background(), AgentDefinition{}, "")
			return err
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newStoreMock(t)
			store := NewStore(mock)
			expectQuery(mock, defaultsQuery).WillReturnRows(
				pgxmock.NewRows(defaultsCols).AddRow(tt.role, "openai/gpt-6-luna-decisions"),
			)
			expectQuery(mock, chatCapabilityQuery).WithArgs("openai/gpt-6-luna-decisions").WillReturnError(pgx.ErrNoRows)

			if err := tt.resolve(store); !errors.Is(err, ErrModelDefaultsMissing) {
				t.Errorf("resolve error = %v, want ErrModelDefaultsMissing", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestResolveMemberModel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		memberModel     string
		parentEffective string
		avail           []availability
		defaults        map[string]string
		want            string
	}{
		{"member config override", "member-model", "parent-model",
			[]availability{{"member-model", true}}, nil, "member-model"},
		{"inherits parent effective", "", "parent-model",
			[]availability{{"parent-model", true}}, nil, "parent-model"},
		{"platform default", "", "", nil,
			map[string]string{RoleSubagent: "def-sub"}, "def-sub"},
		{"unavailable member falls back to parent", "member-model", "parent-model",
			[]availability{{"member-model", false}, {"parent-model", true}}, nil, "parent-model"},
		{"decisions-only member falls back to parent", "openai/gpt-6-luna-decisions", "parent-model",
			[]availability{{"openai/gpt-6-luna-decisions", false}, {"parent-model", true}}, nil, "parent-model"},
		{"unavailable member and parent fall back to default", "member-model", "parent-model",
			[]availability{{"member-model", false}, {"parent-model", false}},
			map[string]string{RoleSubagent: "def-sub"}, "def-sub"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newStoreMock(t)
			store := NewStore(mock)
			var afterDefaults []availability
			if tt.defaults != nil {
				afterDefaults = []availability{{tt.defaults[RoleSubagent], true}}
			}
			expectAvailability(mock, tt.avail, tt.defaults, afterDefaults...)

			got, err := store.ResolveMemberModel(context.Background(),
				AgentDefinition{Model: tt.memberModel}, tt.parentEffective)
			if err != nil {
				t.Fatalf("ResolveMemberModel() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("ResolveMemberModel() = %q, want %q", got, tt.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestModelAvailable(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")

	tests := []struct {
		name    string
		rowErr  error
		want    bool
		wantErr error
	}{
		{"available", nil, true, nil},
		{"missing row not available", pgx.ErrNoRows, false, nil},
		{"db error propagates", boom, false, boom},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mock := newStoreMock(t)
			store := NewStore(mock)
			exp := expectQuery(mock, availableQuery).WithArgs("model-x")
			if tt.rowErr != nil {
				exp.WillReturnError(tt.rowErr)
			} else {
				exp.WillReturnRows(pgxmock.NewRows(availCols).AddRow(1))
			}

			got, err := store.ModelAvailable(context.Background(), "model-x")
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("ModelAvailable() error = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ModelAvailable() = %v, want %v", got, tt.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unexpected db queries: %v", err)
			}
		})
	}
}

func TestModelChatCapable(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(chatCapabilityQuery)).WithArgs("legacy/model").WillReturnRows(pgxmock.NewRows(availCols).AddRow(1))
	capable, err := NewStore(mock).ModelChatCapable(context.Background(), "legacy/model")
	if err != nil || !capable {
		t.Fatalf("legacy chat capability = %v, %v", capable, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}

	mock = newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(chatCapabilityQuery)).WithArgs("openai/gpt-6-luna-decisions").WillReturnError(pgx.ErrNoRows)
	capable, err = NewStore(mock).ModelChatCapable(context.Background(), "openai/gpt-6-luna-decisions")
	if err != nil || capable {
		t.Fatalf("decisions-only chat capability = %v, %v", capable, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}

	mock = newStoreMock(t)
	boom := errors.New("catalog unavailable")
	mock.ExpectQuery(regexp.QuoteMeta(chatCapabilityQuery)).WithArgs("model-x").WillReturnError(boom)
	capable, err = NewStore(mock).ModelChatCapable(context.Background(), "model-x")
	if capable || !errors.Is(err, boom) {
		t.Fatalf("catalog failure capability = %v, %v", capable, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestModelAvailableQueryPredicate(t *testing.T) {
	t.Parallel()

	mock := newStoreMock(t)
	store := NewStore(mock)
	mock.ExpectQuery(regexp.QuoteMeta("SELECT 1 FROM models WHERE id=$1 AND upstream_available = true AND (sunset_at IS NULL OR sunset_at > now()) AND (architecture IS NULL OR NOT jsonb_exists(architecture, 'output_modalities') OR jsonb_exists(architecture->'output_modalities', 'text'))")).
		WithArgs("model-x").
		WillReturnRows(pgxmock.NewRows(availCols).AddRow(1))

	got, err := store.ModelAvailable(context.Background(), "model-x")
	if err != nil {
		t.Fatalf("ModelAvailable() error = %v", err)
	}
	if !got {
		t.Error("ModelAvailable() = false, want true for a chat-capable upstream model")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db queries: %v", err)
	}
}

func TestChatModelQueriesRequireCurrentTextOutput(t *testing.T) {
	t.Parallel()

	if !strings.Contains(chatModelAvailability, "sunset_at IS NULL OR sunset_at > now()") {
		t.Fatal("chat model availability must retain the sunset guard")
	}
	if !strings.Contains(chatModelAvailability, "jsonb_exists(architecture->'output_modalities', 'text')") {
		t.Fatal("chat model availability must require the text output modality")
	}
	if !strings.Contains(chatModelAvailability, "architecture IS NULL") {
		t.Fatal("chat model availability must retain legacy rows without architecture")
	}
	if strings.Contains(chatMetadataAvailability, "sunset_at") || !strings.Contains(chatMetadataAvailability, "upstream_available = true") {
		t.Fatal("chat metadata lookup changed its pre-existing availability policy")
	}
	if !strings.Contains(chatMetadataAvailability, "jsonb_exists(architecture->'output_modalities', 'text')") {
		t.Fatal("chat metadata lookup must require the text output modality")
	}
}
