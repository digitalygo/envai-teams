---
document_type: mycelium-plan
plan_id: 2026-10-13-chat-cron-wakeups
status: completed
created_at: 2026-10-13
planner: planner
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-13T17:09:47Z
last_updated_at: 2026-10-14
---

# Cron di chat e risvegli programmati

## Current execution snapshot

- **Status:** Implementazione completata e verificata il 2026-10-14, con variazione V-001 approvata dall'utente prima dell'avvio.
- **Baseline identity:** `2026-10-13-chat-cron-wakeups`, baseline versione 1 del planner, preservata; variazione di requisiti V-001 del 2026-10-13.
- **Execution baseline:** `b590e6b8758b53346d4e0356c384585373b1b8ea`, topic branch `feature/chat-cron-scheduling-20261013`; cursore quality iniziale identico.
- **Active phase:** Nessuna; Phase 1-5 completate.
- **Last verified checkpoint:** 2026-10-14T01:35:01Z, delta finale, quality e security PASS, cleanup e migration applicativa ancora Pending.
- **Last successful checks:** `make test`: 27 package Go, 2748 test Laravel con 9681 assertion e 13 skip preesistenti, 121 test UI senza skip. Full Go race/vet/build e golangci-lint 2.13.2, zero issue; Pint 84 file, edge 93 assertion, Compose config quiet, 37 esempi eventi con JSON Schema e format assertions. Coverage delta Go 988/1084 statement (91,14%), PHP 1542/1629 righe (94,66%), UI 53/53 (100%), migration 98/98. Package finale `/tmp/envai-cron-review-final-r1`, manifest SHA-256 `72d92112fd4d9e7228a25ac4301b0082792ea28af8e1bc14bafb9e4e35e8c298`.
- **Open blockers:** Nessuno per il codice approvato. Attivazione operativa separata: migration applicativa, segreto S2S e abilitazione `tools_enabled` restano all'operatore.
- **Required approvals and gates:** Quality deterministica e judgment dopo ogni slice coerente; security read-only su API, schema, autenticazione, contenuto e runtime; delta coverage 80-100%, almeno 90% sulle nuove action/request/resource PHP. Nessuna pubblicazione o migration applicativa autorizzata.
- **Next action:** Handoff del codice e della guida `docs/envai-aaas-cron.md`; nessun push o deploy. Applicare migration e configurazione solo su successiva attivazione autorizzata.

## Planner baseline

### Problem statement

Le chat partono solo da `POST /api/v1/chats/{chat_id}/messages`: nessun turno può riattivarsi da solo e non esiste uno scheduler per conversazione.
Il design congelato introduce un tool nativo `cron` per l'orchestratore root, con limiti di terminazione espliciti, consegna durevole nel limite del possibile e isolamento per tenant.
Implementazione e scope restano bloccati finché l'utente non approva il design.

### Research and evidence

I bullet che seguono sono fatti verificati da letture dirette del leader, salvo la voce finale, marcata come previsione del planner.

- Verifica di baseline: HEAD `b590e6b8758b53346d4e0356c384585373b1b8ea`, allineato a `origin/alpha`; restano non tracciati e vanno preservati `.ai-telemetry/`, `substrate/traces/research/2026-10-06-pii-mapping-registry.md` e `substrate/traces/research/2026-10-06-private-ocr-for-pii.md`.
- `AGENTS.md:98-108` definisce la regola di un solo Postgres con migration Laravel e il modello chat/team; `.github/CONTRIBUTING.md:151,210,235` impone action-first e lo scaffolding `php artisan make:action-request`.
- `apps/control-plane/routes/console.php:20-28` e `compose.yaml:118-166` mostrano lo scheduler ogni minuto con `onOneServer`/`withoutOverlapping` e i worker in coda già presenti.
- `apps/execution-plane/internal/chat/chat.go:159-248` mostra l'ammissione del turno in memoria con persistenza best-effort; `internal/chat/persist.go:109-136` e `internal/chat/manager.go:197-287` mostrano l'hydrate fail-open.
- `apps/execution-plane/internal/orchestrator/loop.go:94-103` elenca i tool nativi root hardcoded; `internal/orchestrator/runtime.go:371-377` emette `turn.started` con `turn_id` e `input`.
- `apps/execution-plane/internal/gateway/handlers.go:88-118` e `internal/gateway/router.go:104-113` espongono solo API pubbliche con JWT, senza un percorso interno autenticato.
- `apps/control-plane/app/Jobs/PruneChatContexts.php:23-35` e `apps/control-plane/config/envai.php:47-49` potano i contesti a 14 giorni senza condizioni.
- `packages/contracts/events.json:198-215` tiene `turn.started` strict senza campo `source`; `debug-ui/index.html:3374-3382` rende la bolla utente incondizionatamente.
- `apps/control-plane/app/Services/Media/MediaObjectReclaimer.php:90-134` fornisce il pattern esistente di claim, lease e fencing riusabile per lo scheduler.
- `apps/execution-plane/internal/gateway/capabilities.go:14-40` elenca eventi emessi e feature (`chat_title`, `client_tools`); il tipo `chat.cron.wakeup` e la feature cron vanno aggiunti anche lì.
- Le direttive annidate `apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md`, `DRC-envai-aaas-client-tools.md`, `infrastructure/DRC-envai-aaas-control-execution-plane.md` e `auth/DRC-envai-aaas-auth-and-workspace-isolation.md`, non alla root, contengono liste di grant e fallback team stale, sovrascritti in modo stretto da `AGENTS.md` e dalla direttiva chat corrente; non autorizzano nuovi grant.
- Le expectation autoritative vivono sotto `apps/control-plane/substrate/expectations/orchestration/`: `EXP-one-chat-one-history-many-turns.md` e `EXP-every-chat-is-bound-to-a-team.md`.
- I trace operativi `substrate/traces/operations/2026-10-12-chat-title-updates.md` e `2026-08-24-chat-execution-model.md` registrano il pattern del tool server nativo e il caveat del replay in memoria.
- La ricerca copre quattro domini locator e quattro domini analyzer, con cross-verifica pattern-finder; questo piano incorpora le conclusioni senza creare un file di ricerca separato.
- Previsione del planner: i punti di innesto previsti (tool nativo, scheduler Laravel, ledger, canale interno) poggiano sui pattern esistenti e non richiedono nuovi grant SQL per Go.

