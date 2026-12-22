---
document_type: mycelium-plan
plan_id: 2026-10-18-pii-preview-stack
status: completed
created_at: 2026-10-18
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-18
last_updated_at: 2026-10-18
---

# Ambiente di prova separato per Teams e PII

## Current execution snapshot

- **Status:** Completed.
- **Baseline identity:** `2026-10-18-pii-preview-stack`, versione 1.
- **Execution baseline:** Teams `feature/pii-anonymization` a `2303664`; fork `feature/teams-pii-integration` a `a3fe339` con working tree approvato e da preservare.
- **Active phase:** Tutte le fasi completate; stack lasciato attivo per l'utente.
- **Last verified checkpoint:** Quality r2 e security PASS, solo test e hash cambiati fra le due review; fonti e runtime invariati.
- **Last successful checks:** 76 controlli runtime, 26 grant/integrità, 28 API, dieci scenari seeder e rollback PASS; coverage seeder 73/73 linee, 100%. Modello PII reale con seed di 301 voci PASS. Pint, piattaforma PHP, sintassi e Compose PASS.
- **Open blockers:** None. La wiki persistente non è provisionata; Mistral ed ElevenLabs non risultano configurati.
- **Required approvals and gates:** Avvio e permanenza dello stack approvati; nessuna inferenza a pagamento automatica, modifica dei repository o dei servizi precedenti. Verifica indipendente, quality e security sulla nuova configurazione sensibile.
- **Next action:** Consegnare URL, percorso della chiave, chat e istruzioni API. Il primo turno a pagamento resta un'azione manuale dell'utente.

## Planner baseline

### Problem statement

Fornire un URL VPN e credenziali private per provare la funzionalità appena implementata, senza sostituire il vecchio anonimizatore né modificare dati o stack esistenti. L'ambiente richiesto deve restare attivo per i test manuali dell'utente; non è un harness temporaneo.

### Research and evidence

- Governance sotto `apps/control-plane/substrate/`; root `AGENTS.md`, `.github/CONTRIBUTING.md`, DRC infrastruttura/PII/auth e le due EXP orchestrazione regolano isolamento, seeding, ownership, pooling, chiavi e default false.
- Modello reale v1.5.0 già disponibile in immagini Podman cached. Il fork deve essere ricopiato per intero nel nuovo build; non riavviare il launcher del vecchio trial con la sua baseline differente.
- L'intake corrente usa upload sul control plane e `attachment_ids`, storage S3 privato e un worker asincrono. Un MinIO dedicato evita oggetti di altri ambienti.
- OpenRouter è configurato nella fonte locale, senza averne mostrato il valore. La sincronizzazione catalogo non è inferenza; le chiavi Mistral ed ElevenLabs non risultano disponibili.
- La migration storica che inserisce credenziali demo è evitabile eseguendo le migration del solo database nuovo con `APP_ENV=testing`. I dati dell'anteprima devono poi essere creati da un seeder locale, non da SQL o nuove data migration.
- Go richiede PgBouncer e un ruolo limitato. Oltre al grant matrix documentato, i query reali richiedono SELECT e UPDATE di colonne precise su `chat_message_inputs` e `chat_attachments`.
- Non c'è un servizio companion filesystem già provisionato per questa anteprima. Non collegare wiki o database degli altri progetti e non sostituire un runtime mock dichiarandolo reale.

### Hypotheses, decisions, and rationale

- Usare Podman rootless, un project namespace nuovo e stato sotto `~/.local/share/envai-teams/pii-preview/`, modalità privata; nessuna modifica al codice o ai `.env` dei repository.
- Usare il Makefile root con wrapper Compose esplicito e un overlay privato: non eseguire comandi contro il project Compose predefinito.
- Nuovi PostgreSQL 18, Redis non persistente, PgBouncer transaction pooling, PII reale aggiornato, control plane, gateway, worker/scheduler, MinIO e solo edge esposto sulla VPN. Le app che devono raggiungere provider hanno egress separato; database e PII restano privati.
- Riutilizzare immagini e dipendenze cached verificate ove compatibili; fissare image ID e manifest di sorgenti per non servire per errore un vecchio binario. Non aggiornare modelli, dipendenze applicative o ambienti esistenti.
- Generare password, token, APP_KEY, signing KEK e dictionary KEK nuovi. Conservare la chiave API in un file privato; non stamparla in output o in chat. Copiare soltanto la credenziale provider necessaria, mai interi `.env` o chiavi degli altri trial.
- Supporto iniziale dichiarato: prompt e allegati nativi MD/TXT/CSV/XLSX, anonimizatore locale reale e API Teams vera. Conversioni OCR/audio e wiki persistente non sono dichiarate attive senza le relative dipendenze.
- La verifica automatica non apre turni LLM reali. Può usare health, autenticazione, capabilities, catalogo, upload/conversione nativa, guardrail locale e grant checks; eventuali fixture per test supplementari devono essere esplicitamente sintetiche e rimosse.

