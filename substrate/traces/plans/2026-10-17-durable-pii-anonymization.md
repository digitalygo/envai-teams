---
document_type: mycelium-plan
plan_id: 2026-10-17-durable-pii-anonymization
status: completed
created_at: 2026-10-17
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-17T23:15:00+02:00
last_updated_at: 2026-10-18
---

# Anonimizzazione opt-in con dizionario durevole

## Current execution snapshot

- **Status:** Completed.
- **Baseline identity:** `2026-10-17-durable-pii-anonymization`, versione 1.
- **Execution baseline:** Teams `b68653eff78ca81bfdb88d85cc2edd017b711be0`, branch `feature/pii-anonymization`; Envai PII `a3fe33946a3cc60b2eebd5eae68f7ec371de9e8e`, branch `feature/teams-pii-integration`, con modifiche preesistenti preservate nel baseline esterno.
- **Active phase:** Tutte le fasi completate.
- **Last verified checkpoint:** Quality e security r3 PASS, continuità dello snapshot e pulizia verificate.
- **Last successful checks:** Suite Go completa con race detector e PostgreSQL/Redis reali; test HTTP Go-Python reale con detector sintetico; PHP 2911 pass e 12 skip media Redis preesistenti; 54 delta/contract test PHP; Python PII 458 pass, statici repository 254 pass, debug UI 158 pass; vet, build e Pint pass. Coverage linee delta: Go 89.31%, PHP 99.11%, Python 100%.
- **Open blockers:** None. I finding quality r2 sono corretti e quality e security r3 restituiscono PASS.
- **Required approvals and gates:** L'utente autorizza nuovo branch da alpha, modifiche ai due repository e dizionario cifrato recuperabile dopo crash. Migrazioni single-writer Laravel; test del delta con coverage almeno 80%; quality gate e security review obbligatori per le slice applicative.
- **Next action:** Consegna all'utente. Attivazione e pubblicazione restano operazioni separate, non eseguite.

## Planner baseline

### Problem statement

Il chiamante deve poter impostare `anonymize`, booleano rigoroso disattivato per default, e fornire `dictionary`. Nel turno protetto tutto ciò che raggiunge i modelli, compresi prompt, allegati, storico, wiki, tool, titolo e compaction, passa prima dal servizio PII. I delta viaggiano via ATP prima dei contenuti dipendenti e cumulativamente nel terminale. Il dizionario deve sopravvivere a crash del gateway senza entrare in contesto agente, log, trace, completion o journal metadata-only.

### Research and evidence

- Quattro locator e analisi indipendenti per direttive, aspettative, tracce e codice. Le direttive pertinenti sono sotto `apps/control-plane/substrate/`, non sotto la root `substrate/`.
- `alpha` contiene già intake JSON con `message` e `attachment_ids`, conversione OCR e snapshot idempotenti `chat_message_inputs`. Si riusa questo intake; non si aggiunge multipart alla chat.
- Il gateway ignora attualmente campi sconosciuti; il default senza flag non deve acquisire dipendenze PII.
- La stessa istanza provider serve chat concorrenti. La policy deve viaggiare nel contesto del turno, non mutare il provider condiviso.
- Il terminale live e quello persistito usano oggi lo stesso payload. L'arricchimento con mapping deve avvenire soltanto dopo la persistenza metadata-only, o su una copia esplicitamente separata.
- Il fork PII accetta seed ridotti e può emettere delta non riutilizzabili. L'identità categoria più originale può inoltre generare due token per lo stesso originale normalizzato, poi rifiutati dal parser del seed.
- Il raw Mistral OCR è esplicitamente consentito. La protezione viene applicata al testo estratto e ai successivi input dei modelli nel turno protetto; non promette anonimizzazione retroattiva di upload o attività indipendenti già svolte.
- La [ricerca iniziale](../research/2026-10-17-envai-pii-opt-in-integration.md) resta evidenza storica: le conclusioni client-only e nessuna tabella sono superate dall'approvazione esplicita della persistenza.
- Il baseline del fork, inclusi file non tracciati, è copiato in `/tmp/envai-pii-integration-20261017/pii-baseline`; confrontare la nuova slice con questo stato, non con il solo HEAD.

### Hypotheses, decisions, and rationale