### Hypotheses, decisions, and rationale

Design congelato, da approvare esplicitamente dall'utente prima di qualsiasi implementazione. Nessuna espansione di scope è nascosta in queste scelte.

- Il tool `cron` è nativo, kind `server`, disponibile solo per l'orchestratore root. L'esposizione è opzionale tramite l'oggetto esistente `AgentDefinition.ToolsEnabled` con nome `cron`, con enforcement sia in esposizione sia in dispatch, e va aggiunto ai deny dei tool primari. Non è un `user_tool` né un `external_tool`; il nome va riservato e le collisioni legacy dei client tool filtrate.
- La firma copre `create`, `list` e `cancel`. In `create` il prompt è non vuoto e limitato, `interval_minutes` è un intero positivo minimo 1, `start_at` è ISO8601 con offset e il primo fire mancante vale creazione più intervallo; `repeat_count` è positivo e/o `until` è ISO8601 con offset futuro. Serve almeno un limite di terminazione, entrambi si fermano al primo, e non esistono cron infiniti né espressioni cron unix raw nella prima versione.
- `repeat_count` conta i risvegli distinti ammessi, inclusi i turni poi falliti o cancellati, non i tick dello scheduler, i retry o i successi del provider. Il timing è fixed-rate dall'origine, le scadenze sono in UTC per evitare sorprese DST locali, il tick al minuto e le code implicano consegna non in tempo reale, e il valore `cron` non viene mai interpretato come codice OS.
- user, workspace, chat e team derivano dal runtime autenticato e mai da argomenti del tool; il wake resta sempre nella stessa chat con lo stesso `chat.team_id`, senza override di modello o agente, e parte sempre come root.
- La persistenza usa solo migration Laravel e due tabelle correlate. `chat_crons` porta schedule, prompt corrente, status active/completed/cancelled/failed, intervallo, inizio, until, contatore e next_due. `chat_cron_occurrences` è un ledger di consegna metadata-only con unique su cron_id più scheduled_at, occurrence_id, lease token con scadenza e retry_at, status, turn_id ammesso ed error codes, senza copia del prompt.
- Cascade su delete di chat, utente o workspace; nessuna copia delle schedule su fork o restore. Il prompt di completed e cancelled viene eliminato con purge e cleanup Laravel bounded, senza contenuto durevole in completions, chat_events o log. L'estensione stretta della regola content-only-context della DRC chat-execution-model per la configurazione futura del prompt richiede approvazione e documentazione.
- Il CRUD cron e il ledger di delivery e admission passano da endpoint HTTP INTERNAL autenticati. Laravel possiede tutte le scritture di schedule e ledger: il tool Go invia richieste CRUD autenticate a Laravel; il worker Laravel esegue il dispatch verso l'endpoint wake interno di Go, che risolve l'occorrenza tramite un client Laravel autenticato. Non si aggiungono grant SQL per Go.
- Le credenziali di servizio sono dedicate, con purpose e audience, binding di body, path e method, validità temporale e controlli di replay, URL target versionati e fissi, nessun redirect arbitrario, nessun bearer utente persistito o riusato e ownership ricontrollata.
- Le route interne restano fuori dall'edge anche dal fallback; gli endpoint diretti richiedono comunque autenticazione. Il meccanismo di auth, nuovo rispetto allo stato attuale, passa quality e security review; la config non segreta vive in file versionati e solo i nuovi secret stanno in env.
- Lo scheduler Laravel aggiunge in `routes/console.php` un comando `everyMinute()->onOneServer()->withoutOverlapping(...)`. La scansione delle occorrenze dovute è bounded e transazionale, persiste l'occorrenza prima del dispatch in coda e la recupera se l'enqueue fallisce; i job fanno un dispatch HTTP breve, non eseguono il modello e non tengono il worker fino al completamento. Claim condizionali su DB, lease e fencing seguono il pattern di `MediaObjectReclaimer`.
- Un 409 busy ritenta la stessa singola occorrenza pending senza consumare repeat_count e senza interrompere il turno live; i tick persi sono coalesced senza burst di backlog, con il next future slot allineato dopo l'ammissione effettiva. Il cutoff `until` è verificato all'ammissione effettiva e nessun nuovo wake parte oltre. `cancel` è linearizzato con l'ammissione dell'occorrenza: blocca gli avvii futuri, mentre il turno già ammesso non viene cancellato e richiede la cancel API esistente usata separatamente.
- Ogni risveglio consuma un turno normale. L'esposizione è opt-in per agente e il numero di avvii programmati è finito in base a `repeat_count` e/o `until`. Usage e costi sono registrati nelle completion normali, senza garanzia di un tetto monetario e senza introdurre un budget per chat.
- La separazione tra `chat_crons` e `chat_cron_occurrences` tiene lo schedule compatto e il ledger di consegna idempotente: il ledger non duplica contenuto e la unique su cron_id più scheduled_at regge l'idempotenza durevole.
- Il dedupe durevole è un CAS atomico interno Laravel dell'occorrenza, sotto l'ammissione chat serializzata di Go, prima del lancio del modello, con `turn_id` stabile generato una volta; una consegna ripetuta o un ack HTTP perso ritornano lo stesso status e id invece di riavviare.
- La lease expiry sul dispatch pre-ammissione è recuperabile; ADMITTED non viene mai ritentato o rilasciato automaticamente per un ack mancante, per i metadata di completamento o per la scadenza della lease.
- Un crash dopo l'ammissione durevole e prima del lancio del modello, o durante il turno, può lasciare l'occorrenza interrotta o non confermata e nessuna risposta completata: si registrano e riconciliano metadata espliciti, senza garantire exactly-once dell'esecuzione LLM. Un esito HTTP ambiguo dell'ammissione fa fallire chiuso con query della stessa occorrenza prima di procedere.
- L'ammissione ritorna direttamente `turn_id` invece di `Chat.TurnID` dopo, eliminando la race esistente. Go può mantenere i ruoli DB invariati con ownership control-plane, ma l'update del ledger via rete richiede test sulle finestre di cancel e crash. La prima versione consegna su un solo gateway con lo stato chat process-local esistente, senza locking multi-replica né replay SSE completo durevole.
- Il contratto ATP cresce con l'evento additivo `chat.cron.wakeup`: `agent:null`, `seq` positivo e stesso `turn_id`, data con cron_id, occurrence_id, scheduled_at, fired_at e prompt. Primo `turn.started` e ultimo il terminale consueto; il wakeup è emesso dopo lo start e prima della provider call. Lo schema strict di `turn.started` guadagna `source` opzionale con enum user|cron, dove l'assenza vale user; l'origine cron non è impostabile tramite l'API pubblica dei messaggi e i metadata sono preservati anche nel fallback early-failed start.
- La UI fa il reset turno normale su `turn.started` cron senza bolla utente umana; il wakeup dedicato è filtrabile con una singola riga automatic-message, nessun duplicato, e le risposte restano normali.
- Il tipo evento va in capabilities, feature cron, events.json, OpenAPI e docs mirror, e documentazione ATP; prompt e input vengono sanitizzati dai trace lasciando solo identificatori e orari.
- `PruneChatContexts` (oggi 14 giorni) deve preservare `chat_contexts` quando esistono schedule attive o occorrenze deliverable pendenti. Gli errori di hydration di una chat schedulata falliscono chiusi solo per il cron, con retry senza start invece di una history fresca silenziosa; un contesto davvero mancante resta ammesso come nuova chat, ma il cron non può ricostruire contenuto storico perduto, limitazione esplicita. Il percorso utente normale resta invariato.
- I server tool funzionano a frontend disconnesso; i client tool restano invariati e richiedono un client rispondente, altrimenti vanno in timeout.
- Nessuna claim che il prompt del wakeup SSE sopravviva al restart del gateway: resta il gap di replay in memoria esistente, mentre ledger e API danno metadata durevoli di schedule e occorrenza, non il transcript completo.

