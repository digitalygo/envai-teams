---
document_type: mycelium-plan
plan_id: 2026-11-01-console-onboarding-and-company-settings
status: completed
created_at: 2026-11-01
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-01
last_updated_at: 2026-11-02
---

# Registrazione, menu utente e impostazioni aziendali

## Current execution snapshot

- **Status:** Completed, UI verificata e attiva sulla demo autorizzata; consegna email reale non provata.
- **Baseline identity:** `2026-11-01-console-onboarding-and-company-settings`, versione 1.
- **Execution baseline:** `527fbfd763f8a22bc9c3f0492f123eeaab2f19d7`, `feature/user-company-projects`, confermata dall'utente e sincronizzata al suo upstream.
- **Active phase:** Chiusura completata dopo pubblicazione e cleanup.
- **Last verified checkpoint:** Parent 2026-11-02T03:16:03+01:00: cinque pagine HTTP identiche all'export, console healthy e hardened, profilo canonico aggiornato, nove servizi preservati, risorse test rimosse e tab chiuse.
- **Last successful checks:** Sei target console root, 1597 unit, 154 Playwright, 160 Pest con 1059 asserzioni, Pint 2 file, delta 639/682 righe (93,70%), quality B PASS, security A PASS, Browser Use desktop/mobile e image build verificati.
- **Open blockers:** Nessuno sul delta. La demo usa il mailer array: consegna email e verifica account tramite posta reale richiedono un trasporto email configurato, fuori da questa verifica.
- **Required approvals and gates:** Richiesta UI e branch approvate. Nessun nuovo ruolo, endpoint, schema, invito reale, registrazione reale sulla demo, reset, seed, pagamento, commit o push implicito. Test e copertura delta almeno 80%, business logic frontend almeno 90%, sei target console root, browser desktop/mobile, quality indipendente e security mirata al link auth backend.
- **Next action:** Nessuna implementazione residua; configurazione della consegna email soltanto con un incarico separato. Nessun commit o push implicito.

## Planner baseline

### Problem statement

L'utente richiede il toggle mostra/nascondi password nel login, una pagina di registrazione, Account e Impostazioni azienda accessibili dal nome utente in basso, gestione degli invitati nelle impostazioni aziendali e una voce Fatturazione distinta per credito, ricariche e storico.

### Research and evidence

- Le API Laravel esistono: registrazione pubblica e da invito, verifica email, forgot/reset password, accettazione autenticata, elenco/creazione/revoca/reinvio inviti. Non servono nuovi endpoint né migrazioni.
- Registrazione pubblica crea utente, azienda e membership admin in una transazione; nessun progetto, risorsa o chiave. La registrazione da invito crea solo profilo e membership nell'azienda invitante. Entrambe rispondono con la risorsa utente e aprono la sessione.
- Gli inviti sono aziendali, admin/super admin, paginati e privi del segreto nelle risposte. Il reinvio ruota il token; revoca e reinvio agiscono solo su pending, con i rifiuti di stato esistenti. Il browser non assegna progetti o nuovi poteri.
- La notifica usa un frammento `#token`, ma il fallback configurato punta a `/invitations/accept`, mentre la console statica vive sotto `/console`. Occorre un adeguamento minimo del fallback alla nuova pagina, senza sostituire override espliciti o introdurre alias edge.
- `ProjectProvider` permette una pagina company-scoped con zero progetti usando `projectScoped=false`; resta obbligatorio fallire su company esplicitamente sconosciuta. Le chiavi query possono avere il solo company scope e l'identità umana.
- Login, CSRF e sessione già esistono; il menu utente attuale è una card statica con logout. Non esiste una libreria dropdown. Native dialog e navigation guard sono riutilizzabili senza dipendenze nuove.
- Le autorità attuali escludono le nuove pagine salvo richiesta separata: questa richiesta è l'approvazione esplicita dell'estensione, da registrare preservando la storia della consegna tenancy.
- Il runner console-tooling standard non monta e2e; la verifica formatter deve utilizzare il runner console-e2e con i sorgenti reali, come provato nella correzione CI precedente.

