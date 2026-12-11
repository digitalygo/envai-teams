---
document_type: mycelium-plan
plan_id: 2026-11-02-resendbox-email
status: completed
created_at: 2026-11-02
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-02
last_updated_at: 2026-11-02
---

# Email della demo con ResendBox

## Current execution snapshot

- **Status:** Completed, SMTP e casella amministrativa VPN autenticata attivi e verificati.
- **Baseline identity:** `2026-11-02-resendbox-email`, versione 1.
- **Execution baseline:** HEAD `527fbfd763f8a22bc9c3f0492f123eeaab2f19d7`, branch già approvata `feature/user-company-projects`; 31 file tracked e ulteriori moduli UI preesistenti non committati, preservati nel manifest H.
- **Active phase:** Chiusura completata dopo attivazione persistente e cleanup.
- **Last verified checkpoint:** Parent 2026-11-02T13:15:54+01:00: tre catture SMTP native sulla demo, autenticazione VPN 401/200, dodici servizi healthy, sette servizi invariati e stack testing rimosso.
- **Last successful checks:** Root Make 7 test ResendBox, test-console-make, build/up privato e Pest 160/1059 PASS; quality B e security A PASS; cattura privata e live delle tre notifiche, credenziali mai mostrate.
- **Open blockers:** Nessuno. Solo sandbox in memoria, non consegna esterna o produzione.
- **Required approvals and gates:** Richiesta e continuazione dell'utente, branch già confermata; nessun altro repository modificato. Root test e SMTP reale verso sandbox, quality e security mirata a contenuti email/token e isolamento; nessun destinatario reale, nuova persona o invito applicativo nei test.
- **Next action:** Consegna dell'indirizzo VPN e percorso privato della password; nessuna implementazione residua, commit o push implicito.

## Planner baseline

### Problem statement

La demo usa il mailer array, che non conserva una casella consultabile. L'utente chiede ResendBox per le email. Devono poter essere raccolte e lette email di verifica, recupero e invito, senza inviare messaggi a destinatari esterni o cambiare le regole di autenticazione.

### Research and evidence

