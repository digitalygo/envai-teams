---
status: completed
created_at: 2026-08-25
updated_at: 2026-12-01
files_edited:
  - apps/control-plane/database/migrations/2026_08_25_000001_create_workspace_tools_table.php
  - apps/control-plane/database/migrations/2026_08_25_000002_add_execution_private_key_envelope_to_signing_keys_table.php
  - apps/control-plane/app/Models/WorkspaceTool.php
  - apps/control-plane/app/Policies/WorkspaceToolPolicy.php
  - apps/control-plane/app/Actions/v1/WorkspaceTool/
  - apps/control-plane/app/Http/Requests/v1/WorkspaceTool/
  - apps/control-plane/app/Http/Resources/v1/WorkspaceTool/
  - apps/control-plane/routes/api.php
  - apps/control-plane/app/Services/Auth/SigningKeyEnvelope.php
  - apps/control-plane/app/Console/Commands/RewrapSigningKeys.php
  - apps/control-plane/app/Services/Auth/SigningKeyService.php
  - apps/execution-plane/internal/clienttools/
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/gateway/handlers.go
  - apps/execution-plane/internal/orchestrator/
  - apps/execution-plane/internal/trace/writer.go
  - packages/contracts/openapi.yaml
  - packages/contracts/events.json
  - docs/agent-team-protocol.md
  - docs/envai-aaas-progetto.md
  - AGENTS.md
  - apps/control-plane/app/Models/UserTool.php
  - apps/control-plane/app/Policies/UserToolPolicy.php
  - apps/control-plane/app/Actions/v1/UserTool/
  - apps/control-plane/app/Http/Requests/v1/UserTool/
  - apps/control-plane/app/Http/Resources/v1/UserTool/
  - apps/control-plane/database/migrations/2026_08_27_000001_rescope_workspace_tools_to_user_tools.php
  - apps/control-plane/app/Models/User.php
  - apps/control-plane/app/Models/Workspace.php
  - apps/execution-plane/internal/clienttools/registry.go
  - apps/execution-plane/internal/clienttools/types.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/store.go
  - apps/execution-plane/internal/gateway/router.go
  - docs/envai-api-sdk-foundation.md
  - packages/contracts/README.md
  - packages/contracts/EXAMPLES.md
  - packages/contracts/openapi.yaml
  - debug-ui/index.html
  - infra/edge/Caddyfile
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-client-tools.md
  - apps/execution-plane/internal/atp/scoped_schema_test.go
  - apps/execution-plane/internal/chat/client_tool_scope_test.go
  - apps/execution-plane/internal/gateway/capabilities_scope_test.go
  - apps/execution-plane/internal/trace/writer_scoped_test.go
  - docs/guides/client-tools.md
rationale: chiudere il gap client_tools annunciato in capabilities ma stub (tool-output 409), implementando registrazione workspace-scoped, firma EdDSA, pausa/ripresa runtime e idempotenza come da direttiva DRC-envai-aaas-client-tools; revisione 2026-08-27: il registro passa da workspace-scoped a user-scoped (user_tools) su decisione del proprietario del prodotto; estensione 2026-12-01: autenticare chat e turno per i client tool ATP v3 mantenendo la firma storica
supporting_docs:
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-client-tools.md
  - docs/guides/client-tools.md
  - packages/contracts/events.json
  - https://github.com/digitalygo/envai-teams/pull/50
---

# Client tools end-to-end

## Summary of changes

Implementato il flusso completo dei client tools: CRUD `workspace_tools` sul control plane (`/api/v1/workspaces/{workspace}/tools`), firma Ed25519 delle `agent.tool.request` da parte del gateway Go con la stessa chiave dei JWT api-key (envelope AES-256-GCM su `signing_keys.execution_private_key_envelope`, KEK `EXECUTION_SIGNING_KEK`), broker per turno con timeout e idempotenza, endpoint `POST /api/v1/chats/{chat_id}/tool-output` reale (204/400/404/409/422), capability `client_tools` annunciata, contratti e documentazione allineati.

## Technical reasoning

La direttiva DRC-envai-aaas-client-tools.md descriveva il flusso ma era incompatibile con lo stato del repo su quattro punti, corretti nella direttiva stessa: path `/v1` invece di `/api/v1`; permission model su `agent_definition.tools` (campo inesistente, usato `external_tools_enabled[].name`); fetch HTTP del registro dal control plane (sostituito da lettura Postgres diretta di Go, coerente con le regole repo); risposta di successo fissata a 204.

