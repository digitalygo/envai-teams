---
status: completed
created_at: 2026-10-12
updated_at: 2026-10-13
files_edited:
  - AGENTS.md
  - apps/control-plane/database/migrations/2026_10_11_000001_add_title_to_chats_table.php
  - apps/control-plane/database/seeders/ChatTitlePreviewSeeder.php
  - apps/control-plane/tests/Unit/ChatTitlePreviewSeederTest.php
  - apps/control-plane/app/Http/Resources/v1/Chat/ChatResource.php
  - apps/control-plane/app/Http/Requests/v1/UserTool/StoreUserToolRequest.php
  - apps/control-plane/tests/Unit/Migrations/AddTitleToChatsTableTest.php
  - apps/control-plane/tests/Unit/Models/ChatTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/StoreChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/GetChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Chat/IndexChatActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/UserTool/StoreUserToolActionTest.php
  - apps/execution-plane/internal/orchestrator/chattitle.go
  - apps/execution-plane/internal/orchestrator/chattitle_test.go
  - apps/execution-plane/internal/orchestrator/chattitle_runtime_test.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/delegate.go
  - apps/execution-plane/internal/orchestrator/events.go
  - apps/execution-plane/internal/orchestrator/systemprompts.go
  - apps/execution-plane/internal/orchestrator/store.go
  - apps/execution-plane/internal/orchestrator/helpers_test.go
  - apps/execution-plane/internal/orchestrator/completions_test.go
  - apps/execution-plane/internal/orchestrator/runtime_test.go
  - apps/execution-plane/internal/orchestrator/prompt_injection_test.go
  - apps/execution-plane/internal/chat/persist.go
  - apps/execution-plane/internal/chat/persist_test.go
  - apps/execution-plane/internal/gateway/router.go
  - apps/execution-plane/internal/gateway/capabilities.go
  - apps/execution-plane/internal/gateway/handlers_test.go
  - apps/execution-plane/internal/atp/schema_test.go
  - apps/execution-plane/internal/atp/scenario_test.go
  - packages/contracts/events.json
  - packages/contracts/openapi.yaml
  - packages/contracts/README.md
  - packages/contracts/EXAMPLES.md
  - docs/openapi.yaml
  - debug-ui/index.html
  - debug-ui/server.mjs
  - debug-ui/run.sh
  - debug-ui/README.md
  - debug-ui/chat-title.test.mjs
  - debug-ui/server-runtime.test.mjs
  - debug-ui/run-script.test.mjs
  - docs/agent-team-protocol.md
  - docs/envai-aaas-orchestrazione.md
  - docs/envai-aaas-direttive.md
  - docs/envai-aaas-postgres-redis-deployment.md
  - docs/envai-api-sdk-foundation.md
rationale:
  - Generare un titolo persistito prima della prima risposta dell'agente.
  - Permettere all'orchestratore di rinominare la chat con un tool built-in sempre disponibile.
  - Notificare i cambiamenti sullo stream ATP senza introdurre endpoint di rename o nuove entità di esecuzione.
  - Attivare una prova manuale locale su VPN senza modificare produzione, servizi preesistenti o credenziali utente.
  - Correggere le tre segnalazioni staticcheck della CI senza alterare le asserzioni dei test.
supporting_docs:
  - docs/agent-team-protocol.md
  - docs/envai-aaas-orchestrazione.md
  - docs/envai-aaas-postgres-redis-deployment.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md
  - apps/control-plane/substrate/expectations/orchestration/EXP-one-chat-one-history-many-turns.md
  - substrate/traces/status/2026-10-11-chat-title-workspace-state.md
  - substrate/traces/status/2026-10-13-chat-title-ci-workspace-state.md
  - .github/workflows/execution-plane-ci.yml
  - https://github.com/digitalygo/envai-teams/pull/44
---

# Titoli automatici e aggiornamenti della chat

## Riepilogo delle modifiche

La chat espone `title`, inizialmente null, su create/get/list. Il gateway genera e salva il titolo prima della prima risposta quando manca; il tool `set_chat_title` è sempre presente per l'orchestratore. Ogni cambiamento persistito produce `chat.title.updated` con payload esatto `{title}`.