Non-obiettivi espliciti della prima versione:

- Nessun cron infinito, nessuna espressione cron unix raw e nessuna esecuzione di codice OS.
- Nessun exactly-once dell'esecuzione LLM e nessun replay SSE completo durevole.
- Nessun locking multi-replica: la consegna vive su un solo gateway.
- Nessun nuovo grant SQL per Go e nessuna modifica ai client tool.
- Nessuna cancellazione del turno già ammesso tramite il nuovo percorso: resta l'API cancel esistente.

### Planned phases

#### Phase 1: approvazione di contratto, policy ed eccezioni strette

- **Objective:** Ottenere l'approvazione utente esplicita sul design congelato, sull'eccezione content-only-context e sui confini di sicurezza, senza scrivere codice.
- **Planner predictions:** Nessun file applicativo. Dopo l'approvazione sono previsti solo aggiornamenti documentali mirati in `apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md` per l'eccezione stretta e, se richiesto, in `docs/agent-team-protocol.md`. Il ledger del piano registra l'esito.
- **Proposed steps:**
  1. Presentare design, limiti e non-obiettivi all'utente.
  2. Registrare approvazione o modifiche richieste nel checkpoint di piano.
  3. Congelare la baseline approvata; nessuna issue di implementazione viene creata prima dell'approvazione.