### Hypotheses, decisions, and rationale

#### Ambito e interfacce

Task medium+: nuova superficie di accesso e inviti, dati personali, navigazione condivisa e config auth. Nessuna modifica ai diritti o alle regole economiche. Tre writer frontend indipendenti, un writer backend per l'adattamento meccanico del link, un writer documentale. Nessuna race backend: non esiste una scelta algoritmica o architetturale variabile da confrontare.

- Auth writer: mostra/nascondi password accessibile, pagina `/register`, percorso `/invitations/accept`, servizi e form auth, namespace e test auth. Il link di registrazione è nel login. Toggle inizialmente nascosto, pulsante non-submit, etichetta e stato accessibili, autocomplete e paste invariati.
- Shell writer: menu sul pulsante utente in basso, con Account, Impostazioni aziendali ed Esci; navigazione primaria separata Fatturazione. Keyboard, Escape, click esterno, focus return, dirty guard e logout restano funzionanti. Nessun link Account o Impostazioni azienda duplicato nel menu principale.
- Company writer: `/settings/company`, invitati con elenco paginato, crea, reinvia e revoca confermata; stati loading/empty/error, ruoli user/admin soltanto, scope verificato e modulo protetto dalle risposte tardive. Breadcrumb e titolo Fatturazione sono distinti dai settings; credito, quote, consenso, IVA e limiti restano invariati.
- Fatturazione mantiene il percorso `/settings/company/billing` e i bookmark esistenti. La nuova voce primaria è aziendale e amministrativa. Non è un nuovo wallet personale né un permesso per gli utenti ordinari.

#### Registrazione e segreti

- Campi pubblici: nome, email, azienda, password e conferma, conformi alla validazione Laravel. Dopo registrazione pubblica si apre Account con verifica email, senza fabbricare progetti, chiavi o chiamate pagate. Verifica e recupero password API esistenti soddisfano il prerequisito della direttiva; questo task non aggiunge MFA/SSO o pagine di reset non richieste.
- L'accettazione dell'invito è necessaria a rendere usabile la gestione richiesta. Token da frammento, catturato in memoria e rimosso dall'indirizzo; mai query, storage persistente, chiave cache, log o testo del DOM. Nessuna accettazione automatica al caricamento.
- Chi ha già un account accede e accetta esplicitamente senza perdere il token in un redirect. Chi è nuovo usa `register-from-invitation`, senza company_name o nuova azienda. Il backend decide corrispondenza email, stato e scadenza. Una risposta 409 account esistente non attiva un fallback a registrazione pubblica.
- CSRF e cookie same-origin in ogni mutation, nessun bearer. Password e token non finiscono nei dati persistenti di query/mutation; mantenere lo stato effimero e ripulire segreti a successo, smontaggio e cambio sessione. Nessun retry automatico di registrazione, accettazione o invito.
- Gli inviti richiedono azienda admin/super admin verificata, non un progetto. Prima della conoscenza del ruolo e su errori/401/403/404 non mostrare vecchi dati o lanciare mutations; cambiare azienda/sessione scarta draft e callback precedenti.

#### Verifica e rilascio

- Nessun asset, palette o dipendenza nuova; riusare Lucide, design token e messaggi italiani concisi in sentence case.
- Nuovo H privato, dipendenze condivise solo lettura, prove e export non sovrascrivono i precedenti. Nessun helper eseguibile nuovo se i profili già verificati e dichiarazioni Compose bastano.
- Test frontend: toggle e tastiera, validazioni/CSRF/errori/retry, tutti i flussi di signup e invito con fixture sintetiche; revoca/reinvio/rate limit, ruoli, paginazione, scope e stale response; menu, navigazione protetta, assenza di duplicati e finanze invarianti.
- Test backend: fallback del link e override, frammento sicuro e regressioni auth/inviti su PostgreSQL testing isolato, senza SMTP/provider reali.
- Browser Use deve aprire il nuovo export con fixture private, non registrare persone né inviare inviti reali. Verificare login/registrazione, menu utente, invitati e Fatturazione a desktop e 320px, salvando screenshot e leggendo quelli significativi.
- Promozione della console solo dopo prove e gate. Propagare esclusivamente la config del link necessaria se il runtime backend usa uno snapshot, senza cambiare dati, credenziali o altre impostazioni. Nessuna verifica di consegna email reale viene dichiarata.

