---
status: completed
created_at: 2026-10-18
updated_at: 2026-10-18
files_edited:
  - compose.yaml
  - .github/scripts/tests/test_pii_runtime_configuration.py
  - docs/getting-started/installation.md
  - docs/guides/pii-anonymization.md
  - docs/reference/configuration.md
  - /home/lorenzo/.local/share/envai-teams/pii-preview/compose.yaml
  - /home/lorenzo/.local/share/envai-teams/pii-preview/compose.override.yaml
  - /home/lorenzo/.local/share/envai-teams/pii-preview/compose.sh
  - /home/lorenzo/.local/share/envai-teams/pii-preview/Makefile
  - /home/lorenzo/.local/share/envai-teams/pii-preview/start.sh
  - /home/lorenzo/.local/share/envai-teams/pii-preview/stop.sh
  - /home/lorenzo/.local/share/envai-teams/pii-preview/restart.sh
  - /home/lorenzo/.local/share/envai-teams/pii-preview/overlay/seeders/PiiPreviewSeeder.php
  - /home/lorenzo/.local/share/envai-teams/pii-preview/tests/verify-pii-preview-seeder.php
  - /home/lorenzo/.local/share/envai-teams/pii-preview/README.md
  - /home/lorenzo/.local/share/envai-teams/pii-preview/manifest.json
rationale:
  - Provide a running authenticated VPN preview of the completed feature without altering the previous PII trial or shared services.
  - Separate database roles, storage, credentials and resource namespaces from all existing environments.
  - Add PII to the standard local Compose stack and stop the separate preview on user request, preserving its durable resources.
supporting_docs:
  - ../plans/2026-10-18-pii-preview-stack.md
  - ../../../docs/guides/pii-anonymization.md
  - ../../../docs/reference/configuration.md
  - ../../../docs/getting-started/installation.md
  - 2026-10-18-durable-pii-anonymization.md
---

# Stack VPN di prova per Teams e PII

## Summary of changes

Stato aggiornato il 18 ottobre: il preview 8112 è fermo su richiesta dell'utente, con container, volumi e chiavi conservati. Il servizio PII è ora configurato nel Compose locale principale, che non è stato avviato; i dettagli sono nell'aggiornamento in fondo al record. Le sezioni originarie descrivono il collaudo precedente allo stop.

Avviato uno stack Podman rootless separato, richiesto dall'utente e lasciato attivo, raggiungibile su `http://100.115.67.57:8112`. Esegue il codice Teams `2303664` del branch `feature/pii-anonymization` e il working tree approvato del fork `feature/teams-pii-integration` con modello locale reale v1.5.0. Non sono state modificate le fonti dei due repository.

Accesso e risorse non segrete:

- Stato privato: `~/.local/share/envai-teams/pii-preview/`, modo 0700.
- Chiave API: `api-key.txt` dentro quello stato, modo 0600; il valore non compare nel record. Scadenza `2026-11-17T08:35:17Z`.
- Workspace: `wsp_01M5721ZHX39WZWW8TS1Y07FE4`.
- Team: `team_01M5721ZHJ6BPP8VSGRK6Y8HR5`.
- Chat: `cht_01M5721ZJ8NNYDKSM035F5DMGF`.
- Modello configurato per i turni manuali: `openai/gpt-4.1-nano`.

## Technical reasoning

Dieci servizi privati: PostgreSQL 18, Redis non persistente, PgBouncer, MinIO, PII aggiornato, control plane, worker, scheduler, gateway ed edge. Solo l'edge pubblica una porta, legata esclusivamente all'indirizzo VPN. Il backend è una rete interna senza DNS; soltanto control plane, scheduler e gateway hanno egress. Il nome OpenRouter è fissato in `extra_hosts`, con la limitazione operativa documentata per eventuali cambi IP.

Il Makefile privato include quello del repository e ne sostituisce esplicitamente il driver Compose. La topologia è una configurazione privata completa, non il project root predefinito. Password, APP_KEY, signing KEK, dictionary KEK, token PII e credenziali S3 sono nuovi e fuori Git. La sola credenziale OpenRouter necessaria è copiata privatamente dalla configurazione del progetto, senza stampare il valore.

Le migration Laravel sono state eseguite soltanto nel nuovo database, con ambiente `testing` per evitare il vecchio inserimento demo dentro una migration. Un seeder locale a doppio guard ha creato utente con password casuale, agente senza tool esterni o scrittura knowledge, team esplicito, workspace e chat. La chiave API è stata emessa per quell'utente e salvata privatamente. Nessun dato demo è stato creato tramite nuova data migration.

Laravel usa il ruolo owner direttamente su 5432; Go usa soltanto il ruolo limitato tramite PgBouncer 6432. I grant includono PII e le colonne necessarie per accettazione degli allegati e snapshot, senza DELETE, DDL o UPDATE di tabella su `chats`. Il bucket MinIO è privato e dedicato; Redis ha memoria finita, noeviction, nessun RDB/AOF o volume dati.

