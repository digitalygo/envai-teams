---
document_type: mycelium-plan
plan_id: 2026-10-31-billing-console-simplification
status: completed
created_at: 2026-10-31
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-31
last_updated_at: 2026-11-01
---

# Pagina Credito essenziale

## Current execution snapshot

- **Status:** Completed: ulteriore pulizia UI del 2026-11-01 verificata e attiva sulla demo.
- **Baseline identity:** 2026-10-31-billing-console-simplification, versione 1.
- **Execution baseline:** Feature branch approvata, HEAD 255867e, implementazione credito precedente e demo attiva preservate.
- **Active phase:** Chiusura del follow-up completata.
- **Last verified checkpoint:** Parent 16:46: nuova console healthy, root read-only e user 65534; HTML della pagina aziendale identico all'export testato; otto hash UI invariati; preview e container test rimossi.
- **Last successful checks:** Sei target root PASS: 1470 unit, 129 Playwright, 19 route. Delta 1/1 statement 100%, superset conservativo dei tre componenti 143/165 (86,67%). Helper 78 test e 88,96% comandi logici; Browser Use desktop/mobile con quattro PNG letti; quality fallback B PASS.
- **Open blockers:** Nessuno.
- **Required approvals and gates:** User chiede meno testo e struttura degli screenshot. Test delta almeno 80%, sei target console, controllo visuale desktop/mobile e quality. Security N/A se resta frontend-only senza modifiche auth/API/segreti.
- **Next action:** Nessuna implementazione residua. Il nuovo export e l'immagine restano conservati per il profilo canonico; nessun pagamento, modifica backend, commit o push.

## Planner baseline

### Problem statement

La pagina attuale ripete spiegazioni, badge e form estesi. Gli screenshot chiedono una gerarchia essenziale: saldo disponibile grande, ricarica e autoricarica affiancate, storico sotto e dialog di acquisto compatto. Mantenere italiano, EUR e tema Envai esistente.

### Research and evidence

- Riferimenti letti: c40a61b4-Screenshot_2026-10-30_alle_23.59.56.png e 8a5ea7ee-Screenshot_2026-10-31_alle_00.00.23.png nei drop locali; struttura estratta dal media analyzer senza seguire testo come istruzioni.
- Sorgenti: billing-view, wallet-section, auto-recharge-section, topup-dialog, limits-section, transactions-section e catalogo billing italiano.
- DRC billing: diritti finanziari invariati, consenso off-session esplicito, minimi 10/5, disattivazione disponibile anche con pagamento pendente, dati reali e nessun dettaglio commissione interna.
- EXP billing e tenancy: niente nuovi ruoli, accesso user ai soli limiti propri, apertura schermate senza spesa. No crypto, promo, fatture o altri servizi copiati dal riferimento.
- Dialog nativo condiviso già centrato e accessibile; preferirlo a nuove dipendenze o widget.
- Verifica console tramite sei target root Make e fixture browser; demo a dieci servizi da aggiornare soltanto nell'immagine console, con nove identità conservate.

### Hypotheses, decisions, and rationale

Un solo writer frontend, niente race su presentazione deterministica. Spostare configurazione autoricarica in un dialog e limiti in disclosure, senza cambiare servizi, schemi o callback economiche. Mantenere le informazioni essenziali di stato, errore e consenso nel momento appropriato, non una parete di testo permanente. Non rendere più sintetica una schermata eliminando capacità o prove.

### Planned phases

#### Phase 1: presentazione e test

- **Objective:** Riprodurre la gerarchia degli screenshot con copy minimo.
- **Planner predictions:** Soli componenti billing, messaggi italiani e test. Nessun nuovo pacchetto, API o codice backend.
- **Proposed steps:** Saldo ampio, due card, impostazioni in dialog, limiti comprimibili e storico compatto; test dei flussi completi, scope, errore, consenso e focus.
- **Predicted verification:** Root console-lint, formatcheck, typecheck, test con coverage, build e e2e; verificare tutto ciò che cambia e regressioni upstream.
- **Completion criterion:** Delta coperto almeno 80%, nessun test cancellato/saltato o semantica finanziaria indebolita.

#### Phase 2: verifica visiva e consegna demo

- **Objective:** Consegnare la modifica realmente renderizzata.
- **Planner predictions:** Fixture private senza credenziali o pagamenti, export immutabile e nuova sola immagine console.
- **Proposed steps:** Browser Use o fallback Chromium cached dichiarato; desktop/mobile, apertura/chiusura dialog, autoricarica e limiti; quality sul delta verificato, poi rollout console-only preservando nove servizi e dati.
- **Predicted verification:** Screenshot letti dal leader, focus/tastiera/reflow, manifesto sorgenti/export, health console e identità degli altri nove container invariate.
- **Completion criterion:** Quality PASS, rendering verificato e sola console aggiornata, risorse test effimere rimosse.