- **Rationale:** L'implementazione tocca schema condiviso, auth e dati persistiti; il consenso esplicito evita di cablare scelte non approvate.
- **Predicted verification:** Conferma esplicita dell'utente registrata nel ledger; nessun test eseguibile. I test del piano stesso sono N/A perché il documento non è eseguibile.
- **Completion criterion:** Approvazione registrata, nessuna condizione aperta su scope o eccezioni.

#### Phase 2: control plane, persistenza e API

- **Objective:** Modelli, migration, action, servizi, auth service-to-service e API utente e interne.
- **Planner predictions:** Nuove famiglie in `apps/control-plane/database/migrations/` (`*_create_chat_crons_table.php`, `*_create_chat_cron_occurrences_table.php`); `apps/control-plane/app/Models/ChatCron.php` e `ChatCronOccurrence.php`; `apps/control-plane/app/Actions/v1/ChatCron/`; `apps/control-plane/app/Http/Requests/v1/ChatCron/`; `apps/control-plane/app/Http/Resources/v1/ChatCron/`; `apps/control-plane/app/Services/ChatCron/`; auth in `apps/control-plane/app/Services/Auth/` e middleware dedicato; route utente in `apps/control-plane/routes/api.php` per `GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/crons` e `DELETE /api/v1/workspaces/{workspace_id}/chats/{chat_id}/crons/{cron_id}`; riserva del nome `cron` in `apps/control-plane/app/Http/Requests/v1/UserTool/StoreUserToolRequest.php` e nel test `apps/control-plane/tests/Feature/Http/Actions/v1/UserTool/StoreUserToolActionTest.php`; route interne in una famiglia dedicata registrata nel bootstrap; config retention e purge in `apps/control-plane/config/envai.php`.
- **Proposed steps:**
  1. Generare ogni endpoint con `make artisan ARGS='make:action-request ...'`, una issue per action e un test per action, senza file action manuali.
  2. Aggiungere modelli, migration con cascade e unique, servizi ledger e purge.
  3. Implementare auth service-to-service e route interne non esposte dall'edge, poi le API.
- **Rationale:** Contratti e persistenza vengono prima di scheduler e runtime, così le fasi successive consumano superfici stabili.
- **Predicted verification:** `make test-laravel` con filtro ChatCron e suite piena; validazione input, tenant isolation, cascade, auth e replay; copertura delta 80-100% e almeno 90% su action, request e resource nuovi.
- **Completion criterion:** API utente e interne verdi, migration reversibile e testata, nessun nuovo grant SQL per Go, auth revisionata.

#### Phase 3: scansione delle occorrenze dovute, coda e retention

- **Objective:** Scansione delle occorrenze dovute, persistenza prima del dispatch, retry, recovery, cutoff, cancel e purge prompt.
- **Planner predictions:** `apps/control-plane/app/Console/Commands/ScanDueChatCrons.php`; job in `apps/control-plane/app/Jobs/ChatCron/`; aggiornamento di `apps/control-plane/routes/console.php`; modifica di `apps/control-plane/app/Jobs/PruneChatContexts.php` per la retention selettiva; nuovi parametri in `apps/control-plane/config/envai.php`.
- **Proposed steps:**
  1. Scansione bounded e transazionale con claim condizionale e unique cron_id più scheduled_at.
  2. Dispatch breve con recovery dell'enqueue e retry della singola occorrenza su 409 senza consumare repeat_count.
  3. Coalescing dei tick, allineamento del next slot, cutoff `until` all'ammissione e cancel linearizzato.
  4. Retention contesti con schedule attive o occorrenze pendenti e purge prompt per completed e cancelled.
- **Rationale:** Scheduler e ledger devono essere corretti prima che Go li consumi, perché definiscono admission, idempotenza e finestre di crash.
- **Predicted verification:** Test con clock controllabile, nessuno sleep reale e nessun provider: duplicati, crash prima e dopo l'ammissione, recovery worker, finestre cancel, coalescing, cutoff, retention e purge.
- **Completion criterion:** Scanner idempotente e bounded, occorrenze durevoli, prompt rimosso dallo storage delle schedule dopo il cleanup mentre la history legittima in `chat_contexts` resta consentita, delta test verdi.

#### Phase 4: tool Go, ammissione interna e metadati di origine