- Una mappa cifrata per chat e una mappa delta cifrata per turno sono sufficienti. Evitare un registro di occorrenze per singola PII e nuove dipendenze quando standard library e pgx bastano.
- Tabelle previste: `pii_dictionary_scopes` e `pii_dictionary_turns`. Entrambe portano user, workspace e chat; revisioni, envelope cifrato, scadenza e timestamp. Lo scope ha `chat_id` primario; il turno ha `turn_id` primario, token e fence del claim. Le righe di turno possono aggiornarsi durante il claim attivo; dopo il terminale il journal impedisce nuove scritture.
- Colonne comuni concordate per i writer: `user_id`, `workspace_id`, `chat_id`, `revision`, `envelope`, `expires_at`, `created_at`, `updated_at`; scope PK `chat_id`; turno PK `turn_id` più `claim_token`, `claim_fence`. ID stringa coerenti col repository. FK e cleanup in Laravel.
- AES-256-GCM standard, nonce casuale, AAD che lega tipo di record, user/workspace/chat, turno quando presente e revisione. KEK dedicata `PII_DICTIONARY_KEK`, mai keyring media Redis. Una versione dell'envelope e identificazione della chiave consentono fail-closed e rotazione documentata. Nessun originale, dizionario o fingerprint non necessario nelle tabelle metadata-only.
- Persistenza sincrona e atomica di scope e delta prima dell'emissione o dell'uso del testo protetto, con verifica del claim/fence e CAS. Retention configurabile inizialmente coerente con i 14 giorni del contesto; pruning soltanto Laravel.
- Il seed della richiesta è un overlay validato sul dizionario server della chat. Nessun rebind e nessun alias conflittuale. Il seed effettivo è server più overlay; il delta del turno contiene soltanto allocazioni successive, non riecheggia il seed. Il recupero autenticato può restituire lo stato completo o il delta dello specifico turno.
- Una fase iniziale prepara i dati prima di qualunque inferenza e prima di `turn.started.input`. Per consentire claim fencing e cancellazione, l'admission può precedere l'analisi, ma non deve pubblicare originali o avviare provider nel frattempo. Nessuna chiamata PII tenendo il mutex globale della chat.
- Un controllo finale delle richieste provider copre parent, child, titolo, compaction e i helper wiki invocati nel contesto del turno. Deep copy dei payload, ruoli e identificatori operativi preservati, valori testuali protetti. Non ripristinare originali per i modelli né per tool esterni implicitamente. Risoluzione locale limitata ai riferimenti operativi necessari ai tool filesystem/wiki, con autorizzazioni invariate.
- `anonymize` assente o falso non istanzia stato PII, non chiama il servizio e non richiede la KEK. Un dizionario non vuoto senza opt-in viene rifiutato per evitare ambiguità.
- L'identità della richiesta idempotente comprende booleano e seed canonico, mantenendo compatibilità degli hash per richieste legacy senza PII. Retry con payload diverso confligge.
- Nuova capability e schemi ATP additivi, senza alterare `events-v2.json`. Un endpoint autenticato Go per il recupero del dizionario evita di affidare la durabilità al replay SSE in RAM. Default e wire ordinari invariati.
- Fork copia e ricifra lo scope nel contesto di destinazione autorizzato; restore e riferimenti a token sconosciuti devono fallire in modo esplicito, senza riassegnare token precedenti.
- Il servizio PII resta stateless. Capacità HTTP maggiori bounded, hard ceiling e stessa policy sul seed finale; identità normalizzata unica e prima assegnazione preservata anche se il detector cambia categoria. Nessun troncamento. Le soglie iniziali sono proposte da verificare, non benchmark già ottenuti.
- Il nuovo store richiede una stretta eccezione nominata alle direttive che dichiarano il contesto unico content store. Tutti gli altri vincoli metadata-only e il keyring media restano invariati.

### Planned phases

#### Phase 1: persistenza e nucleo PII

- **Objective:** Schema durevole, client PII sicuro e stato coordinato cifrato.
- **Planner predictions:** Nuove migration e pruning PHP; idempotenza `MessagePreparation`; nuovo package Go `internal/pii`; capacità e round trip nel fork Python. Le migrazioni hanno un solo writer nel checkout principale. Un race a due candidati isolati può confrontare il nucleo Go senza migrazioni nei worktree.
- **Proposed steps:** Preparare fixture Podman isolate; delegare schema PHP; delegare capacità Python e test; implementare client/sessione/store Go; scegliere solo un candidato verificato e integrare i file senza includere cambi preesistenti.
- **Predicted verification:** Test standard library/Python esistenti e nuovi, inclusi Unicode, categorie e limiti; unit test Go di HTTP bounded, cancellazione, merge, GCM/AAD, concorrenza, fault injection e round trip. Test PostgreSQL dopo migration Laravel nel solo ambiente isolato. Coverage del delta almeno 80%.
- **Completion criterion:** Sorgente ispezionato, test indipendenti e quality/security pass della slice, senza PII in metadata o log.

#### Phase 2: pipeline di turno e recovery

- **Objective:** Applicare opt-in a tutte le inferenze e restituire delta live e recuperabili.
- **Planner predictions:** Gateway, chat, orchestrator, decisions/wiki e allegati Go; adapter del provider; lifecycle e recovery terminali, fork/restore; nessun nuovo lifecycle pubblico oltre a chat e turno.
- **Proposed steps:** Admission con policy immutabile; preflight prima degli agenti; propagazione del contesto; confine finale provider; delta dopo commit e prima dei contenuti; arricchimento live separato dal journal; GET autenticata di recovery.
- **Predicted verification:** Provider fake catturano i payload effettivi. Defaultfalse zero chiamate PII; flag invalido; nessun modello in caso di errore iniziale; titolo/fallback/compaction/child/wiki/toolresult; cancellazione e lease; recupero con nuovo processo/store; ciphertext e scope; client-tool signatures; fork/restore; suite upstream Go e PHP, race detector.
- **Completion criterion:** Test dimostrano copertura di tutti i percorsi model-bound e recupero del mapping dopo perdita della RAM, con gate applicativi pass.

#### Phase 3: contratti, configurazione e documentazione

