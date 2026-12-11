---
document_type: mycelium-research
status: completed
created_at: 2026-10-13
scope: Chiarimento dei requisiti utente sul percorso cron interno di chat, senza implementazione e senza modificare il piano congelato.
baseline_commit: b590e6b8758b53346d4e0356c384585373b1b8ea
local_delta: Solo questo file nuovo; piano congelato, codice, DRC, EXP, .ai-telemetry e ricerche precedenti invariati.
---

# Revisione requisiti dei cron di chat

Questa è una nota di ricerca e chiarimento requisiti, non un nuovo piano di esecuzione. Registra le correzioni che l'utente ha portato alla proposta congelata [cron di chat e risvegli programmati](../plans/2026-10-13-chat-cron-wakeups.md), le prove lette direttamente e le raccomandazioni riviste, che restano non approvate. Non avvia implementazione, migration, servizi, test o commit e non registra alcun execution ledger.

## Scope

- Obiettivo: chiarire requisiti e confine della revisione per il percorso cron interno alle chat. Il piano congelato `substrate/traces/plans/2026-10-13-chat-cron-wakeups.md` è intenzionalmente non avviato e resta byte per byte invariato, in attesa di approvazione.
- Metodo: quattro domini coperti da locator e analyzer più un pattern-finder indipendente. Il leader ha riconfermato le letture chiave sui sorgenti, e i percorsi e le righe citati qui sotto sono quelli esatti letti.
- Baseline: HEAD `b590e6b8758b53346d4e0356c384585373b1b8ea`, sincronizzato con `alpha`. `.ai-telemetry/` e le ricerche precedenti restano non toccati.
- Esclusioni: nessuna modifica a codice, DRC, EXP, piano o ricerca precedente; nessuna esecuzione di test o servizi; nessuna affermazione che il runtime cron esista o sia approvato.

## Requisiti utente

Confermati dall'utente durante la revisione, non default del leader:

- Consegna `same_chat`: se il turno è attivo il messaggio entra subito nella conversazione esistente, altrimenti apre un turno; nessun rinvio per busy.
- Modalità `new_chat`: ogni occorrenza crea una chat nuova nello stesso workspace di origine.
- Più cron con la stessa chat di origine producono messaggi distinti e simultanei, senza accorpamento.
- Dopo 3 retry la consegna fallisce e non viene mai più ritentata.
- Servono endpoint manuali di lettura, aggiornamento e cancellazione dei cron.
- Un cron attivo preserva il contesto della chat sorgente e blocca la cancellazione della chat sorgente.
- La durata massima in giorni è configurata da env, default 30, e valida sia `until` sia la data finale implicata dalla ripetizione.

## Riscontri verificati

Letture dirette del leader, confrontate con i risultati dei subagent; i percorsi sono quelli esatti.

- `apps/execution-plane/internal/chat/chat.go:159-248`: `StartTurn` è single-turn; con un turno attivo risponde `ErrTurnInProgress`, non accoda; la history viene copiata nel `CompletionRequest`.
- `apps/execution-plane/internal/chat/chat.go:508-527`: `SteerTurn` registra solo `turn.steered`, non modifica la history e non consegna nulla a metà turno.
- `apps/execution-plane/internal/orchestrator/runtime.go:440-456`: l'unico consumatore di `st.inject` è il loop di background, vincolato a `bg.expected()`; non esiste un percorso di iniezione generico.
- `apps/execution-plane/internal/orchestrator/runtime.go:404`: `st.history` è una copia di `req.Messages`, quindi aggiornare solo `c.history` non raggiunge il turno in esecuzione.
- `apps/execution-plane/internal/orchestrator/loop.go:94-103`: la lista dei tool root è hardcoded (delegate, set chat title, client tool); un tool nativo `cron` va aggiunto e controllato anche in dispatch.
- `apps/execution-plane/internal/orchestrator/lifecycle.go:259-372`: `finalizeOnce` chiude ammissione ed emissione sotto `emitMu`/`mu`; dopo `closed` non passa altra emissione e il terminale esce da `emitTerminalLocked`.
- `apps/control-plane/routes/api.php:78-102`: chat e workspace non hanno route `DELETE`. `ChatPolicy::delete` esiste in `apps/control-plane/app/Policies/ChatPolicy.php` ma nessuna request o route lo invoca: non va ripetuto il falso "manca ChatPolicy".
- `apps/control-plane/app/Actions/v1/Chat/StoreChatAction.php:19-33`: la creazione salva sempre una nuova chat, con `team_id` e owner.
- `apps/control-plane/app/Models/Chat.php:14-45` e `apps/control-plane/app/Models/Concerns/HasPrefixedUlid.php`: l'id `cht_<ulid>` è generato dal trait; `team_id` è l'unico fillable.
- `apps/control-plane/app/Http/Requests/v1/Chat/StoreChatRequest.php:32`: `team_id` obbligatorio e scoped all'owner.
- `apps/control-plane/app/Jobs/PruneChatContexts.php:23-35`: legge a chunk poi cancella solo per chiave, senza ricontrollo; una riga aggiornata nel mezzo può cadere nella race.
- `apps/control-plane/config/envai.php:47-49`: retention contesti 14 giorni. `apps/control-plane/config/app.php:68`: timezone UTC.
- `.github/CONTRIBUTING.md:63-68`: solo i secret stanno nel dotenv; i non secret stanno in configurazione versionata e in Compose con `environment` esplicito.
- `apps/control-plane/config/queue.php:43`: `retry_after` 90 secondi. `apps/control-plane/app/Services/ModelCatalog/OpenRouterModelCatalogClient.php:154-186`: `max_attempts` conta i tentativi totali, non i retry letterali, quindi il nome della policy cron non deve confondere i due conteggi.
- Le DRC annidate `apps/control-plane/substrate/directives/orchestration/DRC-envai-aaas-team-orchestration.md:41-43,97,107` parlano di iniezione che apre un nuovo turno, mentre il runtime resta nello stesso turno: testo stale da allineare o da rendere esplicito.
- Le EXP `EXP-one-chat-one-history-many-turns.md` e `EXP-every-chat-is-bound-to-a-team.md` fissano una chat, una history, molti turni e team obbligatorio senza default di piattaforma; l'utente estende solo il percorso cron interno.

