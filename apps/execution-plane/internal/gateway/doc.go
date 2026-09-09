// Package gateway — execution plane HTTP surface. It serves the Agent Team
// Protocol chat surface (/api/v1/chats/*, /api/v1/capabilities) over SSE plus
// control endpoints, protected by JWT auth; the stream never goes through
// PHP. The chat is the only execution entity: messages open turns, replay and
// steer apply per chat, and there is no run or session lifecycle. See
// docs/envai-aaas-orchestrazione.md for design.
// Monorepo: github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/gateway
package gateway
