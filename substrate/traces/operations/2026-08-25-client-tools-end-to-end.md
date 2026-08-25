---
status: completed
created_at: 2026-08-25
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
rationale: chiudere il gap client_tools annunciato in capabilities ma stub (tool-output 409), implementando registrazione workspace-scoped, firma EdDSA, pausa/ripresa runtime e idempotenza come da direttiva DRC-envai-aaas-client-tools
supporting_docs:
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-client-tools.md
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
