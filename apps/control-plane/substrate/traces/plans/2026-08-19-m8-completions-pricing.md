# M8 completions metadata only e pricing per run

## Baseline

- Task ENVAS-11. Milestone M8, execution plane Go + control plane Laravel.
- Il gateway non cabla ancora le route run/SSE (trasporti in un task separato). M8 costruisce la persistenza `completions` (writer Go), il pricing e l'esposizione Laravel, senza wiring delle route run.
- Runtime Go esistente (M5): `internal/orchestrator` produce un `Completion` aggregato (orchestratore + subagent) con `Usage{PromptTokens,CompletionTokens,SpriteCPUMs,SpriteRAMGBMs}` e `CostCents` (oggi sempre 0). L'evento terminale nativo `completion.done` emette già `usage` + `cost_cents` via `donePayload`. La traduzione nativa→ATP (`run.*`) è fuori scope.

## Decisioni

### D1 — Sorgente pricing LLM

Pricing statico per-modello in Go (package `internal/completions`), espresso in USD per 1M token (convenzione OpenRouter). Il runtime production `orchestrator.OpenRouterClient` non cattura `usage.cost` né prezzi; risolvere prezzi live da OpenRouter `/models` (come lo spike `internal/lab`) è fuori scope per M8 e richiederebbe rete nel path caldo. Un fallback per modello ignoto vale 0 (nessun prezzo inventato): il costo LLM di un modello sconosciuto è 0 e non blocca la persistenza.

### D2 — Formula e fixed-point

Tariffe (docs/envai-aaas-progetto.md §4.2):

- Sprite CPU $0.07 / CPU-hour → per ms: `0.07 / 3_600_000`.
- Sprite RAM $0.04375 / GB-hour → per GB-ms: `0.04375 / 3_600_000`.
- Sprite storage: non tracciato dal client M7 (`ExecResult` ha solo CPUMs/RAMGBMs); storage = 0 in M8 (limite noto, termine presente nella formula per il futuro).
- Tool esterni: 0 (nessun tool esterno implementato).

```
llm_usd    = Σ_models( prompt_tokens/1e6 × prompt_rate + completion_tokens/1e6 × completion_rate )
sprite_usd = sprite_cpu_ms × (0.07/3_600_000) + sprite_ram_gb_ms × (0.04375/3_600_000)
tool_usd   = 0
cost_cents = round((llm_usd + sprite_usd + tool_usd) × 100)
```

`cost_cents` è `int64` centesimi; arrotondamento deterministico con `math.Round`, valori negativi/non-finiti forzati a 0. Il calcolo è puro e unit-testabile.

### D3 — Schema `completions`

Colonne solo metadata (nessuna `messages`/`content`/`delta`/`tool_output`):

| colonna | tipo | note |
|---|---|---|
| id | string(31) pk | `cmpl_<ulid>` |
| workspace_id | string(30) | |
| chat_id | string(30) | |
| team_id | string(31) | |
| user_id | string(30) | |
| model_orchestrator | string nullable | |
| models_subagents | jsonb default `[]` | array di stringhe (model id subagent) |
| started_at | timestamp | UTC |
| finished_at | timestamp nullable | |
| duration_ms | integer nullable | |
| usage | jsonb default `{}` | `{prompt_tokens, completion_tokens, sprite_cpu_ms, sprite_ram_gb_ms}` |
| cost_cents | integer default 0 | |
| status | string | running/succeeded/failed/canceled |
| finish_reason | string nullable | stop/error/canceled |
| content_hash | string nullable | |
| created_at / updated_at | timestamps | |

FK coerenti con le migration esistenti (composite `[x_id, user_id]`): workspace `cascadeOnDelete`, chat `cascadeOnDelete`, team `restrictOnDelete`, user `cascadeOnDelete`. Index: `user_id`, `team_id`, `status`, e composite `[workspace_id, chat_id, started_at, id]`.

### D4 — Integrazione writer Go

Package `internal/completions`:

- `Record` (campi = colonne sopra), `Usage` (prompt/completion/sprite).
- `Writer` interface con `Write(ctx, Record) error` = `INSERT ... ON CONFLICT (id) DO UPDATE` (idempotente: copre sia INSERT sia update terminale).
- `PGWriter` (pgx, `DBTX` con Exec) con query scoped.
- `Pricing` (rate + `Cost(usage, orchestratorModel, subagentModels) int64`).

Integrazione runtime minima e nil-safe: estendere `Completion` con `SubagentModels []string` (popolato in `aggregateChild`), calcolare `CostCents` in `finish()` via `completions.Pricing`, e aggiungere campo opzionale `Writer completions.Writer` su `Runtime` invocato in `finish()` (nessuna route run/SSE nuova).

### D5 — Endpoint Laravel

- `GET /api/v1/workspaces/{workspace}/chats/{chat}/completions` (index, paginato + filtri `status`, `model_orchestrator`, range `started_at`).
- `GET /api/v1/workspaces/{workspace}/chats/{chat}/completions/{completion}` (show).
- File: `App\Models\Completion` (`cmpl`), `App\Policies\CompletionPolicy`, `App\Http\Resources\v1\Completion\CompletionResource` + `CompletionCollection`, `App\Actions\v1\Completion\IndexCompletionAction` + `GetCompletionAction`, `App\Http\Requests\v1\Completion\IndexCompletionRequest` + `GetCompletionRequest`. Route con `->scopeBindings()`, scoping per `workspace_id` + `chat_id` + `user_id`.

### D6 — Contratti e config

- `packages/contracts/openapi.yaml` (execution plane/ATP): nessuna modifica (completions è control plane; usage/cost già in `events.json`).
- `docs/openapi.yaml` (control plane): aggiungere i due path GET `completions` + schema metadata-only.
- Config Go: rate in costanti con override env (`SPRITE_CPU_USD_PER_HOUR`, `SPRITE_RAM_USD_PER_GB_HOUR`, eventuali rate LLM). Nessuna nuova config Laravel.

## File

- `apps/control-plane/database/migrations/2026_08_19_000001_create_completions_table.php`.
- `apps/control-plane/app/Models/Completion.php`, `app/Policies/CompletionPolicy.php`, `app/Http/Resources/v1/Completion/*`, `app/Actions/v1/Completion/*`, `app/Http/Requests/v1/Completion/*`, `routes/api.php` (due route), `tests/Feature/Http/Actions/v1/Completion/*`.
- `docs/openapi.yaml` (due path + schema).
- `apps/execution-plane/internal/completions/`: `doc.go`, `record.go`, `pricing.go`, `writer.go` + `_test.go`; aggiornamenti minimi a `internal/orchestrator` (`runtime.go`, `child.go`/`loop.go`).

## Sequenza

1. php-laravel-dev: migration + model + policy + resource + actions + requests + routes + test.
2. go-dev: package `completions` (record, pricing, writer) + test + integrazione runtime minima.
3. php-laravel-dev (o documentation): `docs/openapi.yaml`.
4. Verifica orchestratore, quality gate, security gate.