### Planned phases

#### Phase 1: autorità e sviluppo separato

- **Objective:** Implementare le superfici richieste senza confondere onboarding, progetto e finanza.
- **Planner predictions:** Pagine e servizi auth, menu footer, company settings, adattamento minimo config link, test e quattro documenti di governance.
- **Proposed steps:** Contratto congelato, documentazione dell'approvazione, implementazioni per ownership separate.
- **Predicted verification:** Lettura dei delta, nessun nuovo endpoint/schema/ruolo e nessuna sovrapposizione dei writer.
- **Completion criterion:** Funzionalità coerenti con API reali, sorgenti lette dal leader e pronte alla verifica indipendente.

#### Phase 2: test e gate

- **Objective:** Provare i flussi, l'isolamento e l'assenza di regressioni.
- **Planner predictions:** Sei target console, Pest mirati isolati, copertura e package review con hash.
- **Proposed steps:** Eseguire i comandi root, correggere con deleghe ristrette, ripetere test e quality sul delta invariato più correzioni; security mirata alla superficie auth/config.
- **Predicted verification:** Copertura delta almeno 80% e logica frontend almeno 90%, nessun test eliminato o saltato, formatter vede e2e, no chiamate reali.
- **Completion criterion:** Deterministic pass, quality PASS e security PASS per il delta core, prove conservate.

#### Phase 3: verifica visuale e demo

- **Objective:** Verificare l'usabilità reale e consegnare l'export testato.
- **Planner predictions:** Fixture privata per Browser Use, immagine console hardened e promozione limitata.
- **Proposed steps:** Desktop/mobile e tastiera, rimozione fixture e risorse test, build/controllo immagine e cambio console con preservazione degli altri servizi; adeguamento config link solo se necessario.
- **Predicted verification:** Screenshot letti, nessun overflow, token nascosto, DOM e percorsi corretti, HTML runtime corrispondente all'export, salute demo e dati preservati.
- **Completion criterion:** UI richiesta disponibile senza segnalazioni bloccanti, risorse effimere rimosse e limiti espliciti sulla consegna email.

## Execution ledger

### Ledger rules

Baseline immutabile, checkpoint materiali append-only. Le affermazioni dei writer non sono prove. Il leader conserva comandi, outcome, copertura, hash e limitazioni; trace escluse dalle review del codice.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-01T21:43:00+01:00: contratto e confini verificati

- **Event:** Baseline e interfacce accettate prima dei writer.
- **Planner prediction:** Riutilizzare API esistenti con estensione UI e minimo adattamento del link.
- **Subagent claims:** Quattro locator, analizzatori e pattern confermano API, diritti e assenza delle nuove pagine; suggeriscono una operation distinta dal ledger finanziario.
- **Orchestrator finding:** Letti action/request/resource auth e inviti, route, notifica e config, servizi frontend, scope provider e shell. Il frammento è già il formato backend; il fallback senza `/console` richiede correzione. L'accettazione di invito non deve creare un'altra azienda.
- **Independently verified facts:** HEAD 527fbfd, branch approvata, sync exit 0, soli telemetria e binario non tracciati preesistenti. Autorità complete lette e prerequisiti auth già implementati. Nessun codice o runtime cambiato prima del checkpoint.
- **Decision and impact:** Procedere con ownership separate; config backend è adattamento meccanico senza endpoint o schema nuovi. Estensione delle autorità limitata alla richiesta esplicita, no governance finanziaria nuova.
- **Next action:** Implementazioni delegate e preparazione delle verifiche private.

#### Checkpoint 2026-11-02T02:15:40+01:00: funzionalità e test combinati verificati

