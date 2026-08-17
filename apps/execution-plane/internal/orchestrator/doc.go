// Package orchestrator resolves the runtime team definition for the
// execution plane gateway.
//
// The Store reads chats, teams, team_agents, agent_definitions, models and
// models_defaults from the shared Postgres through pgbouncer with a limited
// role (see docs/envai-aaas-infra.md §6 and docs/envai-aaas-progetto.md
// §6.5). It never migrates: every query is scoped by user, workspace and
// chat, so no data of another workspace is ever loaded.
//
// Team resolution follows chat.team_id, which is required: a chat without an
// assigned team, or whose team cannot be loaded, is an error surfaced to the
// caller. The model resolution cascade is request > config > platform default
// per role with silent fallback for unavailable models
// (docs/envai-aaas-progetto.md §6.4).
package orchestrator