Il branch `feature/chat-title-updates` nasce da `alpha` aggiornato via fast-forward, baseline `55275860c9a950eaad8e39e9d2b728149084779c`. Nessun commit, push o deploy eseguito. I file locali preesistenti sono stati preservati e verificati tramite hash.

## Motivazione tecnica

La richiesta iniziale è del 2026-10-11. L'utente ha autorizzato esplicitamente l'eccezione al ruolo Go: aggiornare esclusivamente `chats.title` e `chats.updated_at`, con scope utente/workspace/chat. Questa eccezione è registrata in `AGENTS.md`; non autorizza DDL né `UPDATE` sull'intera tabella. L'alternativa di un ulteriore canale di scrittura HTTP verso Laravel non è stata adottata dopo questa approvazione.

- La migration incrementale Laravel aggiunge una colonna nullable varchar(255), senza backfill o seed. Il rollback elimina solo la colonna.
- La generazione usa una chiamata non-stream separata allo stesso modello risolto per l'orchestratore, senza tool o contaminazione della history. L'input è limitato a 4 KiB, il timeout è 15 secondi e usage/costo confluiscono nel turno.
- Il fallback deriva un titolo dal messaggio normalizzato, limitato a 80 rune. Se un messaggio non blank contiene soltanto controlli inutilizzabili, il default finale è `Chat`. Un errore dello store iniziale fallisce il turno prima della risposta con `title_update_failed`.
- Le query sono parametrizzate e scoped a chat, workspace e utente. L'inizializzazione usa una condizione atomica per non sovrascrivere un titolo concorrente. Un titolo identico non cambia `updated_at` e non genera eventi.
- `set_chat_title` accetta solo `title`. Normalizza lo whitespace Unicode e rifiuta titoli vuoti, controlli residui o valori oltre 255 rune. Non accetta identificatori di routing. Il nome è riservato nel control plane e filtrato anche dai registri client preesistenti; il tool non è accessibile ai subagent.
- L'evento usa `agent: null`, `turn_id` del turno corrente e `seq` positivo. Il tool produce `agent.tool.start`, eventuale aggiornamento titolo e `agent.tool.complete` con kind server. I terminali del turno restano invariati.
- Il titolo non viene aggiunto a completions o al trace metadata-only. Il trace conserva l'evento con payload vuoto, senza cambiare i titoli dei task delegati. Restore e fork non sovrascrivono o copiano il metadato titolo.