Sono riutilizzati solo parent cached compatibili; nuove immagini hanno nomi propri. La nuova immagine PII sostituisce per intero l'albero applicativo con tredici file byte-identici al fork. Il binario Go runtime è 1.26.9 con SHA256 `0e50df079422a329b258f7de780bf08445b9bf9e488041edc9cedeadf1b53ca3`, uguale al manifest di build.

## Impact assessment

- Il preview resta in esecuzione perché richiesto. `start.sh`, `stop.sh` e `restart.sh` gestiscono soltanto questo project; stop conserva database, storage, chat e chiavi.
- Non sono stati eseguiti push, modifiche applicative, inferenze LLM a pagamento, OCR o Sprite. La sincronizzazione catalogo e una verifica auth-only OpenRouter hanno restituito dati validi; una richiesta messaggio dell'utente può generare costi reali.
- Sono pronti prompt e allegati nativi MD/TXT/CSV/XLSX. Non sono provisionati wiki persistente, OCR Mistral, trascrizione ElevenLabs, Exa o Sprite. Il client deve usare l'API; la debug UI non ha ancora un controllo PII.
- Il vecchio PII su 5006 conserva API `e7b7be1530a9` e proxy `3acb9d9db113`, healthy. Il trial Rizzo `211c94f13b47` su 5005 e gli altri progetti non sono stati operati.
- Una password Redis del solo preview è comparsa prima in argv e poi in un output intermedio del worker. La password è stata invalidata e sostituita, preservando chiave API e chiavi crittografiche; il nuovo Redis legge un file segreto 0600, non argv. Non sono stati cancellati log di audit per nascondere l'incidente. I controlli successivi non rilevano credenziali attive in log, argv o artefatti pubblici.

## Validation steps

Il leader ha letto gli artefatti e verificato indipendentemente:

- 76 controlli runtime: dieci servizi healthy, UID non-root, capability effettive e bounding a zero, no-new-privileges, root readonly, limiti e logging finiti, unico binding VPN 8112, isolamento delle reti e assenza di segreti attivi in argv/log/artefatti.
- 26 controlli su ruoli e stato: connessione effettiva al pool con `envai_runtime`, nessun CREATE/DELETE o UPDATE completo su `chats`, colonne allegati/input corrette, PII SIU, nessun account demo della migration, zero invocation, completion e journal di turni.
- 28 controlli API: health, JWKS pubblica senza chiave privata, autenticazione, versione, ownership e team, revoca API key su entrambi i piani, validazioni pre-turno, upload TXT idempotente, worker nativo, download derivato e rifiuto dei byte originali/derivati dopo withdrawal. La metadata del file revocato può restare leggibile dal proprietario; non è accesso al contenuto.
- Modello PII locale reale con seed di 301 voci: riuso di `[FULLNAME_7]`, nuovo delta email e assenza degli originali nel testo anonimizzato. Nessun NER mock usato in questo preview.
- Seeder: dieci scenari, trace prima dell'import, 73/73 linee eseguibili, 100% coverage. Le prove includono tutti i guard, modello non disponibile, modello senza tools, permessi dell'agente, creazione, riuso e update. Outer transaction sempre annullata e confronto di tutte le righe protette invariato.
- Otto check di restart e start idempotente: chiave API, chiavi di stack e identità dei servizi conservate, auth e PII discovery tornate disponibili. Sintassi shell, render Compose, requisiti PHP e Pint esplicito PASS.
- Verifica auth-only OpenRouter HTTP 200, senza inferenza. Zero invocation e zero journal anche dopo il collaudo. Rimangono due API key temporanee revocate e uno scope upload nativo della verifica, non lavoro provider a pagamento.
- Conservazione delle fonti: 1484 file Teams e 95 del fork senza drift. Copie dei tredici file Python nell'immagine verificate sul runtime.

Il primo judgment quality ha richiesto tre rafforzamenti della verifica del seeder, senza cambiare il runtime. Sono stati delegati, ispezionati e rieseguiti dal leader. Quality r2 PASS sul pacchetto pubblico di 19 file SHA256 `fdf75bd6b7990fe0f0662bb5ecfe826af9ac2f7053451180eb9610c2cf0662bd`. Security PASS sulla medesima configurazione runtime, invariata dopo la sola correzione dei test e hash metadata.

Coverage numerica della nuova logica di provisioning: seeder 100%; i wrapper straight-line sono stati realmente eseguiti nei test di lifecycle. Configurazione dichiarativa, immagini e Markdown: coverage N/A, verificati con controlli statici e runtime. Le suite applicative complete non sono state ripetute perché nessun codice applicativo cambia e la baseline `2303664` ha già i gate della feature.

