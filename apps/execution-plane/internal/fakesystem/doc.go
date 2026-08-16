// Package fakesystem provides the workspace-scoped fake filesystem contract
// used by runtime agents to access workspace state. Wiki, skills, and
// MEMORY.md are exposed as plain file operations over a canonical layout
// (see WikiDir, SkillsDir, and MemoryPath).
//
// The runtime agents never query the database directly: the Filesystem
// interface is the only contract between the execution plane and workspace
// content. The gateway creates one adapter per workspace stream
// initialization, so every Filesystem instance is bound to a single
// workspace.
//
// Milestone M5 provides the Filesystem interface plus an in-memory adapter
// (Memory), initially empty. The Postgres-backed http api backing store
// arrives with milestone M7; until then the in-memory adapter is the only
// backing store available to the gateway.
//
// Monorepo: github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem
package fakesystem
