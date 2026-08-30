// Package fakesystem provides the workspace-scoped fake filesystem contract
// used by runtime agents to access workspace state. Wiki, skills, MEMORY.md,
// and /artifact files are exposed as plain file operations over a canonical
// layout (see WikiDir, SkillsDir, ArtifactDir, and MemoryPath). Binary writes
// store raw artifact bytes without applying a text/binary heuristic.
//
// The runtime agents never query the database directly: the Filesystem
// interface is the only contract between the execution plane and workspace
// content. The gateway creates one adapter per workspace stream
// initialization, so every Filesystem instance is bound to a single
// workspace.
//
// Milestone M5 provides the Filesystem interface plus an in-memory adapter
// (Memory). Milestone M7 adds the http api backing store (Remote), which
// speaks the fake-filesystem-for-agents command protocol and scopes every
// path under /workspaces/{workspaceID}; the M7 knowledge write policy
// (KnowledgePolicy, PolicyFS); and the MEMORY.md cap manager
// (MemoryManager).
//
// Monorepo: github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem
package fakesystem
