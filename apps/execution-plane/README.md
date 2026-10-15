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
host tramite `WWWUSER`/`WWWGROUP`) via Makefile, oppure direttamente con Go 1.26.9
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

## Wiki gestita

La wiki usa il catalogo relazionale del control plane e il Markdown del fake
filesystem tramite API managed. Nessun file `index.md`, log o YAML viene creato
per il catalogo. Il worker Go prende operazioni FIFO con claim, lease e fencing
PostgreSQL; una sola operazione può essere attiva per workspace. Una `sync`
esegue inbox e poi acquisisce lo snapshot outbox anche se la fase inbox fallisce.
I batch persistiti hanno default inbox 25 e outbox 10. Le chiamate paid con esito
ambiguo non vengono ripetute automaticamente durante il recupero.

I team inbox/outbox sono definiti dal runtime, non configurabili dal cliente.
Ogni delega è foreground e attesa prima della successiva. Il dispatcher applica
l'allowlist effettiva dei tool, oltre allo schema inviato al modello. Inbox può
solo indicizzare RAW e creare categorie; outbox può pulire o eliminare artifact
ma non crearli. I team ordinari conservano foreground/background; i tool wiki
sono soggetti anche ai loro permessi di lettura/scrittura.

`wiki_get_category_index` è deterministico: `all:true`, filtro `type`, oppure
intervallo inclusivo `from`/`to` a base 1. Le continuazioni portano la revisione
del catalogo e ripartono in caso di conflitto. `wiki_query_category_index` usa
il client separato su `/api/alpha/decisions` con il modello configurato da
`WIKI_DECISIONS_MODEL` (default `openai/gpt-6-luna-decisions` se assente o
vuoto dopo il trim degli spazi), impiegato anche per classificazione e
riclassificazione delle sorgenti. Il routing del classificatore
riusa l'allowlist condivisa dei provider (`provider.only`, 36 provider incluso
`openai`), senza fallback (`allow_fallbacks=false`); la composizione
dell'allowlist non cambia e limita i modelli effettivamente utilizzabili. I
gruppi hanno un limite applicativo di 200 domande.
Non esiste fallback automatico verso Chat o verso un modello alternativo. I
risultati dichiarano
completezza, candidati valutati, probabilità e soglia; GET rimane disponibile
per controllare anche le voci escluse. La soglia predefinita 0.5 è una policy
configurabile non calibrata: non garantisce recall. La calibrazione sul corpus
primario e uno smoke autorizzato sull'account OpenRouter sono gate di rilascio.
Lo smoke deve anche verificare distribuzioni complete per ogni `choice`:
lo schema upstream le rende opzionali, mentre la wiki rifiuta risposte mancanti
o parziali. Prezzi, limiti e verifica del contratto sono documentati in
[`docs/scaledown-classifier-validation.md`](docs/scaledown-classifier-validation.md).

RAW è immutabile; ogni lettura controlla ownership e lifecycle correnti anche
attraverso i tool legacy. Le namespace riservate restano bloccate con
`WIKI_ENABLED=false`: disabilitare la feature non riapre l'accesso. I contenuti
già letti possono restare nel contesto di una chat durante una rimozione; non
esiste una barriera semantica sui contesti o un validatore dei riferimenti nel
Markdown. Gli artifact usano identità, revisioni CAS, lease con fencing e
ricevute idempotenti. Un conflitto richiede rilettura e rivalutazione; le
associazioni retrieval alle categorie sono asincrone e ritornano `queued`.

Configurazione del worker: `WIKI_ENABLED`, `WIKI_CONTROL_PLANE_URL`,
`WIKI_SERVICE_TOKEN`, `FAKESYSTEM_API_URL`, `FAKESYSTEM_MANAGED_TOKEN`,
`FAKESYSTEM_OUTBOX_TOKEN`, `WIKI_SUPERVISOR_MODEL`, `WIKI_SUBAGENT_MODEL`,
`WIKI_MAINTENANCE_MODEL` (fallback legacy), `WIKI_DECISIONS_MODEL`
(`openai/gpt-6-luna-decisions`), `OPENROUTER_API_KEY`,
`OPENROUTER_ACCOUNT_ID`, `OPENROUTER_DECISIONS_URL`,
`WIKI_OPERATION_LEASE` (90s, minimo 6s), `WIKI_POLL_INTERVAL` (1s),
`WIKI_DECISIONS_MAX_INPUT_BYTES` (8388608), `WIKI_QUERY_THRESHOLD` (0.5).
I token scoped e l'abilitazione dei modelli sull'account sono prerequisiti di
deployment da verificare; il codice non genera credenziali. Un input troppo
grande fallisce esplicitamente prima del provider, senza troncamento.

### Modelli per ruolo della wiki