Evidenze e manifest di review: `/tmp/envai-pii-preview-20261018-audit/`. Il runbook con esempi Postman e curl a header privato è nel `README.md` dello stato. Il test non include una richiesta LLM a pagamento né prova una connessione da un secondo peer NetBird: il bind è stato verificato attraverso l'indirizzo VPN locale. La qualità statistica del detector e l'assenza di PII negli output generati non sono certificate.

## Aggiornamento del 18 ottobre: Compose principale e stop del preview

### Summary of changes

Aggiunto `pii` a `compose.yaml` senza profilo o porta host. Il gateway usa per default `http://pii:5005`; solo gateway e PII condividono la nuova rete interna `pii-internal`. Aggiornati test e tre guide. Il fork `envai-pii` resta pulito a `0fd115c` e non è stato modificato.

Il launcher privato `stop.sh` è stato eseguito una volta con exit 0: tutti i dieci container originali del preview sono ora fermi e ancora presenti. La porta VPN 8112 non ha più listener. Sono conservati i due volumi, le due reti e i diciassette file verificati, incluse chiave API e chiavi di stack. I servizi precedenti su 5005 e 5006 non sono stati operati.

### Technical reasoning

Il servizio locale viene costruito dal Dockerfile del checkout companion `${PII_BUILD_CONTEXT:-../envai-pii}`. La prima build richiede dipendenze e pesi, mentre il runtime è offline. Non è stata eseguita una nuova build completa: il collaudo usa un'immagine cached con tredici file applicativi byte-identici al fork. Non sono state introdotte migration, nuove chiavi o attivazioni automatiche.

PII gira come UID/GID 10001, con root readonly, capability eliminate, no-new-privileges, tmpfs limitati, 6 GiB di memoria, due CPU, limite PID e logging finito. Riceve solo il token condiviso, non il KEK del dizionario, credenziali database o provider. L'assenza di una dipendenza di startup del gateway da PII preserva i turni non protetti. `anonymize` rimane default false; token e KEK vuoti mantengono il fail-closed dei turni protetti.

### Impact assessment

Lo stack principale non è stato avviato né popolato. Su questa workstation manca `aardvark-dns`: il container PII funziona e risponde sull'IP interno, ma la risoluzione del nome `pii` da un container peer fallisce. È un prerequisito host documentato, non aggirato con IP statici, modifiche ai privilegi o installazioni di sistema. Il collegamento gateway-PII per nome e una prima build pulita non sono certificati da questo collaudo.

Lo stop conserva lo storage durevole, non lo stato volatile Redis. Prima dello stop i backlog invocation, turn e le due quarantine erano tutti a zero. Otto container sono usciti con codice 0; control-plane e scheduler con 137 dopo l'escalation automatica del provider alla scadenza della grace period. Nessun force stop manuale, down, rm o eliminazione di volumi del preview.

### Validation steps

Il leader ha ispezionato il delta e rieseguito le verifiche:

- CI Python dichiarata: compilazione sintattica e 269 test PASS, inclusi i 20 test PII/configurazione. Nessun test saltato. Coperti preferenza Podman, fallback Docker, assenza/fallimento renderer, override del build context e isolamento degli environment.
- Render Compose con Docker e Podman, usando env file vuoto e senza stampare segreti: PASS. `git diff --check`: PASS. La coverage di produzione è N/A: cambiano configurazione dichiarativa, documentazione e test, non codice applicativo.
- Rerun indipendente del harness privato: 54 assert runtime e 26 assert API PASS con modello CPU v1.5.0 reale, auth bearer, seed noto, delta stateless e assenza degli originali nel testo anonimizzato. DNS segnalato come limitazione, non come PASS. Il runtime Podman espone il limite log da 10 MB, ma non rende verificabile `max-file=3` nell'inspect.
- Cleanup del collaudo: nessun container, rete o file con token effimero residuo; risorse esistenti e fonti invariati. Nessuna inferenza provider, OCR, Sprite, build o pull.
- Primo judgment quality FAIL per ordine dei renderer e mancato test dell'override: corretti solo test e helper, poi deterministic pass rieseguito e quality r2 PASS. Security r2 PASS sul medesimo delta di cinque file. Le sole trace di chiusura sono escluse dai gate.
- Stop verificato indipendentemente: dieci ID originali ancora presenti e fermi, zero container del preview in esecuzione, porta 8112 chiusa e probe HTTP con curl exit 7. Vecchi ID 5005/5006 ancora running; due volumi e due reti presenti. Hash, modi e dimensioni dei diciassette file invariati.

Evidenze del collaudo: `/tmp/envai-root-pii-smoke-20261018T190010/private/verification.json`. Evidenze dello stop: `/tmp/envai-preview-stop-20261018T172925Z/summary.json`. Nessun commit o push effettuato in questo aggiornamento.