- **Objective:** Esporre e documentare il contratto verificato e l'operatività sicura.
- **Planner predictions:** OpenAPI canonico e copia docs, eventi e fixture, capability, configurazione Compose, segreti template, DRC mirate e runbook grants/backup/retention/rollout. Nessuna modifica a deploy o token del trial VPN.
- **Proposed steps:** Sincronizzare schemi e runtime; aggiungere esempi; documentare KEK dedicata, rotazione e backup, fail-closed, limiti, recupero e ordering migration/grants; aggiornare soltanto le direttive pertinenti.
- **Predicted verification:** Contratti Go/PHP/Python, uguaglianza copie OpenAPI, Compose render, lint, link relativi, nessun nuovo commento nel codice, coverage del delta e snapshot congelato per quality e security review.
- **Completion criterion:** Contratto e implementazione coincidono, review pass, risorse di test rimosse e servizi precedenti invariati.

## Execution ledger

### Ledger rules

Soltanto l'orchestratore aggiorna snapshot e checkpoint. Il baseline sopra resta immutabile. Non considerare claim dei subagent prova di superamento dei test. Conservare evidenze esterne senza segreti, distinguendo verifiche indipendenti e limitazioni.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-17T23:15:00+02:00: baseline e autorizzazioni

- **Event:** Inizio dell'implementazione con nuovo requisito di persistenza approvato.
- **Planner prediction:** Scope e sicurezza descritti nel baseline.
- **Subagent claims:** Locator e analyzer individuano intake alpha, confini provider, chiavi e persistenza, conflitto seed/delta e direttive da specializzare.
- **Orchestrator finding:** Non adottare suggerimenti che mettono ciphertext nel journal, riusano il keyring media volatile o cambiano arbitrariamente il formato `[LABEL_N]`. I worker wiki indipendenti non ereditano un flag di una chat futura; il contesto del turno deve invece proteggere anche i propri helper wiki.
- **Independently verified facts:** Branch Teams esattamente `origin/alpha` dopo fetch; fork contiene tutti i commit remoti ed è avanti di due commit; source dirty del fork copiato e verificato per hash, senza stash/reset. Topic branch creati. Chezmoï sincronizzato con exit 0 nella preparazione della stessa attività. Podman VPN PII invariato e healthy.
- **Decision and impact:** L'utente conferma esplicitamente lavoro sui due repository. Il vecchio blocker di autorizzazione nei record di stato è superato. Nessun push o deploy autorizzato.
- **Next action:** Avviare i workpackage indipendenti e la verifica isolata.

#### Checkpoint 2026-10-18T00:35:00+02:00: foundation verificata, gate bloccante

- **Event:** Foundation implementata e verificata, ma non ancora accettata dal quality gate.
- **Planner prediction:** Phase 1, migrazioni Laravel, nucleo Go e capacità Python, senza wiring degli agenti fino alla slice seguente.
- **Subagent claims:** Schema e pruning PHP, package Go `internal/pii`, capacità HTTP Python fino a 10000 voci per default e identità normalizzata a prima assegnazione. Nessun deploy o modifica ai servizi VPN.
- **Orchestrator finding:** Corrette due lacune prima del gate: observer ATP con errore propagato senza restituzione del testo e recovery serializzato con Save e verifica dell'owner corrente. Le direttive ricevono soltanto un'eccezione nominata per le due tabelle cifrate. L'adapter di verifica isolato richiedeva preservazione degli override del checkout e un overlay cache Pest; entrambi corretti senza modifiche applicative.
- **Independently verified facts:** Test Go `-race -count=1` con PostgreSQL reale PASS, vet PASS, coverage 86.6% statement; 45 test PHP e 307 assertion PASS, Clover fresco con `MessagePreparation` 86/90 linee, request 38/38 e pruner 20/20; il launcher Laravel stampa ancora un warning di riepilogo Xdebug ma il Clover è stato prodotto nel run e validato. Suite Python completa e con trace 458/458 PASS, 65/77 linee di statement modificate coperte (84.42%, stima conservativa che considera non coperte costanti importate prima del tracing). Manifest foundation Teams SHA256 `bd84fc4c06b92fdbb60f9d9023812b733487fab9534f7a75cafb772a39800b56`, PII `5fa8061f2290e4535edee670d6c6cda2519c5480f566c3af8721bb936d0cb972`, pacchetto esterno `/tmp/envai-pii-integration-20261017/phase1-review`.
- **Decision and impact:** Security specialist PASS. Quality gate FAIL con finding esatti: `dictionary.go:296` salta il controllo di preservazione dei token già noti, accettando input `[EMAIL_1]` trasformato in `Alice`; `store.go:372` considera vuota una destinazione fork priva di scope ma con righe `pii_dictionary_turns` orfane. Correggere entrambi, aggiungendo regressioni, senza avanzare il quality cursor. Nessun cambio ai requisiti concordati.
- **Next action:** Delegare le sole correzioni e ripetere il gate sulla stessa slice più le correzioni.

#### Checkpoint 2026-10-18T00:50:00+02:00: foundation accettata

