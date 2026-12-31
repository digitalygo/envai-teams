package clienttools

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestPostgresRegistryCanonicalAndLegacyEmptyPII(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	// Scope entirely to this connection: no permanent table or data mutation.
	_, err = conn.Exec(ctx, `CREATE TEMP TABLE project_tools(project_id text, name text, description text, parameters jsonb, timeout_seconds integer, pii jsonb, deleted_at timestamptz)`)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(conn, WithCacheTTL(0))
	for _, tc := range []struct {
		name, raw     string
		valid         bool
		input, output int
	}{
		{"empty_policy", "[]", true, 0, 0},
		{"legacy_input", `{"input":[],"output":{"/name":"required"}}`, true, 0, 1},
		{"legacy_output", `{"input":{"/name":"required"},"output":[]}`, true, 1, 0},
		{"both_empty", `{"input":[],"output":[]}`, true, 0, 0},
		{"canonical", `{"input":{},"output":{"/name":"required"}}`, true, 0, 1},
		{"invalid_input_array", `{"input":["required"],"output":{"/name":"required"}}`, false, 0, 0},
		{"invalid_output_array", `{"output":[{}]}`, false, 0, 0},
		{"invalid_policy_array", `[{}]`, false, 0, 0},
		{"invalid_field_null", `{"output":null}`, false, 0, 0},
		{"invalid_mode", `{"output":{"/name":"bogus"}}`, false, 0, 0},
		{"invalid_side", `{"unknown":[]}`, false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := conn.Exec(ctx, `INSERT INTO project_tools VALUES ($1,$2,NULL,'{"type":"object"}'::jsonb,120,$3::jsonb,NULL)`, tc.name, "lookup", tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			defs, err := reg.ForProject(ctx, tc.name)
			if !tc.valid {
				if !errors.Is(err, ErrInvalidPIIPolicy) || defs != nil {
					t.Fatalf("invalid policy accepted: %v", err)
				}
				return
			}
			if err != nil || len(defs) != 1 {
				t.Fatalf("legacy/canonical registry failed: %v", err)
			}
			if len(defs[0].PII.Input) != tc.input || len(defs[0].PII.Output) != tc.output {
				t.Fatal("required policy lost")
			}
			if tc.input > 0 && defs[0].PII.Input["/name"] != PIIRequired {
				t.Fatal("required input lost")
			}
			if tc.output > 0 && defs[0].PII.Output["/name"] != PIIRequired {
				t.Fatal("required output lost")
			}
		})
	}
}