## Raccomandazioni riviste

Non approvate dall'utente: sono la revisione proposta del design congelato. Se approvate, sostituiscono i punti corrispondenti della v1.

### Esposizione e consegna

- Tool nativo server, abilitato agli agenti quando `tools_enabled` lo include; non congelare il vincolo root-only precedente, perché i permessi derivati restano il filtro per l'uso dai child.
- Destinazione `same_chat` sempre il root che riceve il prompt, mai un child effimero rianimato.
- Nomi modalità `same_chat` e `new_chat`, scelti in modo coerente ovunque.
- Nessun override arbitrario di modello, workspace o utente dagli argomenti del tool.
- Inbox attiva con messaggi tipizzati per occurrence id, prompt e origine; ammissione e terminale linearizzati; accettazione ed evento subito nel turno attivo, senza attendere la terminazione; ordine garantito dal seq del server, nessun prompt accettato perso o accorpato; il loop root drena l'inbox prima di chiusura e confine del provider; la copia `st.history` va aggiornata, non solo `c.history`; mirror di persistenza una volta sola.
- Il messaggio umano pubblico resta 409 e non esiste un alias `steer` per il percorso cron.
- Una richiesta LLM già in volo non è modificabile: il prossimo punto sicuro la consuma nello stesso turno; è un limite tecnico, non un rinvio a turno finito.
- Un modello o provider fallito o cancellato dopo l'ammissione non è un retry di consegna; gli stati admitted, consumed e completion restano espliciti, con il caveat at-most-once in caso di crash.
- Più cron simultanei non richiedono un'unicità "un solo cron attivo"; se l'inbox è piena si fallisce in modo esplicito e transitorio prima dell'accettazione, con retry bounded, mai drop silenzioso.

### Nuova chat

- Workspace di origine fisso; `team_id` ereditato esplicitamente dalla chat di origine, nessun default di piattaforma; history vuota, non un fork.
- Un solo `destination_chat_id` persistito per occorrenza e creato atomicamente sotto lock della riga di ledger insieme alla chat, così il retry riusa la chat e non ne crea una seconda.

### API manuale e cancellazione

- API utente workspace-scoped: `GET /api/v1/workspaces/{workspace_id}/crons`, `GET /.../crons/{cron_id}`, `PATCH /.../crons/{cron_id}`, `DELETE /.../crons/{cron_id}`, con filtro opzionale `origin_chat_id`. Il CRUD manuale può elencare anche le destinazioni new_chat; origine, workspace e owner restano immutabili nell'update.
- `DELETE` cancella atomicamente avvii futuri e job pendenti non accettati; non annulla un turno già in corso, che resta alla cancel API esistente.
- Non inventare endpoint standalone `DELETE` di chat o workspace, oggi assenti. La protezione della sorgente va nel dominio e nel DB, con lock o RESTRICT sui riferimenti attivi, ricontrollo condizionale nel prune e valutazione di righe di guardia se serve; niente CASCADE puro e niente sola policy. La guardia si rilascia quando non ci sono schedule attive né consegne pendenti rilevanti, e non tiene in ostaggio per 30 giorni ogni chat generata se non ha altri cron attivi.

### Evento e ledger