Decisione architetturale principale: la chiave privata Ed25519 resta unica per JWT e client tools (vincolo della direttiva) ma Go non riceve `APP_KEY`: una colonna envelope dedicata contiene la stessa chiave cifrata con AES-256-GCM tramite KEK separata (`EXECUTION_SIGNING_KEK`, AAD = kid). Provisioning via `php artisan envai:rewrap-signing-keys`. Il security review ha accettato il rischio residuo (compromissione di Go + KEK espone la chiave JWT) esclusivamente sotto questo vincolo normativo; separare le chiavi richiede una modifica della direttiva approvata dall'utente.

Fix correlato obbligatorio: `wireChatMessage` nel provider OpenRouter production non serializzava `tool_calls` e `tool_call_id`, quindi qualsiasi loop tool-calling multi-turno contro il provider reale era rotto; la fedeltà del wire format è stata ripristinata.

## Validation

- `go test ./...` verde; `-race` verde su clienttools, chat, gateway.
- `make test-laravel`: 1737 passed (1 risky pre-esistente); Pint pulito.
- Quality gate diretto: PASS dopo correzione di un commento con path legacy `/v1`.
- Security gate dedicata: prima review BLOCKED (4 findings), tre findings risolti (limiti call_id/output, contesto end-to-end nella firma, LRU cap sulla registry), re-review finale PASS con finding 2 residual-accepted.

## Notes

- Prima dell'uso in dev/prod serve: `EXECUTION_SIGNING_KEK` configurato ed eseguito `envai:rewrap-signing-keys`; senza envelope il signer fail-closed e i client tools rispondono errore strutturato.
- La convenzione "1 action = 1 YouTrack issue" non è stata applicata: nessuna issue creata per le cinque Action WorkspaceTool.

## Update 2026-08-27: rescope da workspace a utente

### Summary of new work

La scelta workspace-scoped registrata sopra è stata revocata dal proprietario del prodotto: era un errore di considerazione iniziale. I client tool sono ora risorse **user-scoped**, condivise tra tutti i workspace dell'utente. Tabella `user_tools` (rename incrementale da `workspace_tools` con drop di `workspace_id`, unique `(user_id, name)`, dedupe deterministica vincitore = `updated_at` maggiore con tie-break `created_at` poi `id`, preflight fail-closed su owner mismatch), CRUD su `POST/GET /api/v1/tools` e `GET/PUT/DELETE /api/v1/tools/{name}` (binding per nome scoped all'utente autenticato, 404 senza leak), model/policy/factory/actions/requests/resources rinominati `UserTool` (prefix id `twl` invariato), Go: `clienttools.Registry.ForUser(ctx, userID)` con query `WHERE user_id=$1`, cache per utente (TTL 60s, LRU 1024, single-flight), `Store.ListWorkspaceTools` eliminato come duplicato test-only, `Invalidate` rimosso (nessun caller, invalidazione solo a TTL). Contratti OpenAPI rinominati e chiusi (`additionalProperties: false` su UserTool/CreateRequest/UpdateRequest, `parameters.type` const object), SDK docs `tools.*` / `UserToolsService`, direttiva DRC-envai-aaas-client-tools.md riscritta user-scoped, docs prodotto e AGENTS.md aggiornati, debug-ui disaccoppiata dal workspace, Caddyfile `@control_plane` con matcher esplicito `/api/v1/tools*`.

### Technical reasoning specific of the update

L'isolamento dei workspace resta intatto (chats, filesystem, completions): cambia solo dove vivono le definizioni dei client tool. La visibilità resta l'intersezione `agent_definitions.external_tools_enabled` × registro dell'utente, senza restrizioni derivate sui subagent. Il filtro `user_id` in lettura, già presente nel modello precedente, diventa l'unico criterio: coerente con l'ownership single-owner dei workspace della direttiva auth. Rimane un cambio contrattuale breaking per chi usava i path `/workspaces/{workspace_id}/tools` e i metodi SDK `workspace_tools.*`.

### Impact assessment