- **Event:** Phase 1 completata dopo correzioni e verifica indipendente.
- **Planner prediction:** Schema e persistenza cifrata precedono il wiring del turno.
- **Subagent claims:** Applicate soltanto le due correzioni richieste dal quality gate, con nuove regressioni.
- **Orchestrator finding:** Il nucleo ora rifiuta la perdita di placeholder noti e il fork verso stato turno orfano. Nessun requisito allentato, nessun test eliminato o saltato per rendere verde la suite. Telemetria Go generata durante una verifica è stata rimossa; il binario non tracciato preesistente mantiene esattamente l'hash iniziale.
- **Independently verified facts:** Rerun root Makefile Go con `-race`, PostgreSQL reale e coverage PASS (86.8% statement), vet PASS. Fonte PHP e Python invariata rispetto alle rispettive verifiche precedenti. Manifest r2 Teams SHA256 `812a0e1553cffa97d3daf033ac7f422bce1d1b339e1656ef0a6634312b215289`, PII invariato `5fa8061f2290e4535edee670d6c6cda2519c5480f566c3af8721bb936d0cb972`; quality gate r2 PASS e security review r2 PASS, senza drift dei 39 file congelati.
- **Decision and impact:** Avanzare il quality cursor alla foundation verificata. Nessuna esposizione pubblica dell'opt-in è ancora dichiarata completa. Per la slice di runtime, ad alta variabilità architetturale, usare due candidati isolati; nessuna migration o prova contro DB condivisi nei worktree del race.
- **Next action:** Selezionare solo un candidato verificato per correttezza, convenzioni e semplicità; poi test di integrazione e contratti sul vincitore.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-18T01:00:00+02:00: workpackage runtime e race isolato

- **Event:** Foundation salvata in `48999ec14599726857b236887446785e643d15c7`; due candidati partono dallo stesso commit.
- **Planner prediction:** Phase 2, integrazione prima degli agenti, ATP e recovery con coperture negative e concorrenza.
- **Subagent claims:** None per il runtime.
- **Orchestrator finding:** L'admission attuale persiste input prima del runtime; la preparazione protetta deve quindi riordinare il nuovo ramo, senza cambiare il ramo false. Il journal deve contenere soltanto flag e revisioni, non mapping. La firma dei client tool copre gli argomenti emessi e non va invalidata da trasformazioni successive.
- **Independently verified facts:** Commit foundation con 28 file selezionati, nessun file preesistente non tracciato aggiunto; worktree creati soltanto in `/home/lorenzo/Documents/github-digitalygo/envai-pii-core-race-20261017-a` e `-b`, branch `race/pii-runtime-20261017/a` e `/b`. I worktree non devono accedere al database condiviso di verifica o eseguire migrazioni.
- **Decision and impact:** I due candidati ricevono lo stesso workpackage seguente. Il leader verifica entrambi, sceglie per correttezza, convenzioni e semplicità e integra soltanto un risultato. Il source dirty del fork Python e i container VPN restano separati e invariati.
- **Next action:** Delegare la stessa specifica a backend-dev-a e backend-dev-b nei rispettivi worktree.

#### Workpackage runtime condiviso dei candidati

Ownership: codice e test Go sotto `apps/execution-plane/`, schemi e fixture sotto `packages/contracts/` e copia generata `docs/openapi.yaml`. Non modificare PHP, Compose, `.env.example`, guide narrative, DRC, altri repository o il piano. Non fare commit, merge o altri Git write; il leader li gestisce. Nessuna nuova dipendenza, nessun commento nel codice, nessun test eliminato, indebolito o saltato per rendere verde il delta.

Contratto wire concordato:

- Il messaggio ATP v3 conserva `message` e `attachment_ids`; aggiunge `anonymize` booleano rigoroso e `dictionary` oggetto opzionale. Assenza del flag equivale a false; `null`, numeri e stringhe sono 422 `invalid_anonymize`. Seed nullo, array, chiavi duplicate o valori non stringa sono rifiutati; seed non vuoto con false è 422 `invalid_dictionary`.
- Preservare il ramo legacy false, compresi limiti, output e hash. Per il messaggio protetto ammettere body bounded fino a 8 MiB con limite dedicato alla route, non aumentare indiscriminatamente cancel/steer/tool-output/restore. Il resolver interno riceve flag e seed per l'idempotenza e deve confermare il flag; non accettare in chiaro una risposta di un control plane vecchio che ignora l'opzione. Per messaggi senza allegati e senza chiave idempotente può restare il percorso diretto Go; non imporre un nuovo header al ramo false.
- L'ACK protetto conferma `anonymize: true` e `turn_id`; non promette un delta ancora in elaborazione. Nuova capability `pii_anonymization` e nuovo tipo `turn.dictionary.delta` con `turn_id`, `dictionary_delta` e `dictionary_revision`. L'evento iniziale esiste anche con delta vuoto.
- `turn.started` rimane il primo evento, con input e metadati testuali già protetti. Segue immediatamente il delta iniziale, prima di qualsiasi inferenza o evento agente. Le nuove allocazioni successive vengono emesse dopo il commit e prima del contenuto dipendente. L'observer restituisce un errore: il chiamante non riceve testo né chiama il modello se l'emissione del delta fallisce.
- Tutti i terminali live, completed/cancelled/failed, contengono il delta cumulativo del turno e la revisione. Aggiungere soltanto flag/revisioni non sensibili ai terminali metadata-only; arricchire la copia wire dopo la persistenza, senza far entrare mapping o envelope nel journal, nella completion o nello spool. Il percorso RecoverTerminal deve ottenere il delta dallo store dedicato, non inventarlo.
- GET autenticata `/api/v1/atp/v3/chats/{chat_id}/dictionary`: senza `turn_id` restituisce lo stato completo corrente, con `turn_id` il delta dello specifico turno. Scope corrente validato come nelle altre route, `Cache-Control: no-store`, errori stabili senza dati, unknown/foreign senza existence leak, scaduto o corrotto fail-closed. Definire e testare la forma JSON nello schema OpenAPI.
- Sincronizzare eventi, capability, OpenAPI canonico e copia docs, fixture e test di contratto. `events-v2.json` è immutabile. Lo schema durevole `terminal-snapshot.json` può ricevere flag/revisione metadata, mai il dizionario.

