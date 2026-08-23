// Package completions persists metadata-only completion records and prices
// runs for the execution plane.
//
// A Record mirrors one row of the completions table owned by the control
// plane (database/migrations/2026_08_19_000001_create_completions_table.php,
// docs/envai-aaas-infra.md §6): no messages, no content, no tool output, only
// the aggregated usage, cost and status of a run. The runtime writes exactly
// one record per completion (orchestrator + subagents) through the Writer
// interface; PGWriter is the pgx implementation backed by an idempotent
// INSERT ... ON CONFLICT (id) DO UPDATE, so the same record can be written
// again (e.g. a terminal update after a running insert) without duplication.
//
// Pricing is pure and deterministic, without network: the LLM cost is the
// provider-reported usage.cost from OpenRouter (USD), and the Sprite term is
// billed on the powered-on wall time of the session sandboxes (create ->
// Close), converted at the public Fly.io hourly rates
// (docs/envai-aaas-progetto.md §4.2). Cost is exposed in USD on the
// completion.done event and in the persisted record.
//
// The gateway does not cable the run/SSE routes yet (transport lands in a
// separate task), so the writer is installed on the Runtime by the embedding
// process when a run route exists; nothing here depends on HTTP.
//
// Monorepo: github.com/digitalygo/envai-api/apps/execution-plane/internal/completions
package completions