### Planned phases

#### Phase 1: costruzione e provisioning privato

- **Objective:** Stack aggiornato pronto senza collisioni o dati condivisi.
- **Planner predictions:** Overlay e launcher privati, build con fonti sealed, segreti fuori Git, database/ruoli nuovi, bucket privato, migration e seeder locale, utente/team/workspace/chat e chiave privata.
- **Proposed steps:** Catturare identità precedenti e hash; costruire immagini; avviare datastore; applicare soltanto migration Laravel sul database nuovo; applicare grant minimi; sincronizzare catalogo; seed; avviare consumer ed edge; registrare URL e resource ID non segreti.
- **Predicted verification:** Compose render validato senza valori segreti, health e UID/capability/port checks, connessione Go solo a 6432 e grant negativi, fonte runtime corrente, nessuna modifica ai due checkout o ai servizi precedenti.
- **Completion criterion:** Artefatti ispezionati e servizi aggiornati healthy con una chat posseduta dall'utente demo e chiave API privata recuperabile.

#### Phase 2: verifica e consegna

- **Objective:** Provare l'accesso reale e consegnare istruzioni riproducibili.
- **Planner predictions:** Health/API/JWKS/capability/version/auth checks, PII locale con dati sintetici, allegati nativi e idempotenza senza LLM, configurazione fail-closed e token non divulgati.
- **Proposed steps:** Il leader esegue verifiche indipendenti; correggere solo difetti operativi; judgment quality e review security focused; rimuovere builder e fixture; lasciare soltanto i servizi richiesti e stato necessario al riavvio.
- **Predicted verification:** Tutte le verifiche applicabili passano; nessuna connessione provider a pagamento avviata dal collaudo; limiti e servizi non configurati dichiarati; servizi VPN precedenti invariati.
- **Completion criterion:** URL VPN funzionante, percorso della chiave e ID chat consegnabili, entrambi i gate PASS, runbook start/stop e recupero chiavi presenti.

## Execution ledger

### Ledger rules

Baseline immutabile; checkpoint append-only e scritti soltanto dall'orchestratore. Claims dei worker non sono prove di completamento. Non inserire credenziali o documenti utente nel piano.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-18: baseline e scope confermati

- **Event:** Ricevuto consenso ad avviare lo stack aggiornato separato e lasciarlo attivo.
- **Planner prediction:** Realizzabile senza alterare i repository o il vecchio trial.
- **Subagent claims:** Discovery identifica pooling, S3 e schema; analyzer fallback conferma i grant aggiuntivi degli allegati e il percorso migration testing poi seeder local.
- **Orchestrator finding:** Il launcher e i dati devono essere esterni ai repository e usare namespace proprio. I default Compose non sono sicuri da avviare direttamente su questo host: porte e ruolo DB vanno isolati esplicitamente.
- **Independently verified facts:** Snapshot dei due checkout e servizi, immagini cached, porta libera, provider presence-only, sorgenti della migration storica e delle query allegati. User-selected feature branch preservato; nessun pull, reset o cambio branch.
- **Decision and impact:** Un solo writer operativo, senza race o modifiche schema concorrenti. Nessun test live a pagamento, nessuna chiave precedente riutilizzata per il nuovo utente. Il contesto runtime minimo e i limiti sono stati comunicati all'utente.
- **Next action:** Costruire e avviare lo stack privato tramite overlay dedicato.

#### Checkpoint 2026-10-18T12:56:00+02:00: provisioning e verifiche indipendenti

