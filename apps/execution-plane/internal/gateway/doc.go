// Package gateway — execution plane HTTP surface. It serves the Agent Team
// Protocol run surface (/api/v1/runs*, /api/v1/capabilities) over SSE plus
// control endpoints, protected by JWT auth; the stream never goes through
// PHP. See docs/envai-aaas-orchestrazione.md for design.
// Monorepo: github.com/digitalygo/envai-api/apps/execution-plane/internal/gateway
package gateway