- Evento `chat.cron.wakeup` per ogni occorrenza accettata: `agent:null`, `cron_id`, `occurrence_id`, envelope reale di chat e turno, `dispatch.mode` `turn_started` o `turn_injected`, prompt, orari due e delivered, target mode; emesso una volta.
- `turn.started` porta `source=cron` solo quando crea un nuovo turno; l'iniezione non emette un secondo `turn.started`, non resetta la UI e non produce una bolla umana sintetica.
- Il prompt resta fuori da trace, completions e log.
- Resta il modello service-to-service con scritture CRUD e ledger su Laravel e comandi HTTP da Go, senza nuovi grant SQL; auth con origini fisse, binding di body, controlli di replay e privilegi minimi per tenant.
- Snapshot immutabile di prompt e impostazioni per occorrenza, per evitare che un update manuale cambi i retry in volo. Duplicare contenuto solo se lo storage richiesto è approvato e con TTL bounded; non affermare che un ledger metadata-only conservi il vecchio prompt senza snapshot o versioning.

### Limiti e durata

- Il ciclo di vita conta le occorrenze di schedule, incluse le consegne fallite, non i successi del provider: il bound di `repeat_count` regge, un singolo fallimento non spegne la schedule e il contatore consumato non viene resettato; nessuna resurrezione oltre l'orizzonte massimo.
- `CHAT_CRON_MAX_DURATION_DAYS` intero positivo, default 30, chiave `envai.crons.max_duration_days` letta solo da config; Compose espliciti per control-plane, scheduler e worker con default 30, niente dotenv non secret.
- `max_until` immutabile ancorato a `created_at + durationDays`, non a `start_at` né al momento dell'update; `until <= max_until` e primo fire o `start_at <= max_until`; con intervallo fisso `last_fire = start_at + (repeat_count - 1) * interval`, validato separatamente anche se `until` è prima; default primo fire `created + interval`, quindi `count * interval`.
- Un update non può resettare l'ancora né estendere l'hard cap già memorizzato.
- Per "tutte le mattine" meglio una modalità calendario `daily_at` HH:mm più timezone IANA come alternativa all'intervallo: mantiene le 08:00 locali attraverso il DST, senza assumere che 24 ore siano il giorno locale successivo; la modalità a data calcola l'ultima ricorrenza reale con timezone, senza mesi approssimati.
- Conversione verificata con convert_units: 30 giorni sono 43.200 minuti; con primo fire di default a +1 minuto, `repeat_count` 43.200 resta dentro i 30 giorni, 43.201 è fuori.

## Decisione aperta

- La clausola esatta dell'utente è: se una consegna pendente non parte prima di `until`, dopo 3 retry fallisce. L'utente non ha ancora scelto in modo non ambiguo se una consegna pendente possa partire dopo `until`.
- Questa è l'unica domanda da porre adesso. La v1 congelata aveva un cutoff stretto; non va tenuto in silenzio, va esplicitamente sciolto o confermato.
- La decisione distingue due cose: `until` che ferma nuovi slot (chiaro) e la policy di scadenza delle consegne pendenti (aperta). Aperto anche se il massimo assoluto di 30 giorni sia solo orizzonte di schedule o valga anche da deadline di drain.
- Finché non chiarisce, nessuna policy di late delivery è eseguibile.
- Assunzione del leader, non approvata: "3 retry" letterali significano un tentativo iniziale più 3 retry (fino a 4 tentativi). L'interpretazione alternativa di 3 tentativi totali non è stata scelta e non va trattata come approvata.

## Mappa di verifica e test

Da mappare quando una baseline rivista sarà approvata; qui non si eseguono test.

- Race tra finalizzazione e inbox: nessun messaggio accettato perso.
- Cron concorrente e start umano: il pubblico resta 409 e il cron entra nel turno attivo.
- Richiesta provider in volo: l'iniezione è consumata al prossimo punto sicuro nello stesso turno, prima del terminale; una finalizzazione concorrente non può ignorare un messaggio accettato.
- Limiti con clock controllato: update monotono, start ritardato, count, `until` e DST.
- Pendenti, secondo l'assunzione iniziale più 3 retry: al massimo 4 tentativi totali, quarto retry vietato; il conteggio è per consegna, non per sotto-richieste HTTP o redelivery di coda.
- Nuova chat: rollback della transazione, riuso della destinazione su retry, ack perso.
- Protezione della sorgente con race su cascade e ricontrollo del prune; contesto preservato.
- `PATCH` manuale solo su slot futuri, pendenti immutabili; `DELETE` che mette la fence ai job in coda.
- Eventi: percorso normale contro iniezione, nuova chat, nessun duplicato in UI, escaping.
- Service-to-service: privilegi per tenant, prompt persistiti e costo nelle completion normali, senza tetto monetario.
- Test e coverage di questa ricerca: N/A, è documentazione e ispezione strutturale.

## Prossimo passo

- Attendere la risposta sulla consegna pendente dopo `until` e la conferma o correzione dell'interpretazione dei 3 retry.
- Poi creare una nuova baseline di piano con criteri approvati, senza sovrascrivere la proposta congelata `2026-10-13-chat-cron-wakeups.md`, che resta pronta ma non approvata e mai avviata.
- Nessuna implementazione, migration o commit prima di quella risposta.