Admission e lifecycle:

- Usare il package `internal/pii` già verificato: Service.Begin con claim corrente, Scope user/workspace/chat, seed overlay; Turn.Text/AnonymizeJSON, observer con errore, WithTurn, Snapshot/Delta/Revision, Recover e Fork. Non mutare il provider condiviso per turno.
- La sessione richiede un claim prima della persistenza. Se serve, separare claim/admission dalla preparazione e dall'aggiunta del nuovo input allo storico. Il ramo protetto non pubblica né persiste il nuovo input originale nel contesto agente, non chiama un provider e non genera il titolo prima del preflight. La conservazione raw già autorizzata in upload e `chat_message_inputs` resta invariata.
- Nessuna analisi HTTP sotto il mutex generale della chat. Durante il preprocessing il turno è esclusivo, rifiuta un secondo messaggio con 409 ed è cancellabile; il lease viene rinnovato. Errori e cancel prima della preparazione producono comunque start sicuro senza originali e un solo terminale, senza lasciare la chat busy. Non lasciare che il watcher di finalizzazione emetta un terminale prima dello start durante un preflight lento.
- Propagare esplicitamente lo stato per il turno, perché Chat crea il contesto da Background. Nuovi processi non devono ripetere una chiamata provider ambigua. Retry accettati e recovery possono leggere il mapping persistito senza riattivare gli agenti.
- Il contesto storico reinviato viene preparato, non solo l'ultimo messaggio. Prima di allocare token, validare riferimenti storici contro lo scope autorevole: token di un precedente contesto protetto senza mapping non vanno riassegnati dopo pruning/restore. I token letterali sconosciuti hanno una policy fail-closed esplicita nel ramo applicativo protetto; il motore stateless legacy resta compatibile se possibile.
- Fork copia e ricifra lo scope autorizzato prima di rendere utilizzabile il contesto di destinazione; non rompe i fork ordinari senza stato PII. Restore valida i riferimenti protetti, senza importare un mapping arbitrario o fare deanonymization.

Confine dei modelli:

- Intercettare tutte le chiamate Chat e ChatStream del runtime, inclusi parent, subagent foreground/background, titolo/fallback e compaction. Conservare il comportamento streaming/nonstreaming dell'inner provider, fare deep copy e non alterare dati di altre chat o configurazioni condivise.
- Proteggere anche il provider decisions dei helper wiki invocati con lo stesso contesto; la sola wrapper sul filesystem legacy non basta. Worker wiki indipendenti senza opt-in rimangono fuori dal flag della richiesta futura.
- Coprire system prompt e configurazione agenti, descrizioni/tool schema liberi, storico di tool calls, risultati, nomi e percorsi testuali di file e wiki e input sintetici. Identificatori di protocollo, ruoli e chiavi strutturali effettivamente necessarie restano stabili. Non lasciare PII in chiavi di oggetti dati arbitrari o numeri di vecchi argomenti tool: analizzare o rifiutare fail-closed i valori/nomi dati che non si possono rappresentare protetti; usare parsing JSON senza perdita dei numeri. Non rinominare indiscriminatamente parole chiave JSON Schema.
- Niente mapping o originali nel contesto del team. Niente deanonymization automatica in risposte, titoli o argomenti di client/external tool. I client tool continuano a firmare esattamente gli argomenti mascherati emessi. La risoluzione locale dei placeholder è ammessa solo per lookup interni autorizzati di riferimenti filesystem/wiki e selezione di subagent, prima dei normali controlli di permesso; mai per inviare originali a un provider o a Exa.
- Rifiutare contenuti binari/data URI non protetti prima del provider. Riutilizzare i derivati testuali degli allegati e l'OCR Mistral esistente. Input oltre i limiti documentati falliscono esplicitamente, senza troncamento silenzioso o fallback raw.
- Errori di privacy non devono essere assorbiti dai fallback di titolo o compaction o convertiti in tool result che faccia proseguire il modello con il contenuto originale.

Configurazione Go prevista, da rendere coerente con i runbook finali: `PII_API_URL`, segreto `PII_API_TOKEN`, segreto `PII_DICTIONARY_KEK`, key ID non segreto `PII_DICTIONARY_KEY_ID` default `v1`, eventuale keyring precedente segreto `PII_DICTIONARY_PREVIOUS_KEYS`, retention `PII_DICTIONARY_RETENTION_DAYS` default 14 e timeout bounded del servizio. Nessuna dipendenza per richieste false quando la configurazione è assente. Se configurata male, soltanto l'opt-in fallisce con errore sicuro prima dei modelli. Non avviare o modificare il servizio VPN reale.

Verifica dei candidati: solo root Makefile, `ENVAI_VERIFY_REPO` deve puntare al worktree corrente, `COMPOSE=/tmp/envai-pii-integration-20261017/verification/compose-wrapper`. Non usare Go host, non scrivere telemetria o binari fuori dall'ownership. Disabilitare `TEST_DATABASE_URL` e `TEST_REDIS_ADDR`: nessun accesso al DB condiviso e nessuna migration nei worktree del race. Le prove dipendenti dalla migration saranno eseguite sul vincitore nel checkout principale. Usare fake HTTP e store in memoria per il race. Eseguire gofmt, vet, build e suite Go normali con race detector. Dichiarare gli eventuali test di contratto bloccati da documentazione narrativa non ancora aggiornata invece di indebolirli. Aggiungere test che catturano i payload effettivi di provider e decisions, non soltanto contatori di chiamate PII; coprire default false, tipi, preflight failure, cancel, storico, titolo/fallback/compaction, child, wiki/helper, numeri e chiavi JSON sensibili, firme client tool, terminali mapping-free persistiti e recovery autenticata. Coverage del delta eseguibile almeno 80%, mirando a 100%. Il report del candidato deve elencare file effettivi, API esportate, comandi eseguiti e limiti, senza avanzare il piano o dichiarare completa l'intera feature.