- **Objective:** Tool `cron` server-only, endpoint wake interno, ammissione CAS con `turn_id`, origine `source` e nuovo evento.
- **Planner predictions:** `apps/execution-plane/internal/orchestrator/cron.go` e registrazione in `tools.go` e `loop.go`; filtro collisioni in `apps/execution-plane/internal/orchestrator/loop.go` e deny di `primaryTools` in `apps/execution-plane/internal/orchestrator/events.go` e `apps/execution-plane/internal/orchestrator/runtime.go`; `apps/execution-plane/internal/subagent/permissions.go` solo se servono modifiche agli helper; endpoint interno in `apps/execution-plane/internal/gateway/handlers.go` e `router.go`; ammissione e CAS in `apps/execution-plane/internal/chat/chat.go`, `persist.go` e `manager.go`; origine in `apps/execution-plane/internal/orchestrator/runtime.go`; schema in `packages/contracts/events.json` e capabilities in `apps/execution-plane/internal/gateway/capabilities.go`.
- **Proposed steps:**
  1. Implementare il tool nativo e il filtro delle collisioni, con enforcement di esposizione e dispatch.
  2. Aggiungere l'endpoint interno di wake e il client Laravel autenticato corrispondente.
  3. Introdurre CAS, `turn_id` diretto e recovery; emettere `turn.started` con `source` e `chat.cron.wakeup` nell'ordine previsto.
- **Rationale:** Il runtime Go è l'unico punto che serializza l'ammissione; il dedupe durevole deve vivere lì prima del lancio del modello.
- **Predicted verification:** `make test-go ARGS='-race -count=1'`; schema positivo e negativo; lost ack duplicato; crash prima e dopo l'ammissione; ammissione su DB reale con ruolo limitato senza nuovi grant; source non forgiabile; ordine eventi con early fallback.
- **Completion criterion:** Tool esposto e dispatchato solo per root e solo se abilitato, ammissione durevole, evento conforme e sanitizzato, percorso utente invariato.

#### Phase 5: contratti, debug UI, documentazione e chiusura

- **Objective:** Allineare contratti e documentazione, correggere la UI e chiudere i gate.
- **Planner predictions:** `packages/contracts/events.json`, `packages/contracts/openapi.yaml`, `packages/contracts/EXAMPLES.md`, `docs/agent-team-protocol.md`, `debug-ui/index.html` e test Node in `debug-ui/*.test.mjs`; eventuale mirror in `docs/openapi.yaml`.
- **Proposed steps:**
  1. Estendere contratto, esempi e documentazione ATP con il nuovo evento e `source`.
  2. Aggiornare la UI per filtro, dedup replay ed escaping, senza bolla utente su origine cron.
  3. Eseguire in gruppo le verifiche di chiusura: `make test-go`, `make test-laravel`, `make test-debug-ui`, delta coverage, quality gate, security review e cleanup delle risorse effimere.
- **Rationale:** La chiusura raggruppata in un'unica fase riusa la stessa baseline verificata ed evita gate parziali.
- **Predicted verification:** Delta coverage eseguibile 80-100% e almeno 90% su action, request e resource PHP nuovi; Go `-race`; schema positivo e negativo; ruolo limitato reale senza nuovi grant; lost ack, crash, recovery worker, cancel e cutoff, tempo controllabile senza sleep reali, prune retention, client tool assenti, source non forgiabile, ordine eventi, UI. Security esplicita su auth service-to-service, prompt persistiti, opt-in per agente e numero finito di avvii programmati, senza garanzia di un tetto monetario, tenant isolation. Testing via Makefile, preferendo Podman compatibile e senza modificare i servizi preesistenti.
- **Completion criterion:** Ogni fase chiusa con verifica indipendente, gate deterministici, quality e security registrati, limiti residui espliciti e nessuna risorsa effimera attiva.

La sequenza segue le dipendenze reali: prima le approvazioni, poi contratti e persistenza, poi lo scheduler che produce il ledger, poi il runtime Go che consuma ledger e ammissione, infine contratti, UI e gate. Non esistono scorciatoie parallele sicure, perché ogni fase consuma invarianti verificate della precedente e la chiusura deve giudicare un delta unico e congelato.

## Execution ledger

### Ledger rules

Solo l'orchestratore aggiorna questo ledger, in append, preservando la baseline del planner. Le voci registrano eventi materiali con fatti verificati in modo indipendente, non log grezzi di strumenti.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-13T17:09:47Z: baseline e requisiti approvati