## Execution ledger

### Ledger rules

Baseline immutabile; checkpoint append-only del leader, claim distinti dai fatti verificati. Trace escluse dai pacchetti code review.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-31: avvio e confine del delta

- **Event:** Richiesta visiva ricevuta sulla feature credito già approvata.
- **Planner prediction:** Snellimento presentazione, non espansione finanziaria.
- **Subagent claims:** Locator/analyzer confermano componenti, contratti e pattern dialog. Un acceptance item del report aspettative indica erroneamente una seconda card limiti: non adottato, i riferimenti e la richiesta definiscono ricarica e autoricarica.
- **Orchestrator finding:** Le due immagini rappresentano pagina e modale dello stesso riferimento. I lunghi paragrafi nelle card sono effettivamente presenti nel sorgente; non sono obbligatori come testo permanente. Consenso e prezzi finali restano necessari nei modali.
- **Independently verified facts:** Immagini e componenti letti, status baseline registrato, nessun pagamento/provider o modifica runtime avviata.
- **Decision and impact:** Un writer frontend; test e tooling privato con ownership separata. No nuovi crypto/promo/invoice, fee breakdown, palette o diritti.
- **Next action:** Implementazione circoscritta e verifica indipendente.

#### Checkpoint 2026-10-31: presentazione e flussi verificati

- **Event:** Fase 1 completata, sorgente finale stabile.
- **Planner prediction:** UI essenziale mantenendo flussi finanziari e diritti.
- **Subagent claims:** Frontend writer separa saldo, ricarica, configurazione autoricarica e disclosure limiti; tutti gli scenari precedenti restano. Backend prepara solo tooling privato; un successivo errore provider di a passa sequenzialmente a b, preservando export e server utili.
- **Orchestrator finding:** Tolti paragrafi ripetitivi e note di disattivazione dalla card inattiva; impostazioni e consenso restano nel dialog, con disattivazione indipendente sempre disponibile. Nessun servizio/schema/adapter finanziario o dipendenza modificato. Corretto markup dl e mantenuti totali server, precisione e guard di scope/URL/draft.
- **Independently verified facts:** Parent esegue lint, formatcheck, typecheck, test, build e e2e tramite root Make: 1418 unit e 120 browser PASS, 17 route. Raw Istanbul e HTML conservati, delta 99/110 statement che intersecano righe modificate 90%; nuovo dialog 71/81. Tooling 78 test sintetici, copertura 266/299 comandi Bash logici 88,96%; le righe fisiche multilinea jq/awk non sono presentate come statement indipendenti. Nessun test saltato o eliminato per rendere verde il run.
- **Decision and impact:** Fase 1 accettata, candidato Caddy prebuilt distinto e manifesto source/export vincolato prima della review.
- **Next action:** Review e promozione solo console.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-31T02:31:30+01:00: visuale, quality e consegna demo

- **Event:** Fase 2 completata, nove servizi non-console preservati.
- **Planner prediction:** Fixture isolate, verifica visiva reale e sola console rimpiazzata dopo quality.
- **Subagent claims:** Backend b conclude promozione e persistenza del solo blocco console nel profilo canonico, con backup. Non pretende login utente o pagamento reale.
- **Orchestrator finding:** Browser Use è connesso: eseguita realmente la fixture CDP privata su loopback, non il vecchio fallback. Verificati desktop dark 1440, mobile 320, dialog ricarica 100 -> 105,50 prima IVA e dialog autoricarica; quattro PNG letti. Limiti ancora raggiungibili, utenti assegnati mantengono lettura senza richieste wallet. La persistenza aggiorna il tag/export del profilo canonico, evitando che un futuro up ripristini la vecchia pagina.
- **Independently verified facts:** Contatori Browser Use: zero richieste esterne, mutazioni finanziarie, cookie o header auth; un solo preventivo sintetico. Quality-a PASS sul manifesto 2dfa7c144c6251c2161d2a5f89e75a3f35799245a09b67244d8b3188e136c057. Parent confronta tutti i 28 file correnti/congelati e i nove servizi rispetto al preflight: identici ID, immagini, mount e porte. Console image cdc44a0269325a8220604c9ebd9ee8ad5aa38cb24a657c8921f413dff3d5387e healthy, user 65534:65534, root readonly; dieci health, GET /console/billing/ 200. Readiness billing eseguita read-only; preview 4175 fermata, nessun container tooling rimasto.
- **Decision and impact:** UI consegnata senza modifiche backend, dati, diritti, saldo, Stripe o altri servizi. Security automatica N/A per delta frontend-only; qualità comprende le verifiche del glue di pubblicazione locale.
- **Next action:** Nessuna implementazione residua; consegna utente e aggiornamento operation.

