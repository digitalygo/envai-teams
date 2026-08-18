# M7 fake filesystem api e Fly.io sprites

## Baseline

- Task ENVAS-10. Milestone M7 dell'execution plane Go.
- Pacchetti interessati: `apps/execution-plane/internal/fakesystem` (oggi solo interfaccia + adapter in-memory `Memory`) e `apps/execution-plane/internal/sprites` (stub).
- Il gateway non cabla ancora run/SSE: i trasporti sono un task separato. M7 costruisce i due client + policy + test, senza wiring delle route.
- Fake filesystem già in esecuzione (`vfs-api` su `127.0.0.1:8080`, nessuna auth, base path `/v1/filesystem/...`). Env `FAKESYSTEM_API_URL=http://host.docker.internal:8080` impostato.
- Fly.io Sprites: `SPRITES_TOKEN` impostato; `SPRITES_API_URL` non impostato (default `https://api.sprites.dev`).

## Decisioni

### Namespacing workspace (fakesystem)

Ogni path canonico viene mappato con prefisso `/workspaces/{workspace_id}` prima di chiamare il VFS. Esempio: `/wiki/x.md` -> `/workspaces/ws_123/wiki/x.md`, `/MEMORY.md` -> `/workspaces/ws_123/MEMORY.md`. Il VFS non ha auth, quindi il prefisso è il confine di isolamento applicato dal client Go: un workspace non può mai indirizzare i path di un altro.

### Mapping interfaccia Filesystem -> comandi VFS

- `Read` -> `POST /v1/filesystem/commands/read_file` con `{"path": mapped}`; contenuto da `response`.
- `Write` -> `POST /v1/filesystem/commands/mkdir` con `{"path": dir, "parents": true}` poi `write_file` con `{"path": mapped, "content_text": ..., "overwrite": true}` (il VFS non crea le directory padre).
- `List` -> `ls`; per ogni entry risolvere `IsDir`/`Size` via `get_file_metadata`.
- `Stat` -> `get_file_metadata` e parse di `Size:`/`Type:`/`Modified:`.
- Errori a livello comando: HTTP 200 con testo in `response`; mappare i pattern documentati (`No such file or directory` -> `ErrNotFound`, `Is a directory` -> `ErrNotADirectory`) ai sentinel esistenti.

### Policy conoscenza

Nuovi tipi nel package `fakesystem`:

- attore con capacità (`can_write_knowledge`, ruolo), e un wrapper policy che autorizza le scritture per categoria di path:
  - `/skills/**` scrivibile solo con `can_write_knowledge`;
  - `/wiki/**` scrivibile solo da wiki-updater (orchestratore solo riassunti, mai `index`/`log`);
  - `/MEMORY.md` scrivibile da tutti, soggetto a cap 12k + potatura.
- `MemoryManager`: impone il cap di 12000 caratteri, pota i fatti meno recenti/prioritari (euristica markdown), restituisce opzionalmente l'overflow per il riversamento in wiki.

L'interfaccia `Filesystem` resta invariata; il wrapper policy si applica quando gli strumenti runtime invocheranno le operazioni (task successivo).

### Client Sprites (effimero)

- `Client` con `baseURL` (`SPRITES_API_URL`, default `https://api.sprites.dev`), `token` (`SPRITES_TOKEN`), `org` (`SPRITE_ORG`, default `personal`).
- `Exec(ctx, ExecRequest{Code, Language, Timeout})`:
  1. crea Sprite con nome univoco (`PUT /v1/sprites/{name}`);
  2. materializza il codice via `PUT /v1/sprites/{name}/fs/write`;
  3. esegue via `POST /v1/sprites/{name}/exec` (risposta streaming NDJSON: eventi `stdout`, `stderr`, `exit` con `exit_code`, `error`);
  4. distrugge lo Sprite (`DELETE`) best-effort.
- Timeout via `context.WithTimeout`. Metrica: `Duration` misurata; `SpriteCPUMs`/`SpriteRAMGBMs` stimati con ipotesi documentate (1 vCPU, 0.5 GB) da esporre a M8 pricing.

## Env definitivi

| env | default | uso |
|---|---|---|
| `FAKESYSTEM_API_URL` | (vuoto) | client fakesystem |
| `SPRITES_TOKEN` | (vuoto) | auth Fly.io Sprites |
| `SPRITES_API_URL` | `https://api.sprites.dev` | client Sprites |
| `SPRITE_ORG` | `personal` | client Sprites |

## File

- `apps/execution-plane/internal/fakesystem/`: nuovo client http + config + policy + memory manager + test.
- `apps/execution-plane/internal/sprites/`: client http + config + exec + metriche + test.
- `compose.yaml`: servizio `gateway` con `extra_hosts` per `host.docker.internal`, env `FAKESYSTEM_API_URL`/`SPRITES_TOKEN`/`SPRITES_API_URL`/`SPRITE_ORG`.
- `.env.example` (root) e `apps/execution-plane/.env.example`: voci per i nuovi env.

## Sequenza

1. go-dev: `internal/fakesystem` (client http, config, policy, memory cap+pruning, test).
2. go-dev: `internal/sprites` (client http, config, exec NDJSON, metriche, test).
3. docker-specialist: compose + env example.
4. Verifica orchestratore, quality gate, security gate.

## Completamento

### File effettivi

- `apps/execution-plane/internal/fakesystem/`: `config.go`, `remote.go`, `policy.go`, `memory_manager.go` + test `_test.go`; `doc.go` aggiornato.
- `apps/execution-plane/internal/sprites/`: `config.go`, `client.go` + test; `doc.go` aggiornato.
- `compose.yaml` (servizio `gateway`: `extra_hosts`, env `FAKESYSTEM_API_URL`/`SPRITES_TOKEN`/`SPRITES_API_URL`/`SPRITE_ORG`), `.env.example` (root), `apps/execution-plane/.env.example` (nuovo).

### Verifica (eseguita dall'orchestratore)

- `go test ./... -count=1` verde (tutti i package, `internal/fakesystem` e `internal/sprites` inclusi).
- `go vet ./...` pulito; `gofmt -l .` pulito; `go build ./...` pulito.
- `docker compose config --quiet` exit 0.
- `git status`: solo i file attesi, nessun danno collaterale; nessun segreto nel diff (token vuoto negli example).

### Gate

- Quality gate: review diretta, PASS.
- Security gate: review diretta (security-review skill), PASS — nessun rilievo bloccante. Rilievi non bloccanti: `checkVFSResponse` tratta come successo una response non vuota non riconosciuta per comandi mutanti (robustezza, non sicurezza, il VFS è interno e trusted); `Read` via `read_file` è limitato alle prime 1000 righe del backend.
