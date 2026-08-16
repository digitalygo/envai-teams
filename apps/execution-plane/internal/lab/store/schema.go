package store

const schema = `
CREATE TABLE IF NOT EXISTS sessions (
  id           TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL DEFAULT '',
  chat_id      TEXT NOT NULL DEFAULT '',
  status       TEXT NOT NULL DEFAULT 'active',
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER,
  deleted_at   INTEGER
);
CREATE TABLE IF NOT EXISTS tasks (
  id              TEXT PRIMARY KEY,
  session_id      TEXT NOT NULL,
  parent_task_id  TEXT,
  subagent_type   TEXT NOT NULL DEFAULT '',
  state           TEXT NOT NULL,
  background      INTEGER NOT NULL DEFAULT 0,
  description     TEXT,
  requested_model TEXT,
  model           TEXT,
  pid             INTEGER NOT NULL DEFAULT 0,
  created_at      INTEGER NOT NULL,
  started_at      INTEGER,
  finished_at     INTEGER,
  result          TEXT,
  error           TEXT
);
CREATE TABLE IF NOT EXISTS task_context_updates (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  update_id  TEXT NOT NULL,
  task_id    TEXT NOT NULL,
  content    TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS virtual_files (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id   TEXT NOT NULL,
  path         TEXT NOT NULL,
  content      BLOB NOT NULL,
  content_hash TEXT NOT NULL DEFAULT '',
  size         INTEGER NOT NULL DEFAULT 0,
  version      INTEGER NOT NULL DEFAULT 1,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL,
  UNIQUE(session_id, path)
);
CREATE TABLE IF NOT EXISTS events (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL,
  type       TEXT NOT NULL,
  task_id    TEXT,
  payload    TEXT,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS messages (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL,
  role       TEXT NOT NULL,
  content    TEXT NOT NULL,
  synthetic  INTEGER NOT NULL DEFAULT 0,
  call_index INTEGER,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS provider_calls (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id       TEXT NOT NULL,
  task_id          TEXT,
  requested_model  TEXT,
  model            TEXT,
  prompt_tokens    INTEGER NOT NULL DEFAULT 0,
  completion_tokens INTEGER NOT NULL DEFAULT 0,
  total_tokens     INTEGER NOT NULL DEFAULT 0,
  reasoning_tokens INTEGER NOT NULL DEFAULT 0,
  cost_usd         REAL NOT NULL DEFAULT 0,
  cost_source      TEXT,
  note             TEXT,
  started_at       INTEGER NOT NULL,
  finished_at      INTEGER NOT NULL,
  created_at       INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS resource_samples (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL,
  task_id    TEXT,
  at         INTEGER NOT NULL,
  goroutines INTEGER NOT NULL DEFAULT 0,
  heap_alloc INTEGER NOT NULL DEFAULT 0,
  total_alloc INTEGER NOT NULL DEFAULT 0,
  rss        INTEGER NOT NULL DEFAULT 0,
  rss_hwm    INTEGER NOT NULL DEFAULT 0,
  cpu_user   REAL NOT NULL DEFAULT 0,
  cpu_system REAL NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_events_session ON events(session_id, id);
CREATE INDEX IF NOT EXISTS idx_messages_session ON messages(session_id, id);
CREATE INDEX IF NOT EXISTS idx_tasks_session ON tasks(session_id);
CREATE INDEX IF NOT EXISTS idx_cu_task ON task_context_updates(task_id);
CREATE INDEX IF NOT EXISTS idx_pc_session ON provider_calls(session_id);
CREATE INDEX IF NOT EXISTS idx_pc_task ON provider_calls(task_id);
CREATE INDEX IF NOT EXISTS idx_rs_session ON resource_samples(session_id);
`