- **Event:** Phase 1 completata; Phase 2 nella review finale.
- **Planner prediction:** Servizi separati, aggiornati e autenticati con dati propri e fonte immutata.
- **Subagent claims:** Creati dieci servizi Podman, PostgreSQL e S3 privati, ruoli limitati, seeder locale, catalogo e token. Il modello di prova è `openai/gpt-4.1-nano`. Restano esclusi wiki persistente, OCR e trascrizione.
- **Orchestrator finding:** I servizi implementano il percorso richiesto senza alterare il codice o i servizi precedenti. Corrette le istruzioni che confondevano POST e stream e aggiunti i healthcheck dei due worker. La password Redis prima era presente in argv: spostata in un file segreto e poi ruotata perché un'ispezione del worker ne aveva esposto il vecchio valore. La rotazione invalida la credenziale precedente senza cambiare chiave API o chiavi di cifratura.
- **Independently verified facts:** URL `http://100.115.67.57:8112`; unico binding edge su VPN. Tutti i processi non-root con capability effettive e bounding a zero, root readonly, no-new-privileges, limiti finiti e servizi healthy. Leader: 76 check runtime, 26 su ruoli/zero lavoro provider e 28 API PASS, compresi revoca key sui due piani, intake TXT idempotente, conversione e rifiuto dei download dopo withdrawal. Resta leggibile la sola metadata del file revocato: non è accesso al contenuto. PII reale: seed 301, riuso del placeholder e nuovo delta email PASS. Nessun turno LLM aperto; zero invocation, completion e journal. La prova nativa crea solo uno scope upload e metadata revocate. Il seeder è verificato con trace pre-importazione, sette scenari, rollback e confronto di tutte le righe, 73/73 linee eseguibili. Riavvio e successivo start idempotente: otto check PASS, token/chiavi e ID container conservati. Go reale 1.26.9 e SHA256 del binario coerente col manifest; tutti i tredici sorgenti PII nell'immagine corrispondono al fork.
- **Decision and impact:** Accettare la fase operativa. Nessuna app/source change; 1484 file Teams e 95 del fork conservano gli hash iniziali. Fonte e limiti dei servizi sono dichiarati. L'ambiente resta avviato; nessuna inferenza live a pagamento è stata eseguita.
- **Next action:** Judgment quality e security sul pacchetto di 19 artefatti pubblici SHA256 `df50b3c66d2f3df6d874acbc290e10b78c7c5de69a420d501c9f38b496ed6852`, esclusi segreti e trace.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-18: review r2 PASS e consegna

- **Event:** Phase 2 completata, nessun blocker residuo.
- **Planner prediction:** Verificare il funzionamento e i confini prima della consegna, senza inferenza a pagamento implicita.
- **Subagent claims:** Security PASS sul runtime; primo quality FAIL per tre casi di guard/permessi non asseriti, poi correzione dei soli test e quality r2 PASS.
- **Orchestrator finding:** I casi mancanti non richiedono un cambio runtime. Il worker aggiunge guard unset, modello non disponibile con tools, modello disponibile senza tools e assert dei cinque campi di permesso dell'agente; non rimuove prove precedenti. Un tentativo worker non operativo non modifica file; un altro writer autorizzato produce la correzione delimitata. La review security resta applicabile perché solo runner e checksum cambiano.
- **Independently verified facts:** Il leader ispeziona e ripete tutti i dieci scenari del runner con trace pre-import, 73/73 linee e rollback byte-identico; zero invocations e zero journal. R2 cambia soltanto runner e manifest/checksum. Manifest review di 19 file SHA256 `fdf75bd6b7990fe0f0662bb5ecfe826af9ac2f7053451180eb9610c2cf0662bd`; quality r2 PASS. Verifica auth-only OpenRouter HTTP 200 senza inferenza. Restano 1 user/team/workspace/chat, chiave principale invariata; due chiavi temporanee sono revocate e lo scope nativo non rappresenta una chiamata a pagamento.
- **Decision and impact:** Chiudere. Lasciare i dieci servizi richiesti e i relativi volumi/stato, senza ulteriori deploy o modifiche alle fonti. Il vecchio servizio VPN continua sulla porta 5006. Il primo turno reale si esegue dal client dell'utente con il token privato.
- **Next action:** Consegnare `http://100.115.67.57:8112`, percorso `~/.local/share/envai-teams/pii-preview/api-key.txt`, chat `cht_01M5721ZJ8NNYDKSM035F5DMGF` e runbook locale.