- **Event:** Fasi 1 e 2 completate, verifiche combinate e correzioni ristrette.
- **Planner prediction:** Tre ownership frontend separate, config link minima e API invariate.
- **Subagent claims:** Auth A, shell B e company C consegnano i rispettivi moduli; backend B aggiorna fallback e test, documentation A allinea quattro autorità. Le prime affermazioni di completezza dei writer non vengono accettate come prove.
- **Orchestrator finding:** Le prime esecuzioni mostrano errori concreti in lifecycle React, export di un tipo, test asincroni, gestione login inline e un confine Server/Client di pagina. Correzioni delegate ai membri successivi preservano le parti valide. I vecchi test finanziari sono aggiornati al nuovo titolo senza togliere asserzioni. Il test che impedisce identità nel build statico è mantenuto: il placeholder identico al nome fixture viene sostituito, non il controllo di privacy.
- **Independently verified facts:** Parent esegue realmente tutti i target root. Lint, formatter con E2E montati, typecheck e build passano; 1597 test unitari in 87 file e 154 Playwright passano. Il nuovo test delle tre route esercita i wrapper reali, tutti coperti al 100%. Pest in PostgreSQL privato passa 160 test/1059 asserzioni e Pint due file. La copertura delta è 639/682 righe, 93,70%, con tutti i file UI modificati eseguibili oltre 80% e logica di servizio auth/inviti al 100%.
- **Decision and impact:** Nessun requisito, diritto, endpoint o schema modificato. Private runner corretto per cache e sessioni su tmpfs, senza mutare vendor o dati della demo. Frame di runtime verificato e pronto al review gate.
- **Next action:** Giudgment indipendente, verifica visuale e promozione limitata.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-02T02:45:15+01:00: gate e proof package

- **Event:** Quality e security chiuse sul delta verificato.
- **Planner prediction:** Package con hash e test mappati, niente approvazione basata sui soli claim.
- **Subagent claims:** Quality fallback B restituisce PASS; security primary A restituisce PASS sulla superficie auth/config/inviti con due note non bloccanti su ref in memoria e override hash-router non supportato.
- **Orchestrator finding:** Controllati sorgenti e diff reali: 66 file di codice, test, messaggi e autorità, senza tocchi estranei, nuove dipendenze, salti o indebolimenti dei test. Il fallback quality rispetta l'outage DeepSeek già verificato nella stessa sessione.
- **Independently verified facts:** Manifest `95f361d187bd0b4787b1c3e74514a432b5c144161efb78100eca94675ef9517a`, copie e log in H privato. Helper onboarding nuovo 95,72% e server 86,67% eseguiti dal parent tramite Make; lifecycle e sette script di pubblicazione byte-identici agli originali già verificati. Due warning ESLint preesistenti restano fuori delta; vecchi wrapper app non modificati a copertura zero non sono inclusi nella metrica.
- **Decision and impact:** Cursore quality avanzato sul package; nessuna modifica eseguibile successiva. Chiusura Markdown esclusa dalla review del codice, con controlli statici dedicati.
- **Next action:** Promozione console-only e prova dei pin persistenti.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-02T03:16:03+01:00: rendering, promozione e cleanup confermati