- **Event:** Phase 1 completata; autorizzazione all'implementazione ricevuta, con requisiti della variazione V-001.
- **Planner prediction:** Baseline v1 richiedeva approvazione e proponeva soltanto nuovi turni nella stessa chat, rinvio quando busy e cutoff stretto all'ammissione.
- **Subagent claims:** Locator e analyzer dei quattro domini e pattern-finder confermano assenza del cron, `steer` recording-only, inbox background non generica, assenza di DELETE chat/workspace e necessità di proteggere il prune. I dettagli sono nella ricerca di revisione già letta dal leader.
- **Orchestrator finding:** L'utente ha corretto il comportamento, approvato la proposta rivista e confermato che le consegne pendenti possono completarsi dopo `until`. L'implementazione conserva un solo turno per chat e non modifica il percorso pubblico dei messaggi umani.
- **Independently verified facts:** Lettura diretta di piano, ricerca, sorgenti, DRC ed EXP; default remoto `alpha`; `git pull --ff-only` aggiornato; HEAD `b590e6b`; nessun diff applicativo; stato e hash preesistenti registrati. Il topic branch con suffisso data evita una collisione con un branch omonimo già esistente.
- **Decision and impact:** Accettata V-001. Il consenso copre nuove API cron e contenuto di configurazione persistito, non deploy, grant SQL Go, nuovi endpoint DELETE chat/workspace o pubblicazione. La baseline del planner rimane immutabile.
- **Next action:** Phase 2, schema Laravel single-writer, contratti interni di consegna e implementazioni Go isolate.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-13T19:02:55Z: schema e primitive di consegna verificati

- **Event:** Slice core accettata; Phase 2 resta aperta per API e autenticazione, Phase 4 ancora da integrare.
- **Planner prediction:** Due tabelle e root-only rinviato; la variazione approvata richiede protezioni DB e inbox immediata nello stesso turno.
- **Subagent claims:** Backend-a ha implementato migration incrementale, modelli, calcolo ricorrenze, guardie e test. Due candidati Go isolati hanno implementato inbox e callback di ammissione; backend-b ha fornito evento immediato e gestione cancellazione/startup più completa.
- **Orchestrator finding:** Lettura dei sorgenti e dei diff, test indipendenti e confronto ordinato correttezza/convenzioni/semplicità hanno selezionato backend-b. Backend-a Go emetteva l'evento solo al consumo, incompatibile con la consegna immediata. Corrette prima dei gate la policy no-comments, l'ordine cron/guardie, FK origine composita, parsing ISO8601 e overflow, rilascio delle guardie destinazione senza attendere tutta la durata del cron. Migration ora crea anche `chat_cron_guards` con FK RESTRICT: nessun privilegio Go nuovo.
- **Independently verified facts:** `make test-go` con adattatore host delegato, `-race -count=1`: tutti i 26 package PASS; entrambi i candidati iniziali avevano superato anche vet/build. Winner ricontrollato e integrato con commit di race locale `384970a63955a1e663b0ad327f562158f4263ef8`, nessuna pubblicazione; worktree e branch temporanei rimossi dopo il merge. Pest finale tramite Makefile e filtro ChatCron: 111 PASS, 341 assertion; clover indipendente include migration 98/98, schedule 163/165, guardie 83/84 e modelli 100%. Go delta 338/365 statement, 92,60%. Nessuna migration ai database `laravel` o produzione e nessun servizio preesistente alterato.
- **Decision and impact:** Quality judgment `quality-gate-a`: PASS; security `security-review-specialist-a`: PASS, con advisory non bloccanti da considerare nell'integrazione (callback ledger idempotente, scope destinazione, validazione update, eventi interni riservati). Cursore quality avanzato al package core congelato `/tmp/envai-cron-review-core-r1`, manifest `49d683e0ccce656af5fe084ec49ace8e351288afd8c292964ff09ca6fa9c5bb5`. Le primitive non garantiscono exactly-once dell'LLM; un successo del CAS remoto seguito da perdita del processo resta ammissione non confermata, mai retry automatico duplicante.
- **Next action:** API manuali e interne, worker/scanner/recovery/cleanup Laravel; HTTP/tool/eventi Go; contratto wire condiviso e UI filtrabile.

#### Checkpoint 2026-10-14T01:35:01Z: API e ammissione completate

- **Event:** Phase 2 completata dopo verifica combinata delle interfacce HTTP reali e dei gate finali.
- **Planner prediction:** Action-first, API owner/workspace-scoped, servizio interno autenticato e nessun nuovo grant Go.
- **Subagent claims:** Sette action scaffolded per ENVAS-34..40, HMAC, risorse/policy/request e contratti pubblici OpenAPI. Backend-a ha consegnato una prima slice; backend-b ha corretto criticità verificate dal leader senza rollback di lavoro utile.
- **Orchestrator finding:** Corrette transizione `admitted -> delivered` con ricevuta durevole coerente, mode della destinazione da snapshot immutabile anziché dal cron aggiornato, lock order, tre nuovi skip eliminati, Unicode whitespace e UTF-8, JSON massimo di 16000 emoji entro il limite di risposta, Collection per i body delle action e floor ripetizioni ricontrollato sotto lock. DELETE conserva le ricevute e mette una fence solo agli input non ammessi.
- **Independently verified facts:** Suite Laravel completa 2748 PASS, 9681 assertion, 13 skip già presenti; delta/coverage 273 PASS e 1290 assertion, tutte le nuove action/request/resource oltre il 90%; Pint 84 file PASS. Interoperabilità HMAC con fixture nota, ammissione/ack, scope e nuove chat idempotenti coperti da test. Schema applicativo verificato read-only ancora Pending.
- **Decision and impact:** Accettato il package finale, quality e security PASS. API e migrazione sono pronte senza modificare privilegi SQL del gateway o attivare i servizi reali.
- **Next action:** Handoff, attivazione separata dell'operatore.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-14T01:35:01Z: scheduler e retry completati