- `apps/control-plane/config/mail.php` ha già il trasporto SMTP; Composer non include un SDK Resend. La checklist backend si ferma al riuso della piattaforma nativa.
- [Pacchetto ufficiale Resend Box](https://www.npmjs.com/package/resend-box): versione stabile verificata `0.5.1`, pubblicata 2026-07-07; supporta SMTP 1025, HTTP/API/UI 4657, archivio in memoria e API `/sandbox/emails`. Nessuna consegna esterna: è una sandbox, non Resend.com.
- Il repository vicino allinone usa una versione precedente tramite npx all'avvio, pubblicata su tutte le interfacce. La review del vicino segnala proprio esposizione della posta e installazione npm a runtime: quei difetti non sono da copiare. Il vicino viene solo letto, non modificato.
- La direttiva tenancy richiede verifica e recupero, segreti invito hashati, consegna dopo commit e nessun token nei log. L'integrazione email non cambia quelle API o i diritti.
- Il Compose base mantiene Mailpit e gli utenti non opt-in non devono cambiare comportamento. Le tre app native sono `control-plane`, `queue-worker`, `scheduler`; la demo ha invece `queue`, da gestire nel solo profilo privato.
- Il runtime demo è Docker già in uso. Podman rimane preferito per workflow nuovi compatibili, senza migrare la demo o cambiare privilegi. Nessuna modifica al piano parallelo di preparazione messaggi o ai moduli Go/UI preesistenti.

### Hypotheses, decisions, and rationale

Task medium+ per dati email sensibili e cambiamento del runtime, ma implementazione meccanica: un writer per slice, nessuna race. Si sceglie un overlay versionato opt-in `compose.resendbox.yaml` e un'immagine `infra/resendbox/` con package e lock, più test e guida brevi. SMTP evita nuovo SDK PHP, chiavi reali e un guard custom del provider.

- Riutilizzare il digest Node già fissato nel repository; installare `resend-box@0.5.1` durante build tramite lockfile e `npm ci --ignore-scripts`, mai npx o download all'avvio.
- ResendBox non-root, rootfs read-only, tmpfs limitata, risorse, log ruotati, capabilities rimosse e rete posta interna. Nessun mount di sorgenti, socket, segreti o dati della demo nella sandbox.
- HTTP/UI pubblicato soltanto su 127.0.0.1:4657; SMTP non pubblicato all'host. Per il browser su un altro computer si documenta un tunnel, senza esporre inviti e reset non autenticati su LAN/VPN.
- Overlay app: SMTP a `resendbox:1025`, mittente di demo, MAIL_URL e credenziali SMTP esplicitamente vuoti così non vengono ereditati URL o segreti reali. Verificare precedenza, bind effettivo e comportamento TLS del pacchetto invece di assumerli. Nessuna modifica a `.env.example` o a segreti.
- Conservare base Mailpit per utenti senza overlay. Il profilo demo aggiunge il servizio e imposta le sole variabili mail su control plane, queue e scheduler; sette altri servizi, compresa console, rimangono invariati. Ricreare solo quelle tre app è ammesso per caricare l'ambiente, senza reset o migrazioni.
- Root Make rimane il punto d'ingresso. Un nuovo target test della configurazione usa il runner Node nativo già adottato; nessun generatore runtime o helper generalizzato se bastano Compose e i comandi root.
- Verificare il contenuto catturato con destinatari `.invalid` e marker dedicato, senza scrivere utenti, aziende o inviti reali. Generare e inviare messaggi reali del framework nella sandbox con modelli solo in memoria. Non aprire o consumare i link dei token; non stampare corpi, indirizzi reali o segreti. Rimuovere soltanto le email con marker del test, mai cancellare tutta la casella.
- Configurazione e artifact generati hanno copertura N/A; eventuale logica eseguibile aggiunta va testata e coperta almeno 80%. Test mappati a host/porta/isolamento/pin/credenziali e SMTP/MIME effettivo, più le suite auth e inviti esistenti su testing privato.

### Planned phases

#### Phase 1: immagine, overlay e prove della configurazione

- **Objective:** Collegare la posta nativa a una sandbox sicura e riproducibile, senza nuovo codice applicativo.
- **Planner predictions:** `compose.resendbox.yaml`, `infra/resendbox/` con Dockerfile, package/lock e test Node, piccolo target Make, guida email. PHP, Composer, UI, API e segreti invariati.
- **Proposed steps:** Due ownership separate per file versionati e preparazione privata; test statici/config, build e avvio isolato, prova bind SMTP/HTTP e hardening.
- **Predicted verification:** Root Make test configurazione e test-console-make; build con lock e avvio senza download; SMTP e API lettura, errori e log senza contenuti sensibili.
- **Completion criterion:** Parent legge i file reali e prova il flusso native SMTP su risorse private; nessun delta preesistente o altro repository alterato.

#### Phase 2: regressioni e gate

- **Objective:** Verificare che il trasporto non cambi la sicurezza o il comportamento auth.
- **Planner predictions:** PostgreSQL e PHP testing privati, suite auth/inviti esistenti, messaggi framework catturati senza DML demo; package di review con soli file del task e prove private necessarie.
- **Proposed steps:** Parent esegue i comandi root, ispeziona le MIME catturate senza mostrarne i segreti, controlla precedenza env e isolamento; quality fallback e security primary mirata.
- **Predicted verification:** Tutti i test mappati PASS, copertura N/A per soli dati/config e giustificazione esplicita; eventuali scripts di verifica coperti, nessun test indebolito.
- **Completion criterion:** Deterministic, quality e security PASS prima della promozione.

#### Phase 3: attivazione persistente e cleanup

- **Objective:** Rendere disponibile la casella e cambiare il mailer della demo senza altre modifiche.
- **Planner predictions:** Profilo canonico privato con i soli campi mail e nuovo servizio/rete; control plane, queue e scheduler ricreati; altri sette servizi e dati invariati.
- **Proposed steps:** Backup e confronto config; Root Make con --no-deps e servizi espliciti dopo health ResendBox; prova nuova configurazione e cattura, Browser Use della casella senza token nei report; rimuovere mail e risorse di verifica.
- **Predicted verification:** Servizio ResendBox richiesto lasciato attivo, app healthy, UI/mail API solo loopback e SMTP interno; prove dei sette servizi invariati e dei soli cambi mail; nessun destinatario esterno o DB demo scritto.
- **Completion criterion:** Configurazione persistente corretta, cattura consultabile, risorse test chiuse e limiti di sandbox espliciti.

## Execution ledger

### Ledger rules

Il leader aggiorna questo ledger per fatti materiali. Claims dei writer non sono prove; diff e hash precedenti sono preservati. Tracce escluse dai gate sul codice; manifest del task distingue il nuovo delta dai 66 file UI preesistenti.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-02T09:45:00+01:00: contratto nativo e confini congelati

- **Event:** Baseline convalidata prima di implementare.
- **Planner prediction:** Native SMTP dovrebbe evitare ogni SDK PHP o nuova logica auth.
- **Subagent claims:** Locator e analizzatori confermano trasporto esistente, invarianti email e antecedente ResendBox nel repository vicino; nessuna direttiva prescrive un provider specifico.
- **Orchestrator finding:** Letti config mail/services, Composer, Compose e Make reali, policy contributor e precedente review. La fonte ufficiale documenta SMTP e l'ultima versione 0.5.1; chiavi provider e modifiche al vicino non servono.
- **Independently verified facts:** Sync exit 0; snapshot di 2500 hash e dei dieci servizi in H privato `/home/lorenzo/.cache/envai-resendbox-20261102`. Nessun file eseguibile o runtime modificato.
- **Decision and impact:** Procedere con overlay opt-in e configurazione SMTP, senza npx runtime né esposizione della casella fuori loopback; nessun nuovo endpoint, diritto, segreto o dato utente.
- **Next action:** Delegare implementazione meccanica e preparazione isolata, poi verificare indipendentemente.

#### Checkpoint 2026-11-02T12:44:06+01:00: integrazione e privacy verificate su risorse private

- **Event:** Fasi 1 e 2 implementate e sottoposte alle prove effettive.
- **Planner prediction:** SMTP nativo con overlay e package lock, senza codice PHP o SDK.
- **Subagent claims:** Le prime due deleghe B si bloccano senza scrivere per una confusione tra ruolo operativo e orchestratore. Il fallback C riceve scope operativo esplicito, produce i nove file e le configurazioni private; documentation A scrive la guida.
- **Orchestrator finding:** Verifica del contenuto e degli errori reali, non dei soli claim: corretti due parser di test senza togliere casi; individuati URL vuota incompatibile con Laravel, port mapping ignorato sulla rete interna, token nell'output upstream e file capability Caddy incompatibile con drop ALL. Nessuna modifica al vendor o concessione di capabilities. Sono riutilizzati SMTP e il target Caddy hardened già presenti.
- **Independently verified facts:** Root Make test-resendbox 7/7 senza skip, test-console-make PASS, PostgreSQL/PHP privati con preflight testing, Pest 160 test/1059 asserzioni PASS, build e startup delle due immagini. SMTP reale cattura tre notifiche con User non salvati e recipient invalid; link dei tre flussi verificati e solo i tre ID marker rimossi. Proxy privato: health 200, anonimo e password errata 401, UI compilata e inbox autenticati 200. Sink node/read-only/logging none, proxy 65534/read-only/drop ALL, entrambi healthy.
- **Decision and impact:** Nove file repository nel package, tre configurazioni/wrapper privati, tutti gli altri 2500 hash di baseline invariati. Copertura applicativa N/A perché solo configurazione e riuso nativo; script di verifica V8 316/322 righe non vuote, 98,14%, con metodo esplicito. Nessuna persona, azienda, invito, chiave o email esterna creati.
- **Next action:** Gate indipendenti prima della promozione.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-02T13:00:00+01:00: quality e security PASS

- **Event:** Entrambi i gate chiudono il delta coerente.
- **Planner prediction:** Configurazione, token e ingresso casella verificati prima della demo.
- **Subagent claims:** Quality fallback B PASS; security primary A PASS, senza blocker. Note facoltative: nessun rate limit su Basic Auth privata con password forte e il normale pattern localhost non autenticato dell'overlay generico.
- **Orchestrator finding:** Package `862817114bafec520b919fcddfbddc5971dcbd4f72914f5dd1b98d141992662b` completo di hash, test e prove private. Richiesta VPN esplicita incorporata come variante con autenticazione, non allargamento anonimo della rete.
- **Independently verified facts:** Hash corrispondenti per nove file repository e tre artefatti privati; password e hash restano 0600 e non entrano in sorgenti, argomenti o documenti. Nessuna modifica eseguibile dopo il verdict; nessun push o CI remota.
- **Decision and impact:** Approvata la promozione console-preserving con soli tre app restart e due servizi mail nuovi.
- **Next action:** Aggiornamento canonico con backup, attivazione root e confronto dei servizi.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-02T13:15:54+01:00: demo attiva, prova live e cleanup

- **Event:** Fase 3 completata.
- **Planner prediction:** Attivare il mailer della demo preservando dati e sette servizi estranei.
- **Subagent claims:** C applica il wrapper già revisionato e il merge dei soli campi mail nelle tre app, crea sink e proxy con Root Make --no-deps e verifica i confronti. Backup privati 0600/0700, nessun comando di migrazione.
- **Orchestrator finding:** Letti proof di confronto e configurazione reale: nove MAIL_* sulle tre app, solo rete mail aggiunta, ogni altro campo preservato. Wrapper carica il nuovo file hash passando per i controlli esistenti. Il profilo canonico non dipende da un override temporaneo per restare funzionante.
- **Independently verified facts:** Parent legge HTTP sulla VPN: health 200, UI e inbox anonimi 401, password errata 401, UI compilata e inbox autenticati 200. Confermati binding solo 100.115.67.57:4657 e nessuna porta host del sink. Dodici servizi persistenti healthy, sette ID/immagini/mount/porte/reti invariati, tre sole app ricreate; job ffs-migrate non rieseguito. Config Laravel attiva: SMTP, host resendbox, porta 1025, URL null e credenziali vuote. Root genera le tre notifiche su modelli soltanto in memoria usando il mailer di default della demo, ne verifica le tre catture e rimuove solo i marker, senza DML o invio esterno.
- **Cleanup:** Quattro container testing, tre reti private e volume testing rimossi. Due nuovi servizi mail richiesti lasciati attivi; nessun server di test o tab propria rimane.
- **Decision and impact:** Obiettivo email e successiva richiesta VPN soddisfatti; credenziali disponibili solo nel file privato sul server, non mostrate. Immagini, package e prove di rollback conservati; nessun commit o push.
- **Next action:** Chiusura documentale statica e consegna all'utente.

## Plan-variation ledger

### Variation V-001: dettagli effettivi del trasporto e del runtime

- **Baseline reference:** Fasi 1 e 2, URL vuota, pubblicazione diretta dal sink interno, logging ruotato e Caddy upstream.
- **Discovered evidence:** Parent riproduce Unsupported mail transport con URL vuota, port binding dichiarato ma non attivo su rete interna, testo e token finti in stdout upstream, ed EPERM del binario Caddy con file capability.
- **Decision:** Sentinel Laravel 'null', proxy separato lasciando il sink senza egress, eliminazione dei log di contenuto e riuso del target Caddy che rimuove la file capability. Nessun nuovo SDK, patch vendor, ramo di codice applicativo o aumento di privilegi.
- **Scope and downstream impact:** Configurazioni, due Caddyfile, test rafforzati e un secondo servizio persistente; non più un solo servizio. Health probe e stato dei container sostituiscono le diagnostiche del testo email.
- **Approval:** Correzioni necessarie a rispettare gli stessi requisiti di cattura, isolamento e privacy già accettati. Nessun nuovo diritto o cambiamento delle regole business.
- **Resolution:** Prove private e live PASS nei checkpoint delle fasi 1 e 3; gate chiusi sul delta finale.

### Variation V-002: esposizione VPN esplicitamente richiesta

- **Baseline reference:** HTTP della casella esclusivamente localhost e tunnel SSH per il browser remoto.
- **Discovered evidence:** L'utente chiede successivamente «esponi l admin di resendbox sulla vpn».
- **Decision:** Overlay generico invariato su localhost, variante della demo solo 100.115.67.57 con Basic Auth separata forte; unico bypass exact GET /health senza dati. Il sink rimane interno e senza logging di contenuti.
- **Scope and downstream impact:** Caddyfile.vpn e protezioni testate, password privata 0600 e hash caricato dal wrapper canonico senza stampare o riutilizzare credenziali prodotto.
- **Approval:** Richiesta VPN esplicita dell'utente, con comunicazione preventiva dell'autenticazione protettiva. Nessuna esposizione pubblica o anonima della posta.
- **Resolution:** Auth privata e live 401/200 verificata, security PASS e endpoint finale attivo.

## Closure evidence

### Final outcome

SMTP della demo e casella ResendBox protetta attivi. URL `http://100.115.67.57:4657`, utente admin; password nel solo file server `/home/lorenzo/.cache/envai-resendbox-20261102/runtime/admin.password`. La casella cattura ma non consegna email all'esterno e si svuota al riavvio. Nessuna modifica a utenti, dati, permessi o prezzi.

### Quality and security evidence

Package 862817114bafec520b919fcddfbddc5971dcbd4f72914f5dd1b98d141992662b, quality B e security A PASS, Root 7 test configurazione/test-console-make e Pest 160/1059 PASS. Copertura produzione N/A per configurazione; verifica V8 98,14% sulle righe non vuote dello script di test. Tre catture SMTP valide sia private sia live, challenge autenticazione provata, sette servizi preservati e risorse test rimosse. Sole note Markdown di chiusura dopo il gate, con controlli statici e nessun cambio eseguibile.

### Operation record

[Email e casella ResendBox sulla VPN](../operations/2026-11-02-resendbox-email.md).