Il dettaglio wire è nel [protocollo ATP](../../../docs/agent-team-protocol.md); comportamento e tool sono nella [documentazione dell'orchestrazione](../../../docs/envai-aaas-orchestrazione.md).

## Valutazione dell'impatto

L'estensione è additiva per ATP v2: 29 eventi dichiarati, 18 effettivamente emessi; nuova famiglia `chat` e feature `chat_title`. Il titolo è read-only nelle specifiche OpenAPI. Non esiste un endpoint pubblico di rename e il titolo inviato alla creazione viene ignorato come input non validato.

L'attivazione richiede la migration Laravel prima del gateway e il grant di colonna `UPDATE (title, updated_at)` sul ruolo Go. Le istruzioni e le verifiche dei privilegi sono nella [guida di deployment PostgreSQL](../../../docs/envai-aaas-postgres-redis-deployment.md). Migration e grant non sono stati applicati al database di sviluppo o in produzione: solo il database `testing` è stato modificato dai test.

Restano invariate le limitazioni preesistenti del replay residente: gli eventi in memoria non sopravvivono a restart o eviction. Il titolo persistito rimane recuperabile dalla risorsa chat. La quality review segnala come advisory non bloccante che alcune DRC conservano restrizioni precedenti, ora superseded dall'eccezione specifica in `AGENTS.md`.

## Verifica

Le implementazioni sono state delegate e poi verificate dal leader mediante lettura dei file nuovi, ispezione dei diff, controlli di scope e comandi indipendenti.

- `make test-go`, con adattatore `COMPOSE` temporaneo che esegue il medesimo `go test ./...` sul toolchain host: 26 package pass. Il Go host è 1.27.1; l'immagine dev locale stantia usa 1.26.6, inferiore al requisito del modulo 1.26.8. Nessun Makefile o runtime modificato per aggirarlo.
- `go test -race -count=1 ./...`, `go vet ./...`, `go build ./...` e `gofmt`: pass.
- `make test-laravel`: 2485 pass, 13 skip preesistenti per suite condizionali/live, nessun nuovo skip.
- Test Pest del delta: 54 pass, 230 assertion; migration up/down: 4 pass, 18 assertion.
- `make test-debug-ui`: 80 pass.
- Laravel Pint su tutti i nove file PHP modificati o nuovi: pass. `--dirty` da solo non individua i file nel container senza root Git; sono stati passati esplicitamente.
- Coverage Go del delta, misurata sugli statement dei blocchi che intersecano le righe aggiunte/modificate: 199/199, 100%; nuovo `chattitle.go`: 159/159, 100%.
- Coverage PHP: `ChatResource` 9/9, `StoreUserToolRequest` 27/27, migration 9/9 righe eseguibili, tutte al 100%. Il report migration è stato ottenuto includendo la directory migrations nel filtro della sola verifica, senza modificare la configurazione versionata.
- Contratti e documentazione: coverage N/A perché non eseguibili; lo schema eventi è esercitato dai test ATP e dai specimen negativi.
- `quality-gate-a`: PASS. `security-review-specialist-a`: PASS, nessun blocker. Entrambe le revisioni sono read-only sul delta, con l'approvazione dell'eccezione DB e i risultati deterministici.

Sono stati corretti, prima delle revisioni finali, due casi limite rilevati dal leader: avvio di letture/generazione dopo la chiusura del turno e fallback vuoto per un messaggio composto solo da controlli. I test confermano anche che un provider non cooperativo rilasciato dopo il terminale non produce nuove scritture, eventi o mutazioni di usage/costo.

Gli artefatti di verifica locali includono `/tmp/envai-chat-title-final-go.log`, `/tmp/envai-chat-title-final.cover`, `/tmp/envai-chat-title-final-race.log`, `/tmp/envai-chat-title-final-vet.log`, `/tmp/envai-chat-title-final-build.log`, `/tmp/envai-chat-title-independent-php-full.log`, `/tmp/envai-chat-title-final-clover.xml`, `/tmp/envai-chat-title-independent-migration-clover.xml` e `/tmp/envai-chat-title-independent-ui.log`. Nessun servizio di test effimero resta attivo.

## Aggiornamento 2026-10-12: prova manuale locale

### Riepilogo

Su successiva richiesta dell'utente di poter provare la feature, la migration del titolo è stata applicata al solo database locale `laravel`, tramite il percorso specifico. La debug UI mostra ora il titolo della risorsa e gli aggiornamenti live, senza perdere selezione o focus. La pagina è disponibile su `http://100.115.67.57:3333/`, con API unificata su `http://100.115.67.57:8111`.

La precedente mancata attivazione resta il risultato storico della prima fase; questa fase aggiunge esclusivamente la prova locale. Nessuna operazione SSH, produzione, commit o push eseguita.

### Motivazione tecnica

La porta VPN 8081 appartiene a un mock Deno preesistente, preservato. Il gateway usa quindi `127.0.0.1:8087`, PgBouncer `127.0.0.1:6432`; edge e UI sono bindati solo all'indirizzo VPN. Sono stati avviati soltanto PgBouncer, gateway ed edge con `--no-deps`, mantenendo gli stessi container preesistenti di control plane, scheduler, PostgreSQL, Redis e Mailpit.

- `ChatTitlePreviewSeeder` crea esplicitamente workspace e team `Prova titoli chat`, orchestratore `chat_title_preview` e una chat, tutti dell'unico utente locale già esistente. Non crea utenti o credenziali, non modifica il team demo e non è richiamato da `DatabaseSeeder`. È atomico, idempotente e no-op fuori dall'ambiente local; preserva titoli e storico alla ripetizione. Il modello `openai/gpt-4.1-mini` è stato selezionato dal catalogo disponibile con supporto ai tool.
- Il gateway usa un nuovo ruolo PostgreSQL dedicato, senza superuser, creazione schema/database/ruoli, bypass RLS, ownership o membership. Su `chats` ha solo i grant di colonna autorizzati oltre alla lettura. Le credenziali casuali e l'override Compose sono esterni a Git, in directory 0700 con file 0600.
- La prova con un ruolo realmente limitato ha rivelato due grant mancanti nella guida precedente: `SELECT (chat_id, seq)` per il conflict target del trace e `SELECT` su `completions` per l'upsert metadata-only. Sono stati aggiunti al solo ruolo della prova e documentati. Non è stato concesso `SELECT` sull'intera tabella `chat_events` né `UPDATE` sull'intera tabella `chats`.
- La UI gestisce titolo iniziale, evento `chat.title.updated`, dedup, scope della chat selezionata e sequenze vecchie. Aggiorna le etichette via `textContent` senza sostituire i nodi selezionati e gestisce la race con il refresh della lista.
- Il proxy UI mantiene il bind loopback come default. Nella prova usa l'IP VPN esplicito e inoltra solo al backend configurato: target assoluti o scheme-relative vengono rifiutati con 400, senza inoltrare il bearer a origini diverse. Un Host malformato non può più interrompere il processo.

### Impatto

La chiave di sviluppo già usata in Postman è stata riutilizzata, senza stamparla, copiarla nel repository o creare nuove chiavi. È conservata in `~/.local/state/envai-aaas/postman-vpn-token`; il browser della prova automatica è stato ripulito da DOM e localStorage e chiuso. La pagina pubblicata non include credenziali o login automatico.

Due turni reali hanno verificato titolo automatico e rename. Il titolo finale della chat di prova è `Prova titolo aggiornata`. Per osservare nuovamente la generazione iniziale, l'utente può creare una nuova chat scegliendo il team di prova e inviare il primo messaggio, poi chiedere il rename.

Il primo turno live, eseguito prima della correzione dei grant upsert, ha salvato il titolo ma non i metadati di trace/completion. L'evidenza di questo fallimento ambientale è preservata; il secondo turno ha persistito correttamente trace e completion. Nessuna riga storica è stata inventata o riscritta per nascondere il problema. Il costo aggregato osservato sullo stream dei due turni è `0.0017772` USD.

I servizi della prova manuale restano attivi come esito richiesto dall'utente. Per arrestarli: `systemctl --user stop envai-debug-ui-preview` per la UI e `bash ~/.local/state/envai-aaas/chat-title-preview/stop.sh` per gateway, PgBouncer ed edge. Il launcher privato `start.sh` riavvia solo questi ultimi servizi. Nessun processo usa-e-getta dei test resta attivo.

### Verifica

- Leader: `make test-laravel`, 2495 pass, 13 skip preesistenti, 8471 assertion; test seeder 10 pass, 43 assertion. Coverage indipendente del seeder: 92/92 statement, 100%; Pint sui due file nuovi: pass.
- Leader: `make test-debug-ui`, 110 pass. Copertura V8 del delta inline: 41/41 righe eseguibili, 100%; il test runtime verifica 90/90 righe eseguibili del server, 100%. Le tre prove comportamentali dello shell launcher coprono default, override e apertura opzionale del browser. `bash -n`, `node --check` e `git diff --check`: pass.
- Leader: suite Go completa con race detector, 26 package pass; nessun nuovo delta Go in questa fase.
- Leader: health del gateway OK, API senza bearer 401, risorsa chat/lista/capabilities autenticate attraverso il proxy UI 200. La migrazione ha una sola registrazione e la colonna nullable è presente.
- Leader: verifier dei grant con sole query read-only e login limitato, `PASS violations=0`. Whitelist effettiva: aggiornamento di `chats` solo `{title, updated_at}`, lettura di `chat_events` solo `{chat_id, seq}`. Un precedente difetto del verifier che etichettava erroneamente l'INSERT del trace come mismatch è stato corretto, con controllo negativo su una copia temporanea e nessun cambiamento dei grant.
- Leader: catture live del primo turno, titolo a seq 3 prima del testo a seq 4; secondo turno, tool start 26, titolo 27, tool complete 28. Il titolo è confermato nella risorsa persistita, il trace di rename ha payload `{}` e la completion del secondo turno contiene solo usage/costo/stato.
- Leader: Browser Use sulla pagina reale, con bearer privato in memoria, ha caricato workspace/chat, mostrato `Prova titolo aggiornata`, riletto entrambi gli aggiornamenti dal replay e mantenuto il turno inattivo. Screenshot verificato, poi stream fermato, credenziale rimossa dal browser e tab chiusa.
- Nuova judgment review `quality-gate-a`: PASS. Nuova security review `security-review-specialist-a`: PASS, nessun blocker. Advisory: il Compose di base continua a iniettare `DIRECT_DATABASE_URL` dell'owner nel container, ma il codice Go non lo legge e usa solo `DATABASE_URL` via PgBouncer; condizione preesistente, hardening successivo facoltativo.

Metadati e catture della prova sono in `~/.local/state/envai-aaas/chat-title-preview/metadata.json` e `smoke/`, senza valori di credenziali nei report. I log indipendenti sono `/tmp/envai-chat-title-preview-independent-php-full.log`, `/tmp/envai-title-preview-independent-seeder-clover.xml`, `/tmp/envai-chat-title-preview-independent-ui.log`, `/tmp/envai-chat-title-preview-independent-ui-coverage.md`, `/tmp/envai-title-preview-independent-go.log`, `/tmp/envai-chat-title-preview-independent-grants.log` e `/tmp/envai-chat-title-preview-independent-api.json`.

## Aggiornamento 2026-10-13: correzione del lint della PR 44

### Riepilogo

Dopo la pubblicazione dei commit `2796dbf`, `2b4c3e1` e `fae35b5`, la [PR 44 verso alpha](https://github.com/digitalygo/envai-teams/pull/44) ha superato cinque controlli CI, ma `golangci-lint` ha segnalato due QF1001 e un QF1002 nei test del titolo. L'utente ha autorizzato la correzione e l'aggiornamento della stessa PR. Baseline della correzione: `fae35b5b6151b5d29ef4e54b96b49636dac3a6bb`.

### Motivazione tecnica

Le tre espressioni vengono riscritte in modo equivalente, senza cambiare test, fixture, messaggi di errore o comportamento di produzione. `expectedFallback` usa uno switch taggato sulla rune. I due controlli di ordine applicano De Morgan con confronti inversi `>=` e OR, mantenendo ordine stretto, sentinelle e short-circuit. Nessuna soppressione lint o modifica alla configurazione.

### Impatto

Il delta di codice interessa soltanto `chattitle_test.go` e `chattitle_runtime_test.go`, sei righe aggiunte e sei rimosse. Contratti, schema, titoli persistiti, servizi della prova manuale e dati esistenti restano invariati. Telemetria e ricerche preesistenti non pertinenti restano escluse dalla pubblicazione. Nessun merge o deploy autorizzato da questa correzione.

### Verifica

- Il leader ha riprodotto esattamente i tre finding sul baseline con `golangci-lint v2.13.2`, stessa versione della CI.
- Dopo la correzione: full-tree `golangci-lint run --timeout 8m ./...`, zero issue, exit 0.
- `make test-go` con l'adattatore host già usato, `-race -count=1`: tutti i 26 package pass.
- `go vet ./...`, `gofmt -l` sui due file e `git diff --check`: pass.
- Coverage della correzione N/A per la sola riscrittura equivalente dei sorgenti di test, non instrumentati dal profiler Go. Il codice di produzione del titolo, invariato, resta a 159/159 statement coperti, 100%.
- Judgment review indipendente `quality-gate-a`: PASS. Nuova security review N/A: il delta non tocca API, autenticazione, schema, segreti o codice di produzione; restano valide le review precedenti della feature.

Evidenze locali: `/tmp/envai-chat-title-ci-before-lint.log`, `/tmp/envai-chat-title-ci-fix-independent-lint.log`, `/tmp/envai-chat-title-ci-fix-independent-tests.log`, `/tmp/envai-chat-title-ci-fix-independent-vet.log` e `/tmp/envai-chat-title-ci-fix-independent.cover`. Stato della pubblicazione e controlli remoti sono consultabili nella PR 44.