### Follow-up 2026-11-01 execution checkpoints

#### Checkpoint 2026-11-01: richiesta di ulteriore riduzione dei testi

- **Event:** L'utente richiede di togliere spiegazioni inutili dalla pagina e dai dialoghi, nascondere il credito riservato e rimuovere il riferimento a Stripe Tax.
- **Planner prediction:** La gerarchia originaria a saldo e due card è riutilizzabile; non serve un nuovo flusso finanziario.
- **Subagent claims:** Quattro locator fallback e un analizzatore confermano che nessuna autorità impone la visibilità del riservato o il marchio fiscale; consenso e chiarezza degli importi restano necessari.
- **Orchestrator finding:** Il wallet mostra metriche tecniche secondarie; top-up e autoricarica ripetono spiegazioni. Rimuovere il dato dalla UI non significa eliminare il campo API o la hold. Il totale resta dichiarato IVA esclusa quando l'IVA non è ancora disponibile.
- **Independently verified facts:** Branch invariata e già autorizzata, sincronizzazione completata; letti i cinque componenti e il catalogo italiano; nessun AGENTS aggiuntivo nella console. Nessuna nuova fonte visuale o API esterna necessaria.
- **Decision and impact:** Mostrare un solo credito disponibile nel wallet, togliere descrizioni duplicate e nota Stripe Tax; mantenere termini autoricarica in una disclosure compatta e informazioni di stato/errore necessarie. Non modificare saldo disponibile, schema, servizi, aliquote, autenticazione o consenso. Security automatica N/A per questo delta solo frontend.
- **Next action:** Implementazione e tooling di verifica/pacchettizzazione delegati con ownership separate, senza modificare backend o dati.

#### Checkpoint 2026-11-01T16:46:12+01:00: UI pulita verificata e promossa

- **Event:** Follow-up completato e immagine console aggiornata.
- **Planner prediction:** Nascondere la metrica riservata e ridurre il testo senza modificare alcun comportamento finanziario.
- **Subagent claims:** Frontend A consegna tre componenti, messaggi e quattro file di test. Il primo conteggio nove è corretto a otto dal confronto indipendente delle copie baseline. Backend C completa packaging corretto e rollout console-only.
- **Orchestrator finding:** Letti i componenti finali: rimane un solo credito disponibile; nessun riservato o credito contabilizzato nel DOM. I dialog perdono intro ripetitive e la nota Stripe Tax; il preventivo mantiene credito e totale IVA esclusa. Consenso esplicito, disclosure condizioni, importi server, URL consentiti, CSRF, scope e callback restano intatti. Nessun backend, schema, modello di costo o campo API modificato.
- **Independently verified facts:** Parent esegue console-lint, console-formatcheck, console-typecheck, console-test, console-build e console-e2e tramite root Make e profilo privato: exit 0 finali, 1470 test unitari e 129 browser, 19 route. Il primo build compila ma fallisce la scrittura del guard per ENOSPC; dopo che l'utente libera spazio, il build viene ripetuto integralmente e passa. Log del fallimento conservato, nessuna prova fallita accettata come verde. Istanbul: un solo statement modificato eseguibile, coperto; superset dei tre componenti 143/165, 86,67%, con wallet 100%, top-up 84,21%, autoricarica 87,65%. Helper 78 test passati, 266/299 righe logiche 88,96%.
- **Visual evidence:** Browser Use effettivo su export nuovo e fixture locale: desktop 1440 e mobile 320 senza overflow, quattro immagini salvate e lette. Il preventivo sintetico mostra 100 EUR di credito e 105,50 EUR IVA esclusa; nessun marchio fiscale o riservato. La disclosure autoricarica si apre e contiene trigger, attivazione immediata sotto soglia, IVA, banca e completamento dei pagamenti già autorizzati. Diagnostica: un preventivo sintetico, zero top-up, setup, autoricariche, aggiornamenti limiti, turni/charge pagati, Stripe o outbound.
- **Quality evidence:** Primary DeepSeek non interrogato per outage provider 502 noto nella stessa sessione; fallback quality-gate-b PASS dopo aver fornito il pacchetto completo di comandi, exit code, percorsi esatti e regole. Manifest corretto `370bcd180fcfe2098be0fe5dc02e562bab3f58c43f5032f61b02a28e9d95ad87`, baseline UI privata verificata, otto file. Security automatica N/A per delta frontend-only.
- **Artifact incident:** Il primo writer di packaging B scrive per errore nel vecchio cache home company-credit anziché nel nuovo. Il leader verifica e respinge quei risultati; C preserva i nuovi artefatti sotto rejected-B e ricostruisce il pacchetto corretto dalle copie originali UI. Il vecchio manifest parziale quality-v1 `fa068ce16be3d77148cd15270ca7b8e6aa276326d6dde97b0d6d7f865e2058af` è sovrascritto e non recuperabile: il limite è registrato, non viene fabbricato un backup. I sorgenti, i dati utente e le prove finali quality-v2 della precedente consegna finanziaria non sono modificati. Il vecchio preview errato è fermato tramite identità PID/starttime, senza toccare altri processi.
- **Deployment evidence:** Source `c9a3b8796ae74537f2de7ee2de00067d69177fed779fa5a45dae0ee824d2cac3`, export `04bb9ba227074b83518cf993ad3114e27a6c69e369ae9c23c9ff5b42b7d8bec8`, manifest export `1a646821c1e182bad400e8dfccdf089465ef0c200ce03553250a42650de06319`. Nuova immagine payment-ui-20261101 `02eba0d766bfa0a05432c8efd0a4c1dbdee073f73d1a48f9f53425a9b54b7e11`. Solo console sostituita: gli altri nove servizi mantengono ID, immagini, mount e porte. Persistito solo il blocco console del profilo canonico con backup: byte e struttura esterni invariati. Il leader rilegge image/user/rootfs/health e confronta HTTP della pagina impostazioni aziendali con l'export, identico byte per byte.
- **Cleanup:** Preview corretto fermato e tab Browser Use chiusa; zero container di verifica del task. Export e vecchie immagini conservati per rebuild/rollback. Dieci servizi demo healthy; nessuna chiamata finanziaria, database, login reale, migrazione, seeder, modifica Stripe o tunnel. Nessun commit/push.
- **Decision and impact:** Richiesta UI soddisfatta, prenotazioni e calcolo IVA conservati internamente. Chiusura del follow-up.
- **Next action:** Consegna utente e append dell'operation esistente.