#### Checkpoint 2026-10-18T02:00:00+02:00: confronto dei candidati verificati

- **Event:** Entrambi i candidati superano la verifica deterministica indipendente; nessuno è ancora accettato semanticamente.
- **Planner prediction:** Confrontare soltanto candidati con test, build e vet verificati, privilegiando correttezza prima di convenzioni e semplicità.
- **Subagent claims:** A riferisce circa 85.5% e B 88.0% degli statement modificati coperti in modalità hermetic, senza test migration-dependent nei worktree.
- **Orchestrator finding:** Lettura diretta di preflight e provider in entrambi, più analisi incrociata, identifica in A assenza di metadata privacy nel terminale recuperato da claim scaduto e filtro JSON Schema non strutturale. B conserva metadata privacy nel journal e recupera il delta, ma rinomina chiavi di schema senza invertire il dispatch, non risolve il tipo subagent mascherato e riprocessa argomenti dei client tool dopo la firma. Entrambi validano lo storico sequenzialmente: un'allocazione precedente può legittimare un token storico orfano successivo. La protezione di output/eventi aggiunta da B eccede il requisito principale di protezione prima dei modelli e richiede attenzione alle firme, senza allentare il confine degli input.
- **Independently verified facts:** Per ciascun worktree il leader esegue root Makefile `test-go` con `-race -count=1 -timeout=240s -coverprofile`, poi `go vet ./...`, `go build ./...` e `git diff --check`: tutti PASS. Log e profili distinti in `/tmp/envai-pii-integration-20261017/race-{a,b}-independent.log` e `verification/artifacts/runtime-race-{a,b}.cover`. `TEST_DATABASE_URL` e `TEST_REDIS_ADDR` esplicitamente vuoti; nessuna migration o accesso al DB condiviso.
- **Decision and impact:** Preferenza provvisoria per B secondo il criterio correctness-first: il recovery richiesto dall'utente è già rappresentato nei metadata e nel percorso di ripristino. Non integrare alcun candidato finché le correzioni e relative regressioni non superano una verifica indipendente. Nessuna modifica ai requisiti concordati, nessuna autorizzazione a pubblicare o toccare i servizi VPN.
- **Next action:** Correzioni bounded su B, rerun dei test e confronto finale prima della selezione.

#### Checkpoint 2026-10-18T04:55:31+02:00: runtime selezionato e integrato

- **Event:** Candidato B corretto selezionato e integrato in `eebd79b4fc6f978d69da62add1436197683b9d17`, senza pubblicazione.
- **Planner prediction:** Confronto correctness-first tra candidati indipendentemente verificati; nessuna migration nei worktree del race.
- **Subagent claims:** B corregge schema con chiavi strutturali fail-closed, validazione batch dei riferimenti prima delle allocazioni, selezione del subagent, firme immutabili dopo emissione, cancel e metadati dei provider, riferimenti REST e data URI embedded.
- **Orchestrator finding:** Il leader verifica tre run hermetic del candidato corretto, vet, build e fonte delle parti critiche. La selezione privilegia il recovery già completo di B rispetto ad A; nessun graft dal candidato perdente. I commit del vincitore sono `9abccc13448a32f48f1e71f0b01d351f343e5e1f` e `9ac401d4a8785be7093c89c72f55228d2c31758f`. Il candidato A resta scartato per le lacune semantiche, non per una suite falsamente rossa.
- **Independently verified facts:** Root Makefile full Go `-race` con profilo, vet e build PASS prima del merge. Merge landing verificato con ancestry. Entrambi i worktree e i branch race sono rimossi solo dopo il landing verificato. Il binario non tracciato iniziale mantiene l'hash originale.
- **Decision and impact:** Si procede nel checkout principale per le verifiche migration-dependent e i contratti. La risoluzione locale dei soli identificatori target di risorse interne, inclusi target di write, preserva le autorizzazioni e non ripristina contenuto, query o argomenti esterni; è una precisazione tecnica del lookup interno, non un opt-out privacy.
- **Next action:** Test PostgreSQL e cross-repository, configurazione e runbook, poi gate della slice runtime.

#### Checkpoint 2026-10-18T06:49:23+02:00: verifica completa e misure corrette