Deploy coordinato richiesto: un binario Go pre-migrazione interroga `workspace_tools` e la migration rinomina la tabella (maintenance window o restart Go dopo il migrate). Le DELETE/UPDATE dei tool si propagano ai turni entro il TTL di 60s (nessun segnale cross-plane). `down()` della migration è best-effort lossy. In nota resta che la convenzione "1 action = 1 YouTrack issue" non è stata applicata nemmeno per le cinque Action UserTool.

### Validation steps

- `make migrate` su dev DB (2 righe migrate intatte, schema `user_tools` verificato); suite Laravel completa 1968 passed / 6106 assertions (1 risky pre-esistente); test migration 12 passed con esecuzione reale via `Artisan migrate --path` (dedupe direzionale + preflight transazionale); Pint pulito; route:list 5 route top-level.
- Go: build/vet/gofmt puliti; `make test-go` tutto ok; `-race` ok su clienttools/orchestrator/gateway/chat; nuovi test `TestClientToolsSameUserAcrossWorkspaces` e `TestClientToolsDisjointPerUser`.
- OpenAPI: yaml parse, `/tools` + `/tools/{name}`, `$ref` tutti risolti, `additionalProperties: false` 4→7.
- Quality gate dedicata: round 1-3 FAIL (metadati package, commenti inline in migration, test migration che mirroravano invece di eseguire, schemi OpenAPI aperti, liste routing edge, commenti nei test Go), correzioni delegate e re-review; round 4 PASS (artifact `/tmp/quality-delta-v4.diff`, SHA-256 `e0c3468707c34da6db6620c6d3b572dff43447c598c0447e09acdc20862360b1`, 63 file, +1582/-1451).
- Security gate dedicata: PASS senza findings (binding user-scoped, policy, mass assignment, query parametrizzata, cache per utente, preflight migration, routing edge verificati).

## Aggiornamento 2026-12-01: firma vincolata a chat e turno

### Modifiche

Sulla branch `feature/pii-anonymization`, baseline `7a67d0a`, il gateway aggiunge `signature.scoped` v1 alle nuove richieste `agent.tool.request` dei turni foreground ATP v3. La capability `client_tool_scope_signature_v1` è annunciata solo in ATP v3 con signer configurato. La firma legacy resta disponibile per gli integratori compatibili con campi additivi. Le attività detached, prive di un `turn_id` foreground nell'envelope, non rientrano nella nuova garanzia. Questa modifica riguarda la firma, non la proprietà del registro: il registro attuale è per progetto, non per utente.

### Motivazione

Il broker usa gli ID effettivi della chat e del turno e deriva la firma e gli argomenti emessi da un solo oggetto JSON canonico. Argomenti non validi o errori di firma impediscono di emettere e registrare la chiamata; la firma legacy non sostituisce la prova richiesta. I due `kid` possono differire durante una rotazione. La protezione PII conserva gli argomenti già mascherati e le firme; il trace omette gli argomenti e i valori delle firme.

### Impatto

Nessuna migrazione, modifica ai permessi o agli endpoint. Nessuna modifica alle verifiche nel PHP SDK o in BudgetMind BE: per beneficiare della protezione, entrambi dovranno adottare la prova e rifiutare richieste senza una firma valida per chat e turno attesi. ATP v2 resta invariato. Nessun commit, push o deploy; il gateway condiviso non è stato riavviato mentre i consumer non applicano ancora la garanzia. Trivy non era disponibile: nessuna attestazione di scansione per il rilascio.

### Verifica

- Suite Go host: `go test -race -count=1 -covermode=atomic ./...` passata. Copertura delle funzioni modificate: `Request` 94,2%, `scopedCanonicalArgs` 81,8%, costruttore e validatori 100%, `capabilities` 100%.
- `make COMPOSE='docker compose' go ARGS='test -count=1 ./internal/clienttools ./internal/chat ./internal/gateway ./internal/trace'`: passata. La suite Go completa è stata verificata sull'host; il toolchain container non monta tutti i documenti dei test e ha differenze nella classificazione MIME. Non sono stati eseguiti test live con provider.
- `make test-debug-ui test-scenario-example`: 170 test debug UI e 23 test scenario passati. Markdown lint mirato e `git diff --check` passati. Gli OpenAPI coincidono; l'hash del contratto ATP v2 è invariato.
- Quality review e security review della modifica Teams: `PASS`. La verifica d'integrazione con i consumer e la preparazione al rilascio rimangono separate.