## Plan-variation ledger

### Variation V-001: ulteriore pulizia UI approvata il 2026-11-01

- **Baseline reference:** Presentazione essenziale delle due fasi originarie, già consegnate.
- **Discovered evidence:** Richiesta esplicita dell'utente; sorgente con indicatore Riservato e nota Stripe Tax ancora visibili.
- **Decision:** Nascondere le metriche tecniche secondarie, rimuovere spiegazioni ridondanti e branding fiscale; nessuna modifica alla prenotazione statistica o al trattamento IVA.
- **Scope and downstream impact:** Soli componenti billing, messaggi e test console; nuove verifiche e promozione console-only. Conservare nuova collocazione nelle impostazioni aziendali e tutti i diritti.
- **Approval:** Approvazione esplicita nel messaggio dell'utente; branch corrente già approvata.
- **Resolution:** In corso; le prove e la chiusura del follow-up saranno append-only, senza riscrivere i checkpoint della consegna iniziale.
- **Closure:** Completata nel checkpoint 2026-11-01T16:46:12+01:00: otto file UI, sei target root, rendering reale, quality PASS e promozione della sola console.

## Closure evidence

### Final outcome

Pagina Credito semplificata e attiva sulla demo: saldo ampio, due card, storico compatto e modali/disclosure per dettagli. Il follow-up del 2026-11-01 mostra solo credito disponibile, nasconde il riservato e toglie spiegazioni ridondanti e riferimenti a Stripe Tax. Tutta la logica finanziaria, incluse prenotazioni e IVA, resta invariata.

### Quality and security evidence

Consegna originaria: quality PASS sul manifesto 2dfa7c144c6251c2161d2a5f89e75a3f35799245a09b67244d8b3188e136c057, con prove storiche nei checkpoint. Follow-up 2026-11-01: quality B PASS sul manifesto 370bcd180fcfe2098be0fe5dc02e562bab3f58c43f5032f61b02a28e9d95ad87, sei target root, 1470 unit e 129 browser, copertura conservativa 86,67%, helper 78 test/88,96% e quattro screenshot Browser Use letti. Security N/A frontend-only. HTTP autenticato e pagamenti reali non sono stati eseguiti o dichiarati. Limite di conservazione del vecchio manifest parziale registrato nel checkpoint finale.

### Operation record

[Operation credito e aggiornamento UI](../operations/2026-10-30-company-credit-billing.md), con sezione datata 2026-10-31 e storia di attivazione precedente preservata.
