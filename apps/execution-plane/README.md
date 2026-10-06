# execution-plane (Envai AaaS)

Piano di esecuzione Go del monorepo Envai AaaS: gateway `chi`/`pgx`/`nhooyr/websocket` +
spike **live subagent lab**. Per visione d'insieme del monorepo vedi il
[README di root](../../README.md) e `AGENTS.md`.

## Contenuto

```
cmd/gateway/             # http entrypoint production :8081 (scheletro: /health ok, completion 501)
cmd/subagent-lab/        # server HTTP live del lab (spike locale, /lab/v1, OpenRouter reale)
cmd/subagent-lab-load/   # driver di carico reale con report JSON (git-ignored)
internal/gateway/        # router production, sse/ws, jwks validation
internal/lab/            # runtime del lab: actor, foreground/background, task runtime, store SQLite, metriche
internal/orchestrator/   # stub production
internal/subagent/       # stub production
internal/fakesystem/     # stub production
internal/sprites/        # stub production
internal/completions/    # stub production (writer Postgres metadata-only)
Dockerfile               # target builder+final (immagine minima, no toolchain Go) + target dev
```

## Quick start

Il toolchain Go non sta nell'immagine production minimale (`gateway`); tutti i comandi
Go girano nel container dev **`gateway-dev`** (bind-mount del working tree, uid/gid
host tramite `WWWUSER`/`WWWGROUP`) via Makefile, oppure direttamente con Go 1.26.6
(il modulo mantiene compatibilità linguistica
`go 1.26`). Non usare `vendor/bin/sail`.

```bash
# dalla root del monorepo
make test-go                # go test ./... nel toolchain dev
make test-go-live           # suite live di accettazione (richiede OPENROUTER_API_KEY)
make go ARGS="vet ./..."    # comando go generico nel toolchain dev
make subagent-lab           # server HTTP del lab (live OpenRouter, /lab/v1)
```

Comandi manuali (dalla directory corrente):

```bash
go build ./... && go test ./...    # offline
go run ./cmd/subagent-lab           # server lab: http://127.0.0.1:8090/health e /lab/v1
go run ./cmd/subagent-lab-load \
  -sessions=1,3,6 -background-ratio=0 -max-provider-concurrency=4 \
  -max-concurrent-sessions=4 -max-requests=40 -max-cost-usd=0.05 \
  -timeout=8m -report=tmp/lab-reports/final-load.json
```

## Lab subagent

Per architettura runtime (actor persistente, goroutine child, foreground/background,
scheduler FIFO, cancellation/state machine), configurazione e limiti, endpoint `/lab/v1`,
storage SQLite, tool file, budget/costi, metriche, comandi live, evidenza della run e
limiti noti, vedi:

**[`docs/envai-aaas-subagent-lab.md`](../../docs/envai-aaas-subagent-lab.md)**

Punti chiave:

- è uno **spike locale isolato**, **non** l'API di produzione: prefisso `/lab/v1`,
  storage **solo SQLite**, nessun cambio alla semantica del gateway production.
- parent e child sono **goroutine dello stesso processo**, mai `exec.Command`/fork.
- la chiave `OPENROUTER_API_KEY` è letta solo da env e passata solo per nome nei
  target Make; `.env`, DB SQLite locali e report di carico sono git-ignored.
- `make test-go-live` esegue la suite reale con `-timeout 20m` (il default 10m di
  `go test` è troppo corto per la suite completa).
- body di risposta **2xx** del provider capped a **4 MiB** per byte letto (chat e
  `/models`, anche chunked senza `Content-Length`; errore permanente non ritentato),
  body **non-2xx** bounded/redacted a **4 KiB**; chi è pinnato a **5.3.0** con
  `govulncheck` finale a 0 vulnerabilità affette.

## Allowlist provider OpenRouter

Ogni richiesta di inferenza OpenRouter porta sempre il campo `provider.only` con la
policy condivisa definita in
[`internal/openrouter/policy.go`](internal/openrouter/policy.go) (36 provider
fidati). La lista non ha override da env: si modifica solo con una modifica al
codice passata da review. La policy vale per Chat e ChatStream, per i turni di
orchestratore e subagent, per la compaction del contesto e per il lab
(`make subagent-lab` e `make subagent-lab-load`).

- produzione e default del lab inviano `allow_fallbacks: true` in modo esplicito;
- il lab rispetta la configurazione locale esistente (`LAB_PROVIDER_ORDER` più
  stretto e `LAB_PROVIDER_ALLOW_FALLBACKS=false`) senza allargare la allowlist
  globale;
- se nessun provider ammesso può servire la richiesta, l'errore HTTP del provider
  viene propagato: nessuna sostituzione silenziosa di host o modello.

Le GET di metadata e catalogo (`/models`) restano invariate e il catalogo non viene
nascosto: un modello listato può comunque fallire sotto la policy. Gli slug base
coprono varianti regionali e ordinarie dei provider, non i service tier premium o
flex opt-in; questa modifica non aggiunge `service_tier`, `quantization` o altre
opzioni di routing. La policy è un confine di fiducia, non una garanzia di qualità,
cache hit o precisione dell'inferenza.

Criteri e contesto della lista nel
[trace operativo](../../substrate/traces/operations/2026-10-06-openrouter-trusted-provider-policy.md);
semantica dei campi nella
[documentazione ufficiale OpenRouter sul provider routing](https://openrouter.ai/docs/features/provider-routing).
