package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	if err := acceptTurn(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func acceptTurn() error {
	var input struct {
		ProjectID   string `json:"project_id"`
		APIKeyID    string `json:"api_key_id"`
		WorkspaceID string `json:"workspace_id"`
		ChatID      string `json:"chat_id"`
		TeamID      string `json:"team_id"`
		InputID     string `json:"input_id"`
		TurnID      string `json:"turn_id"`
		Anonymize   bool   `json:"anonymize"`
		Database    string `json:"database"`
	}
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		return fmt.Errorf("decode acceptance input: %w", err)
	}
	if input.Database != "ocr_conformance_pdf" && input.Database != "ocr_conformance_docx" && input.Database != "ocr_conformance_direct" && input.Database != "ocr_conformance_mixed" {
		return fmt.Errorf("unexpected conformance database")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, "host=pgsql port=5432 dbname="+input.Database+" user=ocr_fixture sslmode=disable")
	if err != nil {
		return fmt.Errorf("create fixture pool: %w", err)
	}
	defer pool.Close()
	spool, err := usage.NewSpool(&redis.Options{Addr: "redis:6379"}, "protected-ocr-conformance-"+input.Database)
	if err != nil {
		return fmt.Errorf("initialize fixture spool: %w", err)
	}
	defer spool.Close()

	runtime := orchestrator.NewRuntime(nil, nil, subagent.Config{})
	runtime.SetJournal(&completions.Journal{DB: pool, Spool: spool})
	claim, err := runtime.AcceptTurn(ctx, orchestrator.CompletionRequest{
		ProtocolVersion: protocol.Current,
		ProjectID:       input.ProjectID,
		APIKeyID:        input.APIKeyID,
		WorkspaceID:     input.WorkspaceID,
		ChatID:          input.ChatID,
		TeamID:          input.TeamID,
		InputID:         input.InputID,
		CompletionID:    input.TurnID,
		Anonymize:       input.Anonymize,
	})
	if err != nil {
		return fmt.Errorf("accept prepared turn: %w", err)
	}
	return json.NewEncoder(os.Stdout).Encode(claim)
}
