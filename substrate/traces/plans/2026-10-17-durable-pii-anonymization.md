---
document_type: mycelium-plan
plan_id: 2026-10-17-durable-pii-anonymization
status: in-progress
created_at: 2026-10-17
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-17T23:15:00+02:00
last_updated_at: 2026-10-18
---

# Anonimizzazione opt-in con dizionario durevole

## Current execution snapshot

- **Status:** In progress.
- **Baseline identity:** `2026-10-17-durable-pii-anonymization`, versione 1.
- **Execution baseline:** Teams `b68653eff78ca81bfdb88d85cc2edd017b711be0`, branch `feature/pii-anonymization`; Envai PII `a3fe33946a3cc60b2eebd5eae68f7ec371de9e8e`, branch `feature/teams-pii-integration`, con modifiche preesistenti preservate nel baseline esterno.
- **Active phase:** Phase 2: pipeline di turno e recovery.
- **Last verified checkpoint:** Foundation accettata dopo correzioni e nuovo gate.
- **Last successful checks:** Go con race detector e PostgreSQL reale, vet, 45 test PHP, 458 test Python e profilo trace; quality gate e security review foundation r2 PASS.
- **Open blockers:** None.
- **Required approvals and gates:** L'utente autorizza nuovo branch da alpha, modifiche ai due repository e dizionario cifrato recuperabile dopo crash. Migrazioni single-writer Laravel; test del delta con coverage almeno 80%; quality gate e security review obbligatori per le slice applicative.
- **Next action:** Salvare la foundation verificata e avviare due candidati Go in worktree isolati per la pipeline di turno; verificare entrambi prima della selezione.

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

Nessun checkpoint di completamento.

## Plan-variation ledger

Nessuna variazione dei requisiti accettata; l'implementazione finale e il wiring restano da completare.

## Closure evidence

### Final outcome

Non ancora completato.

### Quality and security evidence

Gate non ancora eseguiti.

### Operation record

Da collegare alla chiusura dopo verifica indipendente.