I modelli del runtime gestito sono separati per ruolo e si applicano in modo
identico ai team interni `inbox` e `outbox` (non riguardano i team chat del
cliente, `agent_definitions` o `models_defaults` di `/api/v1/models`):

- `WIKI_SUPERVISOR_MODEL` configura l'orchestratore (supervisor) di `inbox` e
  `outbox`.
- `WIKI_SUBAGENT_MODEL` configura il subagent (child) delegato dal supervisor
  di `inbox` e `outbox`.
- `WIKI_DECISIONS_MODEL` configura il client separato `/api/alpha/decisions`
  per `wiki_query_category_index`, classificazione e riclassificazione; dopo il
  trim degli spazi usa `openai/gpt-6-luna-decisions` come default se non
  impostato o vuoto.

Tutti i valori vengono normalizzati con trim degli spazi iniziali e finali. Con
`WIKI_ENABLED=true` entrambi i ruoli chat (`WIKI_SUPERVISOR_MODEL` e
`WIKI_SUBAGENT_MODEL`) sono obbligatori e non hanno un default paid cablato nel
codice o in `compose.yaml`. `WIKI_MAINTENANCE_MODEL` resta supportato solo come
fallback indipendente per ciascun ruolo chat mancante o vuoto: una variabile
specifica di ruolo ha sempre precedenza su `WIKI_MAINTENANCE_MODEL`, e
impostare solo `WIKI_SUPERVISOR_MODEL` non fa ereditare il modello a
`WIKI_SUBAGENT_MODEL`. Tutte le chiamate restano vincolate alla allowlist
condivisa di 36 provider (`provider.only`, senza modifiche alla lista e con
`allow_fallbacks=false` su Decisions).

Le impostazioni runtime non segrete non vanno mai scritte nel file `.env` di
root (riservato ai soli segreti, senza `env_file` in Compose): si passano
tramite variabili esportate nella shell interpolata da `compose.yaml` o un file
Compose di override locale non tracciato. Il gateway Go legge la configurazione
solo all'avvio del processo: dopo aver modificato le variabili occorre ricreare
il container `gateway` (un semplice `restart` del processo riusa l'ambiente
del container esistente). Dalla root del monorepo, `make gateway` ricostruisce
e ricrea `gateway` avviando le dipendenze dichiarate in Compose (`pgbouncer`,
`redis`, `control-plane`) senza resettare il database. All'avvio il worker può
riprendere eventuali operazioni wiki già in coda:

```bash
export WIKI_SUPERVISOR_MODEL="deepseek/deepseek-v4-flash-vision-exp"
export WIKI_SUBAGENT_MODEL="deepseek/deepseek-v4-flash-vision-exp"
export WIKI_DECISIONS_MODEL="openai/gpt-6-luna-decisions"
make gateway
```

Applicare tutte le migration Laravel prima di aggiornare il gateway, anche
quando la wiki è disabilitata: il ledger dei costi riguarda tutti i provider.
Le osservazioni e i terminali in attesa usano il Redis effimero condiviso, con
`EXECUTION_USAGE_REDIS_PREFIX` specifico del deployment e `REDIS_URL` (oppure
`REDIS_ADDR`). L'avvio e le nuove ammissioni falliscono se lo spool non è
disponibile. Nessun volume, backup, RDB o AOF; PostgreSQL e S3 sono gli unici
store durevoli. La perdita Redis può lasciare costi sconosciuti/pending e turni
interrotti; i commit PostgreSQL restano validi. Vedi
[`execution-usage-recovery.md`](../../docs/execution-usage-recovery.md). `billing.status` resta
`inactive`; prezzo sconosciuto significa `pending` con `totals:null`, non zero.

Test senza chiamate provider reali:

```bash
cd apps/execution-plane
go test -race ./internal/wiki ./internal/decisions ./internal/fakesystem ./internal/orchestrator ./internal/chat
golangci-lint run ./...
```

I test `TestPG*` richiedono `TEST_DATABASE_URL` verso PostgreSQL 18 con migration
Laravel applicate in un database isolato. Coprono claim concorrenti, scadenza
durante attesa del row lock, snapshot, recupero e assenza di replay paid ambiguo.
Lo smoke documentato in [`scripts/wiki-integration/README.md`](../../scripts/wiki-integration/README.md) usa transport reali Laravel/FFS e
provider HTTP scripted; non sostituisce la verifica live autorizzata dell'account.

Protocollo FFS richiesto: branch `feat/envai-wiki-managed-v1` di
`digitalygo/fake-filesystem-for-agents`, commit
`16b3781b03a1b0faf05c7d7b41fd2cd87160dfde`. Il commit pubblicato non implica
che il servizio in produzione sia già aggiornato.