## Plan-variation ledger

### Variation V-001: topologia Compose privata completa

- **Baseline reference:** Uso dell'overlay del Compose root nella fase 1.
- **Discovered evidence:** I default root pubblicano porte condivise, usano la medesima identità DB e non includono PII o MinIO. Il worker ha generato una topologia completa privata, più un overlay di etichette, mantenendo l'inclusione del Makefile root per i comandi canonici.
- **Decision:** Accettare la rappresentazione privata, ispezionata direttamente e validata con Compose. Il codice del repository non cambia e le risorse precedenti restano isolate.
- **Scope and downstream impact:** Configurazione sotto lo stato privato; nessun cambiamento al contratto o alle risorse esistenti. I build sono da immagini cached e snapshot propri, non da un deploy del Compose root.
- **Approval:** Rientra nell'approvazione del nuovo stack separato; nessun cambiamento di requisiti o chiamata a pagamento implicita.
- **Resolution:** Checkpoint di provisioning e verifiche indipendenti.

### Variation V-002: credenziale Redis privata ruotata

- **Baseline reference:** Segreti mai in argv o output e tutti nuovi per il preview.
- **Discovered evidence:** Il leader rileva `requirepass` in argv; dopo la correzione il worker segnala un output intermedio con la vecchia password. Il writer di fallback la ruota e prova internamente vecchia rifiutata/nuova accettata.
- **Decision:** Invalidare immediatamente quella credenziale, tenere auth e policy identiche e aggiornare soltanto i consumer del nuovo stack. Non cancellare i log di audit per nascondere l'incidente.
- **Scope and downstream impact:** Solo Redis e container consumer del preview; chiave API, chiavi crittografiche e dati invariati. Controlli indipendenti non rilevano credenziali attive in argv, log o artefatti pubblici.
- **Approval:** Correzione di sicurezza all'interno della creazione dello stack autorizzato; nessun cambiamento del comportamento pubblico.
- **Resolution:** Credenziale precedente invalida; stato finale sano e manifesto aggiornato.

## Closure evidence

### Final outcome

Stack API aggiornato e separato attivo su `http://100.115.67.57:8112`, dieci servizi healthy, token privato e chat pronta. Configurati LLM reale per uso manuale, PII locale reale e allegati nativi. Non provisionati wiki persistente, OCR, trascrizione, Exa o Sprite; questi limiti sono dichiarati. Nessuna inferenza LLM a pagamento eseguita; nessuna fonte applicativa o servizio precedente modificato.

### Quality and security evidence

- Quality r2 PASS sul manifest pubblico `fdf75bd6b7990fe0f0662bb5ecfe826af9ac2f7053451180eb9610c2cf0662bd`.
- Security PASS sul runtime invariato dopo la sola correzione test/hash. Il primo pacchetto aveva SHA256 `df50b3c66d2f3df6d874acbc290e10b78c7c5de69a420d501c9f38b496ed6852`.
- Verifiche indipendenti: 76 runtime, 26 grant/integrità, 28 API, otto restart, dieci scenari seeder con rollback e 100% di coverage delle sue 73 linee eseguibili, modello PII reale con seed 301, PHP platform/Pint, shell e Compose.
- Nessuna nuova app code delta: suite complete della baseline non ripetute. Schema/configurazione/immagini/Markdown hanno coverage N/A; i wrapper straight-line sono eseguiti nel test di lifecycle.
- Evidenze `/tmp/envai-pii-preview-20261018-audit/`; configurazione, chiavi e runbook fuori Git nello stato privato.
- Limiti: nessuna chiamata LLM/OCR a pagamento o prova da un secondo peer VPN; auth-only provider HTTP 200 e raggiungibilità sul bind VPN locale verificati. Non si dichiara accuracy statistica o assenza certificata di PII nell'output.

### Operation record

[Stack VPN di prova Teams e PII](../operations/2026-10-18-pii-preview-stack.md).
