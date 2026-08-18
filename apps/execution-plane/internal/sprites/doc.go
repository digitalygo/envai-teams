// Package sprites implements the Fly.io Sprites client used for ephemeral
// code execution within the execution plane.
//
// Each Exec call allocates one Sprite with a unique, random name,
// materializes the source file, runs the bound command, captures stdout and
// stderr plus the exit code, and destroys the Sprite before returning
// (best-effort, via defer, even on error). Sprite state therefore never
// persists between executions: two consecutive Exec calls never share a
// Sprite, and nothing the agent writes into a Sprite survives to the next
// call. Durable workspace state is owned by the fake filesystem api
// (docs/envai-aaas-infra.md §8, docs/envai-aaas-progetto.md §4.2).
//
// The client delegates the Sprite lifecycle (create, fs/write, the
// WebSocket exec stream, destroy) to the official sprites-go SDK
// (github.com/superfly/sprites-go): create is POST /v1/sprites, fs/write is
// PUT /v1/sprites/{name}/fs/write, exec is the multiplexed WebSocket on
// /v1/sprites/{name}/exec, and destroy is DELETE /v1/sprites/{name}. The
// WebSocket binary protocol is implemented upstream and is not reimplemented
// here.
//
// All runtime settings come from the environment via ConfigFromEnv: the API
// base URL, the bearer token, the organization, and the HTTP timeout.
//
// Monorepo: github.com/digitalygo/envai-api/apps/execution-plane/internal/sprites
package sprites