- **Event:** Phase 3 completata.
- **Planner prediction:** Scansione bounded, ledger prima della coda, recovery, cutoff, cancellation e retention.
- **Subagent claims:** Scanner e worker con lease, massimo quattro invii totali, backoff, reconciliation e cleanup; pending oltre `until`, origine e destinazioni protette.
- **Orchestrator finding:** `until` e `max_until` fermano soltanto nuove date; ogni pending conserva snapshot e budget. Fallimento definitivo per singola occorrenza, senza bloccare scatti successivi. Parent/workspace/chat/occurrence/guard lock order coerente e HTTP fuori dalle transazioni. Preactivazione sicura: schema assente o secret mancante è no-op; schema parziale blocca scanner e pruning; pruning legacy mantiene il controllo dell'età aggiornato.
- **Independently verified facts:** Clock controllati e HTTP fake su retry, ack persi, lease scadute, enqueue, batch, backfill, until/max horizon, snapshot di mode/prompt, count monotono, cancellation e guardie. Suite completa e coverage del package finale PASS; edge Podman 93 assertion include esclusione dei path interni.
- **Decision and impact:** Nessuna attivazione locale o produzione, nessun provider reale. Risorse Docker preesistenti preservate; test Laravel one-off rimosse con `--rm`.
- **Next action:** Handoff, configurazione dei processi e migration solo dall'operatore.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-14T01:35:01Z: integrazione Go e ATP completata

- **Event:** Phase 4 completata.
- **Planner prediction:** Tool nativo, ammissione CAS, source ed evento ATP additivo.
- **Subagent claims:** Backend-a per l'integrazione Go è terminato con `Provider finish_reason: error`, senza nuovi file Go rispetto al core; fallback sequenziale backend-b ha completato client/auth/tool/route/eventi e test, preservando PHP e core verificati.
- **Orchestrator finding:** Cron agli agenti abilitati con deny esplicito e intersezione per i child; contesto di routing mai dal modello. Ricevute duplicate fermano la mutazione locale, la chat nuova nasce una sola volta in Laravel. Inbox nel turno corrente, evento immediato e source cron solo nei nuovi turni. Corrette compaction in volo che poteva eliminare input pending, overflow integer e quattro finding staticcheck senza soppressioni.
- **Independently verified facts:** Tutti i 27 package con `-race -count=1`, vet e build PASS; golangci-lint 2.13.2 full-tree, zero issue. Coverage delta Go 988/1084, 91,14%. Schema ATP positivo/negativo, frame SSE reali, nuovi turni/iniezioni, strict hydration e trace content-free verificati; JSON Schema completo su 37 esempi documentali con format assertions.
- **Decision and impact:** Ammissione idempotente, non exactly-once dell'LLM. Restano resident replay e gateway singolo documentati; nessun nuovo SQL Go o dependency upgrade.
- **Next action:** Handoff, nessun processo effimero lasciato attivo.

### Phase 5 execution checkpoints

#### Checkpoint 2026-10-14T01:35:01Z: UI, gate finali e cleanup

- **Event:** Phase 5 e lavoro approvato completati.
- **Planner prediction:** Contratti, documentazione, UI filtrabile e gate deterministici/quality/security.
- **Subagent claims:** Frontend-a ha implementato righe automatiche e checkbox; documentation-writer-a ha allineato protocolli/guida/DRC/EXP senza toccare codice.
- **Orchestrator finding:** UI distingue source cron senza bolla umana; nessun reset del turno su iniezione; duplicate per occurrence, scope chat e testo ostile gestiti in modo sicuro. Il filtro è soltanto di rendering e conserva stato, cursor e risposte normali. Documentate attivazione separata e limite del list nativo non paginato.
- **Independently verified facts:** 121 Node test PASS, zero skip; 53/53 righe inline del delta coperte. Browser Chrome reale con soli dati fake: due messaggi automatici distinti, zero bolla umana, risposta corrente preservata, dedupe, testo `<img ...>` non eseguito; checkbox 2 -> 0 -> 2, stato/cursor invariati. Tab chiuse e server UI PID 3022852 fermato. Podman edge adapter mantiene bridge, nonroot/cap/read-only/tmpfs/healthcheck e normalizza solo differenze provate; 93 assertion PASS e zero residui di test. Hash delle tre ricerche preesistenti invariati.
- **Decision and impact:** Package `/tmp/envai-cron-review-final-r1`, 146 file e 123 rispetto al cursore core, manifest `72d92112fd4d9e7228a25ac4301b0082792ea28af8e1bc14bafb9e4e35e8c298`. `quality-gate-a`: PASS. `security-review-specialist-a`: PASS, nessun blocker. Advisory non bloccanti: list nativo non paginato/response cap, cache vendor Pest non scrivibile nei test one-off e differenze bookkeeping Podman senza aardvark, tutte documentate e senza weakening.
- **Next action:** Consegnare la guida e i risultati, senza commit aggiuntivi, push o deploy.

