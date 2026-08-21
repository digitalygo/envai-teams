---
status: completed
created_at: 2026-08-21
---

# OpenAPI consolidato — tutti gli endpoint (Go e PHP)

## Scope

Unificare `packages/contracts/openapi.yaml` perché documenti l'intera superficie
HTTP di entrambi i piani: prima conteneva solo il run surface dell'execution
plane (Go), mentre il control plane (PHP) viveva separato in
`docs/openapi.yaml`.

## Decisions

- Il file canonico resta `packages/contracts/openapi.yaml` (per
  `DRC-envai-aaas-control-execution-plane.md`, i contratti condivisi vivono in
  `packages/contracts/`).
- Merge testuale chirurgico, non round-trip YAML: la sezione Go originale è
  preservata byte-per-byte (diff minimo: solo title, description, servers,
  enum di `Error` e contenuti PHP aggiunti).
- `Error.type` esteso all'unione dei due enum:
  `unauthenticated, invalid_request, not_found, conflict, validation_error,
  access_denied, provider_error, server_error`.
- `securitySchemes` unificate: `bearerAuth` invariato + nuovo `session` (cookie).
- Sicurezza dichiarata per operation: `security: []` sugli endpoint PHP
  pubblici, `security: [{session: []}, {bearerAuth: []}]` su quelli protetti da
  `auth:web,api-key`; i run endpoint Go ereditano il `bearerAuth` top-level.

## Files changed

- `packages/contracts/openapi.yaml` — 34 path (12 Go + 22 PHP), 75 schema, 24
  parametri, 10 response, 2 securityScheme.
- `packages/contracts/README.md` — sezioni intro, openapi.yaml e relationship
  aggiornate per riflettere la copertura di entrambi i piani.

## Verification

- `python3 yaml.safe_load` → OK.
- Uguaglianza semantica della sezione Go rispetto a `HEAD` (path, schema non
  `Error`, parametri, response, `bearerAuth`) → nessuna differenza.
- 109 `$ref` interni tutti risolti; `$ref` esterno `./events.json#/$defs/Event`
  preservato.
- Endpoint PHP attesi tutti presenti; `security` per operation verificata.
- `git diff --diff-algorithm=patience` → 3277 insertions / 15 deletions su
  openapi.yaml (solo title + description).
- `packages/contracts/events.json` → JSON valido (non toccato in questa task).

## Known limitations

- `docs/openapi.yaml` resta sul repo come riferimento storico control-plane-only
  e non è stato rimosso; `packages/contracts/openapi.yaml` lo supersede.
- Nessuna modifica ai sorgenti Go/PHP: il merge rispecchia gli endpoint già
  implementati e documentati.
