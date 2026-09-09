// Package sprites implements the Fly.io Sprites client used for code
// execution within the execution plane.
//
// Client.Exec allocates one Sprite with a unique, random name,
// materializes the source file, runs the bound command, captures stdout and
// stderr plus the exit code, and destroys the Sprite before returning
// (best-effort, via defer, even on error). Sprite state therefore never
// persists between one-shot Exec calls: two consecutive Exec calls never
// share a Sprite. Sessions opened with StartSession instead keep one Sprite
// alive for the whole lifetime of a subagent session: files written in one
// Exec call are visible in the next, and Close destroys the sandbox when
// the session ends. Durable workspace state is owned by the fake filesystem
// api (docs/envai-aaas-infra.md §8, docs/envai-aaas-progetto.md §4.2).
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
// Monorepo: github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/sprites
package sprites