## Plan-variation ledger

### Variation V-001: consegna immediata, nuove chat e limiti approvati

- **Baseline reference:** Planner baseline, Hypotheses, decisions, and rationale: root-only, same-chat-only, retry su busy, coalescing, cascade e cutoff stretto; Phase 2 API senza update e Phase 3 rinvio.
- **Discovered evidence:** Requisiti dell'utente e ricerca `2026-10-13-chat-cron-requirements-revision.md`; le letture dirette confermano che il runtime corrente richiede una vera inbox tipizzata e una barriera atomica con la finalizzazione.
- **Decision:** Tool nativo `cron` agli agenti abilitati, con permessi derivati per i child. Modalità `same_chat` e `new_chat`. Se il turno è attivo, accettazione ed evento immediati e consumo alla successiva iterazione sicura nello stesso turno; se non è attivo, nuovo turno. Messaggi distinti, anche simultanei, senza unicità di cron per chat e senza accorpamento delle consegne accettate.
- **Scope and downstream impact:** Laravel possiede migration, CRUD e ledger tramite canale HTTP interno autenticato; Go non riceve nuovi grant SQL. Ogni nuova chat nasce una volta per occorrenza, nello stesso workspace con team esplicito ereditato e history vuota. API manuali GET lista/dettaglio, PATCH e DELETE su `/api/v1/workspaces/{workspace_id}/crons`. Update solo per occorrenze future; pending con snapshot immutabile; delete mette una fence agli avvii non ancora accettati. Protezione contesto e cancellazione origine anche indiretta, con guardie transazionali/DB e prune ricontrollato; nessun nuovo DELETE chat/workspace.
- **Approval:** L'utente conferma che le consegne pendenti possono terminare dopo `until` e approva il resto della proposta rivista, inclusi tentativo iniziale più tre retry. `until` e il limite massimo fermano nuove scadenze, non revocano quelle già pendenti. Dopo quattro tentativi di consegna falliti, la singola occorrenza è definitivamente failed e non viene recuperata dal reconciler; i successivi scatti indipendenti del cron restano validi. L'orizzonte massimo della programmazione è `created_at + CHAT_CRON_MAX_DURATION_DAYS`, default 30 giorni, immutabile negli update; valgono separatamente validazione until e ultima data implicita delle ripetizioni. I pending possono drenare oltre l'orizzonte con il medesimo budget di retry, mantenendo la protezione finché rilevanti. Prevista anche ricorrenza giornaliera con ora e timezone IANA.
- **Resolution:** Checkpoint Phase 1 2026-10-13T17:09:47Z. Implementazione da verificare con clock controllabili, concorrenza/race, retry e ack persi, nuove chat idempotenti, protezione/purge, schemi ATP e UI; nessuna promessa exactly-once dell'esecuzione LLM o replay SSE durevole completo.

## Closure evidence

### Final outcome

Implementati e verificati cron nativo, schedulazione Laravel durevole, invio nel turno corrente o in chat nuove, retry e late pending, gestione manuale, protezione contesto/deletion, limite di durata e frontend filtrabile. Il codice è sul topic branch `feature/chat-cron-scheduling-20261013`; solo il commit interno della race Go è presente, nessuna pubblicazione. Migration applicativa ancora Pending; chiave di servizio e agenti non abilitati automaticamente.

### Quality and security evidence

- Core package `/tmp/envai-cron-review-core-r1`, manifest `49d683e0ccce656af5fe084ec49ace8e351288afd8c292964ff09ca6fa9c5bb5`: quality e security PASS.
- Package finale `/tmp/envai-cron-review-final-r1`, manifest `72d92112fd4d9e7228a25ac4301b0082792ea28af8e1bc14bafb9e4e35e8c298`: quality e security read-only PASS; baseline e current hash verificati, zero drift.
- Evidenza leader: `/tmp/envai-cron-final-make-test.log`, `/tmp/envai-cron-final-go-clean.log`, `/tmp/envai-cron-final-lint-clean.log`, `/tmp/envai-cron-final-pint.log`, `/tmp/envai-cron-final-php-coverage.log`, `/tmp/envai-cron-final-go.cover`, `/tmp/envai-cron-final-ui-coverage.md`, `/tmp/envai-cron-final-edge.log`, `/tmp/envai-cron-final-doc-examples.log`.
- Nessun nuovo skip, nessun test rimosso o indebolito. Configurazione, documentazione e schemi non eseguibili: coverage N/A, verificati dai test applicativi/strutturali e di integrazione. Le cinque nuove assertion shell edge sono state eseguite tutte.
- Limitazioni operative: replay residente/gateway singolo, crash LLM non exactly-once, list nativo non paginato e nessun live provider. Solo warning preesistente sul cache vendor Pest; non blocca le assertion o la generazione clover.

### Operation record

`substrate/traces/operations/2026-10-14-chat-cron-wakeups.md` riassume modifica, limiti, gate e attivazione separata senza duplicare questo ledger.