- **Event:** Runtime, configurazione e documentazione verificati; gate finali della slice ancora pendenti.
- **Planner prediction:** Recupero cifrato dopo perdita della RAM, delta prima dell'uso, nessun mapping in metadati, pipeline privata tra i due repository e coverage almeno 80%.
- **Subagent claims:** Aggiunti test PostgreSQL reali per turni protetti, claim scaduto e recovery di nuovo store/runtime, spool Redis, allegati idempotenti, scope/fence; configurazione esplicita e guide/runbook aggiornati. La prima operazione fixture termina con errore del provider; il fallback prepara la fixture HTTP ma usa un IP riservato. Il documentation writer primario termina con HTTP 400 del provider; il fallback conserva e corregge i progressi utili.
- **Orchestrator finding:** Il primo test cross-HTTP aveva un'aspettativa errata: il client Go rifiuta localmente il seed conflittuale prima di inviarlo; corretta la prova mantenendo sia il rifiuto locale sia una richiesta HTTP diretta che verifica `400 seed_conflict` del Python reale. La prima suite PHP completa fallisce 2923 test con zero assertion per collisione dell'IP effimero HTTP `.12` con il control plane, non per il codice. La fixture viene spostata all'IP privato `.20` e verificata simultaneamente con PDO sul database.
- **Independently verified facts:** Dopo il repair, PHP 2911 pass, 12 skip media Redis preesistenti e 13479 assertion; delta PHP e contratti 54 pass, 679 assertion; Go intero `-race -p 1` con PostgreSQL e Redis reali PASS; test Go verso API Flask del fork corrente con detector sintetico e seed 300 eseguito, non skip, PASS; vet/build/Pint PASS; 458 test Python, 254 statici repository e 158 debug UI PASS. Nessun modello, OpenRouter o OCR reale invocato per i test. Log e profili sotto `/tmp/envai-pii-integration-20261017`.
- **Decision and impact:** L'audit indipendente delle linee eseguibili invalida la prima stima Python 65/77: la strumentazione era partita dopo gli import e quella stima non è una prova di coverage. Il leader riesegue tutti i 458 test con trace attivo prima della discovery/importazione, senza modificare i test o la fonte; il nuovo profilo copre 116/116 linee. L'audit finale riprodotto dal leader riporta Go sessione 2243/2520 (89.01%), Go dal cursor 1399/1571 (89.05%), PHP 111/112 (99.11%) e Python 116/116 (100%), senza mismatch o linee eseguibili non mappate. Il gate foundation viene corroborato dalla nuova prova completa, non da un'eccezione al requisito di coverage.
- **Next action:** Review su snapshot congelato del codice runtime/configurazione e relative prove; nessuna dichiarazione di feature completa prima dei verdetti.

#### Checkpoint 2026-10-18: gate runtime r2 bloccante

- **Event:** Security review runtime PASS; quality gate runtime FAIL, cursor non avanzato.
- **Planner prediction:** Phase 2 e Phase 3 richiedono allineamento tra API, confine dei modelli, documentazione normativa e test.
- **Subagent claims:** Security specialist verifica gli hash dei 78 file del manifest r2 e non rileva blocchi di sicurezza. Quality reviewer rileva tre disallineamenti puntuali.
- **Orchestrator finding:** Due ulteriori regressioni erano già state chiuse prima dello snapshot: recovery di un terminale con revisione canonica esplicita zero e nessuno stato allocato, e deep copy dei nuovi delta `map[string]string` nel replay e fan-out. Gli errori di mapping positivo, mancante, scaduto, corrotto o non autorizzato restano fail-closed. L'ultimo run Go e l'audit sono successivi a entrambe le correzioni.
- **Independently verified facts:** Suite Go completa con race detector, PostgreSQL, Redis e API Python sintetica PASS; vet/build PASS; coverage sessione Go 2256/2532 (89.10%), dal cursor 1412/1583 (89.20%), PHP 111/112 (99.11%), Python 116/116 (100%). Snapshot r2 cursor SHA256 `f39eb2b3d71d64cb4be31701f60b1a2e81b4423aec06d37eb94b6ba4f1e4159c`, sessione `e3fcc47e70b89d73033ee0a22af8837c032e59370effec17e09dce566720d36b`. Nessun drift verificato dal security reviewer.
- **Decision and impact:** Finding esatti da correggere: overlay incompatibile con lo scope viene rilevato soltanto nel goroutine post-202, anziché restituire il 422 documentato; `delegate_task.subagent_type` viene risolto correttamente ma manca nell'allow-list normativa; decisions rifiuta data URI ma non il base64-like >=128 byte promesso dalla guida. La correzione allinea il comportamento già previsto e la documentazione, senza cambiare i requisiti dell'utente. Conservare l'ordine degli errori idempotenti e la validazione autorevole in Begin contro race concorrenti.
- **Next action:** Delegare le correzioni bounded, ripetere suite Go e audit, poi quality e security review r3.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-18T08:20:19+02:00: gate r3 e chiusura operativa