- **Event:** Fase 3 completata e demo aggiornata.
- **Planner prediction:** Browser Use reale, export immutabile, un solo servizio sostituito e nessuna mutation reale per testare onboarding.
- **Subagent claims:** Backend B prepara e promuove il profilo; il primo handoff confonde il manifest dei 66 file modificati con quello dei 331 file console completi. Il leader chiarisce la distinzione, senza accettare un check saltato. Il primo risultato non persiste il profilo canonico; il leader lo verifica e fa completare la sola sostituzione del blocco console con backup.
- **Orchestrator finding:** Browser Use vero in una sessione isolata, desktop 1440 e mobile 320, mostra toggle funzionante, registrazione, menu Account/Impostazioni aziendali/Esci, invitati senza progetti e Fatturazione senza riservato; Enter apre il menu, Escape torna al trigger. Sette PNG salvati e quattro letti. Il timeout iniziale screenshot nella vecchia sessione viene conservato come limite del tentativo, poi risolto con sessione nuova; non è una prova accettata del rendering.
- **Independently verified facts:** Contatori fixture tutti zero per richieste esterne, SMTP, registrazioni, inviti, membership, Stripe e paid turn reali. Fonte completa `70e4cba971f9e2f18a978b2a17de75ca8dc54e400343dfb33c40953858583f27`, export `06b5a2a8d3acba60f8e0963971cfdcf9cf04f252ce78f2d96a54e4673b8e1432`, immagine attiva `08895b955a4be55f37139bba76ae53c2d4f8595805600006aad9a26eb53478e9`, container `037c31ee5c90aa20cdf644706684c83835785f74850d353adab167266ad7286c`, 65534:65534, rootfs read-only e healthy. Parent legge HTTP 200 e confronto byte-identico per login, registrazione, accettazione, impostazioni e fatturazione. Il confronto di promozione preserva nove altri servizi, comprese immagini, mount e porte. La config canonica punta al nuovo export e tag con valori risolti, contenuto esterno invariato e backup 0600.
- **Limitazione verificata:** Il backend monta già il repository corrente read-only e non richiede riavvio. Il metadata-only PHP conferma il link invito corretto ma `mail.default=array`: la demo non consegna email. Nessun dato utente è stato creato per provare signup o inviti reali.
- **Cleanup e collaterali:** Tutti i container, volume e rete privati del task, anteprima e tab proprie sono rimossi/chiusi; dieci servizi demo healthy. Un nuovo `/home/lorenzo/INFRA.md` estraneo, creato dalla delega, è respinto e rimosso solo dopo verifica dell'hash e dell'assenza di modifiche utente. Nessuna modifica fuori scope rimane.
- **Decision and impact:** Richiesta UI soddisfatta; consegna email non dichiarata, configurazione SMTP separata. Nessun commit, push, pagamento, reset, seed o modifica dei diritti della demo.
- **Next action:** Chiusura documentale e consegna all'utente.

## Plan-variation ledger

### Variation V-001: integrazione e proof di runtime

- **Baseline reference:** Fasi 1 e 2 prevedevano adattamenti di pattern già esistenti senza modificare policy.
- **Discovered evidence:** I primi test combinati e il build individuano difetti di integrazione e fixture, non mancanze del backend. Il primo runner presenta errori solo di cache/scratch read-only; un export statico espone un placeholder uguale all'identità fixture.
- **Decision:** Correzioni delegate e verifiche ripetute, conservando casi e prove fallite; nessun waiver. La nuova smoke suite delle tre route chiude la copertura dei wrapper senza cambiare il prodotto.
- **Scope and downstream impact:** Test aggiuntivi e configurazioni private minime. Il freeze originario rifiuta correttamente il nuovo file di test; il leader prova che la differenza è soltanto quella, archivia il vecchio freeze e aggiorna il manifest. I byte dell'export validato non cambiano.
- **Approval:** Coperto dalla richiesta iniziale; nessuna variazione dei diritti, prezzi o risultati richiesti.
- **Resolution:** Checkpoint finali delle fasi 2 e 3, tutti i gate richiesti PASS.

## Closure evidence

### Final outcome

Toggle password, registrazione, flussi da invito, menu footer, gestione inviti aziendali e voce Fatturazione sono implementati e attivi sulla demo autorizzata. Nessun endpoint, ruolo, schema o regola economica nuovi. La consegna email reale resta non verificata: il mailer della demo è array e richiede un trasporto configurato prima di usare le email con destinatari reali.

### Quality and security evidence

Quality B e security A PASS, manifest 95f361d187bd0b4787b1c3e74514a432b5c144161efb78100eca94675ef9517a, 1597 unit, 154 E2E, 160 Pest/1059 asserzioni, Pint due file, delta 93,70%, sette screenshot e cinque risposte HTTP confrontate. Sole chiarificazioni Markdown dopo il gate: test eseguibili e copertura N/A, sorgenti eseguibili invariati. Nessuna CI remota o pubblicazione Git dichiarata.

### Operation record

[Registrazione e impostazioni aziendali della console](../operations/2026-11-02-console-onboarding-and-company-settings.md).