- **Event:** Tutte le fasi completate; nessun finding bloccante residuo.
- **Planner prediction:** Contratti coerenti, verifica completa e gate proporzionati prima della rimozione delle risorse.
- **Subagent claims:** Corrette le sole lacune quality: validazione sincrona readonly dello scope prima dell'ACK per overlay nuovi, idempotenza e replay preservati, filtro base64 condiviso per decisions, allow-list esplicita del tipo subagent. Cleanup operativo limitato alle risorse possedute e alle credenziali sintetiche.
- **Orchestrator finding:** Le correzioni non cambiano i requisiti concordati. Il leader ispeziona la fonte e ripete la suite completa Go con race detector, vet e build, più statici e audit delle linee. Nessuna modifica a test per nascondere failure. Il merge autorevole in Begin resta fenced anche dopo la validazione anticipata. Guide, grants e key rotation sono allineati al codice.
- **Independently verified facts:** Log `go-quality-r3-independent.log`, coverage `2289/2563` Go sessione (89.31%), `1445/1614` dal cursor (89.53%), `111/112` PHP (99.11%) e `116/116` Python (100%), zero mismatch di fonte/AST e zero linee eseguibili non mappate. Manifest r3 cursor SHA256 `461eab059688136a0acb97ec5b5d73eedd5455d5f2756159d2b8315652597431`, sessione `fabdfbf31ceb5b5bee051da0e423941a2adaf672abca3a137b7d0fa2488a6368`. Quality gate r3 PASS e security review r3 PASS sul medesimo snapshot. Il leader verifica poi 99/99 file Teams e 12/12 file fork senza drift; dopo il cleanup non rimane alcun container effimero. Il VPN API conserva ID `e7b7be1530a9`, il proxy `3acb9d9db113`; health HTTP 200 e modello pronto.
- **Decision and impact:** Avanzare il quality cursor allo snapshot verificato e chiudere il piano. Rimossi container, rete, volume, image tag dedicato, toolchain/copied cache e credenziali sintetiche. Individuate e rimosse anche due cache volume e una rete create da una verifica worker con Compose di default; le prove indipendenti del leader usano il wrapper isolato. Immagini condivise e volumi precedenti restano intatti. Nessun push, deploy o migrazione fuori dal database di test.
- **Next action:** Consegnare la feature e le istruzioni di attivazione, senza modificare i servizi esistenti.

## Plan-variation ledger

### Variation V-001: strumentazione Python prima degli import

- **Baseline reference:** Phase 1 e Phase 3, coverage eseguibile fra 80% e 100%.
- **Discovered evidence:** L'audit rivela import e costanti non osservati nel vecchio trace e una prima stima non riproducibile; la fonte del fork mantiene gli hash del manifest r2.
- **Decision:** Rifiutare la prima stima, ripetere la suite invariata con trace prima dell'importazione, usare soltanto misure con embedding della fonte e hash verificati.
- **Scope and downstream impact:** Cambia soltanto la verifica esterna, nessuna modifica al prodotto, ai test o alle soglie. Report riprodotto indipendentemente: tutte le lingue superano 80%.
- **Approval:** Nessuna nuova approvazione richiesta, requisiti immutati e verifica più rigorosa.
- **Resolution:** Checkpoint del 18 ottobre 06:49, nuovi profili e audit PASS.

### Variation V-002: isolamento IP della fixture HTTP

- **Baseline reference:** Verifica con risorse effimere private, senza alterare gli ambienti esistenti.
- **Discovered evidence:** La fixture HTTP occupava l'IP `.12` già riservato ai container PHP, causando il run PHP interamente fallito senza assertion.
- **Decision:** Assegnare `.20`, introdurre preflight anti-collisione e dimostrare accesso simultaneo a HTTP e PostgreSQL prima del rerun.
- **Scope and downstream impact:** Solo harness esterno e log di prova. La nuova suite completa supera i test; nessun test indebolito o saltato per il repair.
- **Approval:** Nessuna variazione dei requisiti del prodotto; risorse VPN e dati precedenti invariati.
- **Resolution:** Run finale PHP, Go e cross-HTTP PASS; pulizia prevista a valle dei gate.

## Closure evidence

### Final outcome

Implementazione completata su Teams `feature/pii-anonymization` e fork `feature/teams-pii-integration`. Il default resta `anonymize: false`. Persistenza cifrata e recovery, preprocessing di tutti gli input dei modelli nel turno, eventi ATP e contratti, configurazione e runbook sono presenti e verificati. Il codice del fork conserva il lavoro preesistente e resta non committato; non è stato pubblicato né deployato.

Le risorse di verifica sono rimosse e le credenziali sintetiche eliminate. Evidenze, snapshot e profili restano in `/tmp/envai-pii-integration-20261017/`. L'attivazione richiede gli step documentati nella guida, inclusi nuovi grants e KEK dedicata; i servizi VPN già richiesti rimangono invariati.

### Quality and security evidence

- Foundation quality r2 PASS e security r2 PASS; i primi finding quality sono chiusi e la coverage Python è corroborata dal nuovo trace pre-importazione.
- Runtime quality r3 PASS e security r3 PASS sul manifest cursor `461eab059688136a0acb97ec5b5d73eedd5455d5f2756159d2b8315652597431`.
- Fonte sessione intera congelata da `fabdfbf31ceb5b5bee051da0e423941a2adaf672abca3a137b7d0fa2488a6368`; slice fork invariata `5fa8061f2290e4535edee670d6c6cda2519c5480f566c3af8721bb936d0cb972`.
- Test: Go completo con race detector e PostgreSQL/Redis reali; cross-HTTP Go/Python con detector sintetico; PHP 2911 pass e 12 skip preesistenti, più 54 delta/contract pass; Python PII 458 pass, statici 254 pass, debug UI 158 pass; vet, build, gofmt e Pint pass.
- Coverage delle linee eseguibili modificate: Go 89.31%, PHP 99.11%, Python 100%. Schema, configurazione e Markdown: coverage N/A, validati con migration, contratti e statici.
- Limiti: nessun test live di OpenRouter, Mistral OCR o modello NER reale; nessuna nuova garanzia di accuratezza statistica del detector; nessuna certificazione di assenza di PII negli output generati. `goimports` opzionale non disponibile. Il replay SSE rimane limitato alla RAM; la durabilità del dizionario usa l'endpoint dedicato e PostgreSQL.

### Operation record

[Record dell'implementazione durevole PII](../operations/2026-10-18-durable-pii-anonymization.md).
