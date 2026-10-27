---
document_type: mycelium-plan
plan_id: 2026-10-27-project-shared-skills
status: completed
created_at: 2026-10-27
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-27
last_updated_at: 2026-10-27
---

# Skill condivise e fisse di progetto

## Current execution snapshot

- **Status:** Completed: parent skill_list/read operativo sulla demo, correzioni pubblicate e tutti i workflow CI del commit correttivo verdi.
- **Baseline identity:** `2026-10-27-project-shared-skills`, versione 1.
- **Execution baseline:** `8d59919039557d5ebd388e43bc9326fac8c6dc90`, branch `feature/user-company-projects` confermata dall'utente, sincronizzata con origin; default remoto verificato `alpha`.
- **Active phase:** Tutte le fasi e V-001..V-004 chiuse. Commit funzionale `097fe450a48e0a95580a5eb9b06cf75538c2d4e5` pubblicato nella PR 53; quality cursor al contenuto `bf868459ab84ae1f352bdd90ccc37da0f3dda6685616a94f0149f8378c8c3134`, testato e immutato.
- **Last verified checkpoint:** Alle 23:39 il leader conferma direttamente 8 servizi healthy, immagine gateway corretta e 7 ID protetti invariati; HTTP su VPN/loopback PASS, 9 hash applicativi del delta invariati. Dataset corrente 53 tabelle/2848 righe e FFS 8/5 preservati, inclusa la skill dell'utente.
- **Last successful checks:** Delta parent: Go race 2896 test/sottotest PASS su 37 package (188 skip ambientali preesistenti), vet/build, golangci-lint esatto v2.13.2 su tutti i package 0 issue; PHP completo 4024 PASS e uno skip condizionale preesistente, 20819 asserzioni, Pint 1122 PASS. Copertura delta Go 111/111 linee strumentate, 100%; test-only PHP e Go CI con copertura applicativa N/A e suite complete eseguite. Quality e security parent PASS.
- **Open blockers:** Nessuno. Segnale non bloccante fuori delta: primo tentativo Console CI del fix fallisce su una race di conteggio GET in un test workspace invariato; un unico rerun dell'intero job, senza cambiare test o codice, passa. Conservato nella cronologia e nel checkpoint.
- **Required approvals and gates:** Funzionalità, branch, attivazione demo e successivo fix root/commit correttivo/push autorizzati. Gate parent applicativi PASS; no reset, seed, nuova credenziale o chiamata paid. Nessun amend o force-push.
- **Next action:** Nessun altro cambio al runtime o alla demo; l'utente può usare i due tool dallo stesso agente nel prossimo turno. Conservare evidenze e immagini di recovery; l'eventuale pubblicazione amministrativa dei soli record Markdown mantiene l'obbligo di attendere i check remoti.

## Planner baseline

### Problem statement

Il cliente richiede skill condivise per progetto, fisse rispetto agli agenti runtime e modificabili soltanto tramite API o pannello web. Oggi il runtime dispone di skill built-in read-only e skill del workspace modificabili secondo permessi; non esiste una risorsa separata di progetto.

### Research and evidence

- `internal/orchestrator/tools.go` espone `skill_list`, `skill_read`, `skill_write` e gli strumenti generici `read`, `write`, `list`, `stat`; i soli controlli nel tool dedicato non coprirebbero una scrittura generica.
- `Runtime.executeTurn` risolve configurazione e team a ogni turno; `Store` legge già configurazione di progetto mediante query scoped. Registri opzionali e fake resolver esistono per i client tool.
- L'interfaccia `fakesystem.Filesystem` offre Read, Write, List, Stat ed EnsureWorkspace; normalizzazione e sentinel ErrReadOnly sono già presenti. Un facade per-turn evita di modificare il servizio FFS o un secondo repository.
- API agenti/team accettano User o ProjectKeyPrincipal nel contesto di progetto. La route project esistente permette cinque endpoint annidati senza ampliare il binding globale di nuovi modelli.
- La console ha editor CRUD, cache/query key scoped, draft guard, dialoghi di conferma e traduzioni italiane riutilizzabili. La gestione dei file workspace resta distinta.
- Le direttive attuali descrivono skills workspace-owned: occorre distinguere esplicitamente la nuova configurazione di progetto, mantenendo HTTP FFS e isolamento dei workspace esistenti.
- Issue: ENVAS-82 elenco, ENVAS-81 dettaglio, ENVAS-83 creazione, ENVAS-84 aggiornamento, ENVAS-85 eliminazione/cleanup. Ogni nuova Action deve provenire dal generatore ufficiale.

### Hypotheses, decisions, and rationale

- Complessità medio-alta: nuovo schema, API, isolamento, runtime e UI. Contratto definito prima dei writer; nessuna race sullo schema. Un writer PHP/schema e un writer Go su responsabilità indipendenti; la facade riusa normalizzazione e errori esistenti, senza algoritmi alternativi ad alta variabilità.
- Nuova tabella `project_skills`, proprietà non nulla project_id, creator nullable solo audit, id prefissato, name, description nullable, content e timestamp. Stato corrente senza versioning o backfill. Il contenuto eliminato non resta come tombstone.
- Nome canonico ASCII minuscolo, iniziale alfabetica, poi lettere/cifre/trattino/underscore, lunghezza 1–64; univoco nel progetto. Nomi built-in riservati: filesystem, read_wiki, read_skills, memory, execute, server_tools, write_wiki, create_skills. Contenuto Markdown non vuoto, senza NUL, massimo 65535 caratteri; preservare Unicode e whitespace significativi. Description nullable, massimo 65535 caratteri. Non accettare owner/creator nel body.
- API `/api/v1/projects/{project_id}/skills`: GET elenco ordinato per name/id, POST; dettaglio `/{skill_id}` con GET, PUT parziale coerente con gli editor esistenti e DELETE. Stessi principal e middleware di risorse agenti/team, senza nuovo diritto di sessione a lavoro pagato. JSON `{data: ...}`; POST 201, GET/PUT 200, DELETE 204. Elenco array come gli agenti. Ogni lookup include il progetto nella query; 404 cross-project.
- Le skill sono configurazione condivisa di progetto, non nuovi file FFS persistenti. Go riceve soltanto SELECT sulla nuova tabella, non DML di scrittura o DDL. Caricamento scoped una volta per turno prima di chiamate pagate, tramite un'interfaccia opzionale del resolver per conservare compatibilità dei fake esistenti. Errore di caricamento fail-closed; nessuno stato globale mutabile condiviso fra progetti.
- Il turno mantiene uno snapshot immutabile; modifiche API e cancellazioni sono visibili dai turni successivi. Revoca e cancellazione parent seguono gli admission check esistenti. Tutti i membri del turno vedono lo stesso snapshot.
- Precedenza: built-in, poi progetto, poi workspace. Nomi built-in non creabili via API. Il facade read-only espone le skill di progetto a `/skills/<name>` e protegge scrittura diretta, tool skill_write, discendenti e alias normalizzati, anche con write abilitato. Letture restituiscono copie; le liste deduplicano collisioni e sono stabili. Il backend FFS dei workspace non viene modificato.
- Gli strumenti restano soggetti ai permessi read/list/write esistenti: nessuna concessione automatica. `skill_list` distingue le skill di progetto come read-only; gli strumenti built-in e le skill del workspace restano disponibili.
- Cleanup di progetto e company rimuove il contenuto della nuova tabella; eliminare un workspace non elimina la configurazione condivisa. Riutilizzare locking/access cut e cleanup esistenti, senza conservare Markdown in accounting, journal, spool o log.
- Console `/skills`, voce Skill di progetto: elenco, ricerca, creazione, lettura, modifica, cancellazione confermata. Testo Markdown in textarea, senza HTML eseguito, autosave, credenziali o provider. UI e cache sempre scoped, errori/dirty draft/pending/navigation coerenti con gli editor esistenti.
- Non sono inclusi allegati o bundle eseguibili, migrazione delle skill workspace, assegnazioni per agente, ruoli nuovi, versioning o chiamate a provider reali.
- Schema e codice non costituiscono un deployment: migration e grant SELECT precedono i consumer in un rollout separato. Le immagini demo non vengono aggiornate; i file PHP bind-mounted possono cambiare come normale sviluppo.

### Planned phases

#### Phase 1: ricognizione e contratto

- **Objective:** Scopo additivo, autorizzazione e confini condivisi verificati.
- **Planner predictions:** Skill di progetto come configurazione distinta, facade runtime e CRUD analoghi agli agenti.
- **Proposed steps:** Sync, stato iniziale, quattro locator, analyzer per domini, pattern finder, lettura fonti e issue per endpoint.
- **Predicted verification:** Verifica branch/baseline e lettura sorgenti; nessuna implementazione durante la ricerca.
- **Completion criterion:** Contratto e ownership dei writer definiti, nessun conflitto normativo lasciato implicito.

#### Phase 2: implementazione per piani

- **Objective:** Implementare backend, runtime e console con confini espliciti.
- **Planner predictions:** Migration/modello/factory/Policy, cinque Action/FormRequest/test scaffoldati, route, Resource, cleanup e OpenAPI speculari; loader/facade Go e test; editor console, servizi, i18n, navigazione e test; documentazione e grant coerenti.
- **Proposed steps:** Writer PHP singolo per schema e API; Go su soli file Go/runtime Markdown; frontend su sola console; documentation writer su documenti e governance, senza sovrapporre i contratti assegnati al backend. Nessun writer usa Git write o modifica la demo.
- **Predicted verification:** Controllo diff e file effettivi; generatore ufficiale dimostrato; test positivi/negativi per ciascun comportamento, niente commenti nuovi o test indeboliti.
- **Completion criterion:** Delta integrato che preserva gli altri tipi di skill e il contratto fissato.

#### Phase 3: verifica indipendente e correzioni

- **Objective:** Dimostrare CRUD, read-only e isolamento end-to-end.
- **Planner predictions:** Pest delta e suite upstream pertinenti su PostgreSQL 18 testing privato, Pint; Go race/vet/build, real PostgreSQL loader/grant read-only e test concorrenti fra progetti; console sei target del contributor guide e browser preview/QA con fixture.
- **Proposed steps:** Snapshot privati, preflight DB, migration solo sul testing privato dopo conclusione del writer schema, test e copertura; correggere solo difetti confermati con deleghe mirate. Nessun SQL diretto degli agenti o altro repository modificato.
- **Predicted verification:** Ogni Action/Request/Resource almeno 90%, delta complessivo 80–100%; errore di caricamento prima del provider; blocco write nativo e generico; tenant isolation; snapshot del turno; UI CRUD e scope; cleanup e privilegi.
- **Completion criterion:** Tutti i test mappati passati con evidenze, nessun risultato simulato dichiarato reale.

#### Phase 4: review e chiusura

- **Objective:** Gate e sicurezza chiusi, limiti e rollout documentati.
- **Planner predictions:** Pacchetto frozen escluso substrate/traces, quality judgment e security delta review read-only; trace dell'operazione nuova.
- **Proposed steps:** Test deterministici prima delle review, correzioni delegate e rerun, aggiornare ledger e operazione, rimuovere risorse effimere e preservare artefatti utente.
- **Predicted verification:** Entrambi i verdetti PASS, controllo continuità hash, Markdown/link/diff check, assenza di risorse temporanee attive.
- **Completion criterion:** Funzionalità verificata e presentata con test, copertura e limiti; nessun push o rollout non richiesto.

## Execution ledger

### Ledger rules

Baseline immutabile; checkpoint e variazioni append-only del solo orchestratore. Nessuna fase chiusa su soli claim dei subagent. Trace escluse dai pacchetti codice ma con hash e verdetti registrati.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-27: baseline e contratto verificati

- **Event:** Ricerca e definizione dei confini completate.
- **Planner prediction:** Fase 1: estensione additiva che riusa il runtime readonly esistente.
- **Subagent claims:** Locator/analyzer identificano API, skill native, policy FFS, lifecycle per-turn, console e vincoli di tenancy; nessuna implementazione effettuata.
- **Orchestrator finding:** Il solo blocco di skill_write non impedirebbe write generico; serve il facade sul filesystem condiviso del turno. Il resolver opzionale e il caricamento scoped evitano cache globali e modifiche indiscriminate dei fake. Le API esistenti agenti/team autorizzano anche ProjectKeyPrincipal, non soltanto sessioni umane.
- **Independently verified facts:** Fonti lette; skill_list/read/write e built-in readonly presenti; ResolveTeam eseguito a ogni turno; project route binding disponibile; schema project_skills assente. YouTrack progetto ENVAS risolto e cinque issue create dopo ricerca senza task equivalente.
- **Decision and impact:** Contratto sopra adottato; readonly e precedenza comunicati all'utente. Schema a singolo writer, gli altri piani hanno file distinti. Nessun altro repository o servizio demo modificato.
- **Next action:** Implementazione delegata e generazione delle cinque Action.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-27: implementazioni e fallback

- **Event:** Slice PHP, Go e console prodotte; slice documentale non prodotta.
- **Planner prediction:** Quattro writer su file distinti, schema a writer singolo.
- **Subagent claims:** Backend PHP e Go riportano le rispettive implementazioni senza test di runtime. Frontend-c completa dopo due fallback; documentazione assente.
- **Orchestrator finding:** PHP aggiunge schema/modello/Policy/Resource, cinque Action e Request, route project-scoped, preservazione del Markdown, cleanup e OpenAPI. Go aggiunge loader per-turn e facade read-only, senza nuovo privilegio di scrittura. Console aggiunge `/skills`, CRUD, traduzioni, navigazione, guardie e test. Le skill workspace preesistenti restano distinte.
- **Independently verified facts:** Cinque esecuzioni effettive root Make `make:action-request ProjectSkill` nei log scaffold, con mapping ENVAS-82/81/83/84/85; sorgenti e diff controllati. Frontend-a Mimo e frontend-b GLM flash restituiscono 402 prima di editare; frontend-c Codex produce la slice. Documentation-writer-a Gemini4 Argon rifiutato con 402: massimo richiesto 920336 token, budget disponibile 12940; documentation-writer-b Claude Sonnet5.5 rifiutato con 402: richiesti 128000, disponibili 4591. Entrambi terminati senza edit; nessuna delega a un ruolo diverso per aggirare il blocco.
- **Decision and impact:** Conservare progresso utile e completare solo le parti indipendenti verificabili. La documentazione resta un blocco reale comunicato all'utente, non un'eccezione approvata.
- **Next action:** Verifiche indipendenti delle slice e chiusura delle review senza dichiarazioni premature.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-27: correzioni PHP confermate

- **Event:** Primo test mappato fallisce; correzioni mirate delegate e ritestate.
- **Planner prediction:** Policy e query sempre nel progetto autorizzato, test immutati.
- **Subagent claims:** Writer corregge il contesto trusted delle Policy, parametri di route annidati e fixture con cambio chiave.
- **Orchestrator finding:** Il costruttore del modello non doveva assegnare project_id tramite fillable; i controller item dovevano accettare il Project della route prima di skill_id. Alcune fixture con più richieste riutilizzavano il guard API-key, perciò occorreva resettare il guard quando cambiava identità, non cambiare le risposte attese.
- **Independently verified facts:** Dopo le correzioni: 80 test Pest passati, 1239 asserzioni su PostgreSQL 18 testing privato, compresi cleanup, ruolo e contratto upstream. Tutti i cinque Action e la Resource al 100% di copertura delta; tutte le Request almeno 97%. Totale PHP: 201/207, 97,10%. Pint completo: 1122 file PASS. Migration soltanto sul database privato, nessun dato in migration.
- **Decision and impact:** Ownership rimane non fillable; policy e 403/404 non indebolite. Nessun cambio di requisiti.
- **Next action:** Test runtime e console, misura della copertura e review.

#### Checkpoint 2026-10-27: runtime e console verificati

- **Event:** Verifiche funzionali dei tre piani passate sul codice finale.
- **Planner prediction:** Immutabilità, isolamento e UI con compatibilità dei vecchi flussi.
- **Subagent claims:** Correzioni frontend mirate a query test ambigue, lifecycle della cache e nuova voce mobile.
- **Orchestrator finding:** La prova di condivisione usava un testo presente sia nell'intro sia nella nota; il test di cancellazione manteneva artificialmente montato l'editor dopo la navigation mock. La nuova voce nav lunga doveva mantenere l'altezza legacy a 320px; truncation con testo DOM completo e senza aria-label ridondante conserva nome accessibile e selector Progetto preesistenti.
- **Independently verified facts:** Suite Go race completa: 37 package, 2857 pass di test/sottotest, 188 skip condizionati dall'ambiente; vet e build PASS. Test reale del nuovo ruolo PostgreSQL: SELECT consentito e INSERT/UPDATE/DELETE rifiutati con 42501; non è un test di trasporto PgBouncer. Console: lint (due warning preesistenti), formato, typecheck, 1186 unit test, export statico 16 route e 88 test Playwright PASS, senza rimuovere gli 85 vecchi casi. Copertura Go: 221/240 righe strumentate, 92,08%; 157/167 statement di blocchi, 94,01%. Console: 244/252 righe, 96,83%, da report HTML Istanbul per-linea controllato contro i totali JSON per file.
- **Decision and impact:** Nessun test indebolito o eliminato per ottenere verde. Non sono dichiarati provider live, corpus reale, smoke FFS o test browser su backend reale.
- **Next action:** Pacchetto frozen, quality e security review; documentazione ancora bloccata.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-27: verdict e blocco di conformità

- **Event:** Quality-gate-b FAIL; security-review-specialist-b PASS.
- **Planner prediction:** Nessuna conclusione pulita senza entrambi i gate richiesti e tutti gli approval point risolti.
- **Subagent claims:** Security non identifica vulnerabilità bloccanti. Quality richiede di distinguere la nuova risorsa condivisa dalle skill workspace nei documenti e completare grant/runbook/trasporto.
- **Orchestrator finding:** Il FAIL corrisponde a lavoro documentale già noto come non implementato, non a una deroga possibile. I writer configurati non sono disponibili: non sostituire la loro attività con un altro ruolo o con edit diretti del leader fuori dalle proprie trace.
- **Independently verified facts:** Pacchetto `/home/lorenzo/.cache/envai-project-skills-20261027/evidence/project-skills-review-package.json`, SHA-256 `1a3904ed97b58d97609868694ed5c4e61d59aea5f18d0d5c82db5c8b273cc875`, 61 file tutti byte-identici fra working tree e snapshot source-v14. Finding quality: tenancy DRC righe 68/103, auth/workspace DRC riga 58, auth EXP da chiarire; console guide righe 27/53 manca scope e route nuova; il grant di scenario non sostituisce il deployment grant runbook e il percorso PgBouncer richiesto dalla infrastructure DRC righe 75/85.
- **Decision and impact:** Quality cursor resta a `8d59919039557d5ebd388e43bc9326fac8c6dc90`. Codice locale non committato né pubblicato. Security PASS non annulla il quality FAIL.
- **Next action:** Ripristino dei writer documentali, correzioni richieste e prova privata PgBouncer; poi ripetere le verifiche e il judgment. Non serve una nuova review automatica per sole modifiche Markdown, salvo nuovi cambi core.

#### Checkpoint 2026-10-27: integrità degli input e handoff sicuro

- **Event:** Chiarimento dell'advisory del reviewer sugli input console e pulizia delle risorse attive.
- **Planner prediction:** Verifica indipendente degli input effettivi e nessuna risorsa effimera lasciata attiva.
- **Subagent claims:** Security segnala come advisory tre file stale nella copia host usata per il Makefile.
- **Orchestrator finding:** La copia host contiene soltanto la working directory delle recipe: il profilo monta src/tests/e2e da SOURCE_ROOT. I file effettivamente visti dai container sono quelli dello snapshot finale, non la vecchia copia host.
- **Independently verified facts:** Prova eseguita in entrambi i servizi console-tooling e console-e2e: sha256sum dentro il container su shell-sidebar.tsx, skills-view.test.tsx e project-skills.spec.ts corrisponde allo snapshot source-v14; format check completo PASS. Artefatti `actual-console-input-proof.json` e relativi due log conservati. Container, reti e volume PostgreSQL privato rimossi, alias browser temporaneo rimosso. Gli otto servizi demo restano healthy con uptime preesistente.
- **Decision and impact:** Advisory di accuratezza risolto con evidenza diretta; nessuna modifica del codice o dei verdict. Restano il blocco documentale e la prova PgBouncer.
- **Next action:** Attendere la risoluzione del blocco, conservando snapshot ed evidenze per riprendere senza duplicare il piano.

#### Checkpoint 2026-10-27T16:09:50+01:00: ripresa dopo il blocco di credito

- **Event:** L'utente comunica il ripristino e chiede di continuare.
- **Planner prediction:** Riprendere il medesimo piano, senza ricominciare o alterare il baseline.
- **Subagent claims:** Nessuno nuovo.
- **Orchestrator finding:** La branch approvata e il progresso locale sono rimasti invariati; non serve cambiare requisiti né migrare la demo.
- **Independently verified facts:** `chezmoi update --force` exit 0; fetch remoto; HEAD e origin/feature/user-company-projects entrambi `8d59919`, divergenza 0/0. SHA-256 del pacchetto originale confermato e tutti i 61 file ed evidenze associati invariati. Nessuna risorsa del database di test precedente ancora attiva; artefatti utente preservati.
- **Decision and impact:** Nuova delega limitata ai finding documentali già conservati e alla prova PgBouncer mancante; il rapporto dell'utente rimuove il blocco di disponibilità dichiarata, ma i gate non avanzano senza nuove evidenze.
- **Next action:** Correzioni delegate, verifiche indipendenti e nuovo judgment sull'intero delta ancora aperto.

#### Checkpoint 2026-10-27: correzioni documentali verificate

- **Event:** Documentazione e governance completate dopo il ripristino della disponibilità.
- **Planner prediction:** Fasi 2 e 4, skill di progetto distinte dal patrimonio workspace, contratti normativi e grant operativi coerenti.
- **Subagent claims:** Documentation-writer-a produce 15 file Markdown; la correzione finale di chiarezza viene terminata da documentation-writer-b dopo un errore di provider del primario.
- **Orchestrator finding:** Nuova DRC e guida descrivono la risorsa di progetto separata, snapshot per-turn read-only e precedenza senza cancellare file workspace; DRC/EXP esistenti chiariscono l'ownership, console e API reference includono i cinque endpoint, i runbook prescrivono migration prima di SELECT grant e consumer. Gli snapshot storici alpha restano etichettati come tali. Le credenziali degli esempi curl viaggiano su file descriptor, non argv; solo la creazione imposta l'audit creator, l'update non lo cambia.
- **Independently verified facts:** Lettura dei nuovi documenti e diff; 15 file passano markdownlint senza MD013, 226 target di link relativi validi, 28 snippet Bash passano bash -n, diff check e OpenAPI mirror PASS. L'originale delta applicativo di 61 file conserva esattamente gli hash del pacchetto precedente. I soli due ultimi chiarimenti Markdown non sono modifiche eseguibili: test e copertura di quelle correzioni N/A.
- **Decision and impact:** Finding documentali precedenti corretti senza cambiare requisiti o codice; il credito non è più un blocco. Nessun nuovo diritto, tool runtime di gestione, dato migrato o consumer demo avviato.
- **Next action:** Judgment sul codice originale e sulle correzioni con prova reale di pooling.

#### Checkpoint 2026-10-27: deterministiche ripetute e prova PgBouncer completa

- **Event:** Tutti i controlli funzionali ripetuti e richiesta di verifica del pooler soddisfatta.
- **Planner prediction:** Ruolo runtime solo SELECT, connessione Go attraverso PgBouncer in modalità transaction, nessuna migration o reset della demo.
- **Subagent claims:** Backend-dev-a produce un profilo privato separato sotto `/home/lorenzo/.cache/envai-project-skills-20261027/go-pg`, poi due correzioni mirate dei suoi soli controlli di verifica.
- **Orchestrator finding:** Il primo stop era una lettura errata della chiave Docker inspect LogConfig.Options anziché Config; il secondo era il dollaro dell'end-anchor regex consumato da GNU make. Le correzioni preservano controlli di rotazione e regex esatta, nessun test viene saltato o allargato.
- **Independently verified facts:** Snapshot source-v15: 80 Pest/1239 asserzioni, Pint 1122 file, Go race 2857 test/sottotest PASS su 37 package (188 skip ambientali dichiarati), vet/build PASS; sei target console PASS con 1186 unit test e 88 Playwright. Sul solo database testing privato, migration Laravel incrementali precedono la funzione esistente di provisioning: scenario_gateway ha 52 grant tabella, zero grant su identità o mutazioni workspace e SELECT-only su project_skills. Sette test principali e 17 subtest, zero skip, passano attraverso pgbouncer:6432: SHOW CONFIG conferma transaction, SELECT del nuovo Store funziona, INSERT/UPDATE/DELETE della tabella e istruzioni vietate falliscono, isolamento e team resolution passano. Non è più soltanto un test PostgreSQL diretto.
- **Decision and impact:** Prova mancante risolta; nessuna modifica alla demo, al codice applicativo o ai suoi test. Pooler/PHP fermati ordinatamente prima del nuovo snapshot source-v16, che incorpora soltanto i due ultimi chiarimenti Markdown. Tutti i 61 input applicativi eseguibili restano byte-identici agli input nuovamente testati.
- **Next action:** Congelare il pacchetto finale e ripetere il judgment, senza anticipare il PASS.

#### Checkpoint 2026-10-27: quality PASS e chiusura verificata

- **Event:** Quality-gate-a PASS sul delta originale più correzione; tutte le fasi chiuse.
- **Planner prediction:** Fase 4, completare soltanto dopo verifiche indipendenti e gate applicabili passati.
- **Subagent claims:** Il reviewer conferma i 76 hash finali, l'identità dei 61 file applicativi e la risoluzione dei tre finding. Il locator traces conferma l'assenza di un'operazione precedente dedicata a project_skills: le operazioni vicine coprono soltanto skill workspace.
- **Orchestrator finding:** Il nuovo PASS non è una deroga al FAIL precedente: chiarimenti normativi, grant runbook e prova del trasporto sono effettivamente presenti e verificati. La review sicurezza precedente rimane valida, perché nessuna riga del delta applicativo è cambiata; non viene invocata una review automatica aggiuntiva su sole correzioni Markdown.
- **Independently verified facts:** Pacchetto finale `/home/lorenzo/.cache/envai-project-skills-20261027/evidence/project-skills-review-package-r2.json`, SHA-256 `4725858579b437666a84aa3fe0fd2a71e6cc3c56d701cff5af3e4826254525eb`; quality PASS read-only. Vecchio pacchetto `1a3904ed97b58d97609868694ed5c4e61d59aea5f18d0d5c82db5c8b273cc875`, security PASS read-only. Continuità 76/76 verificata dal leader dopo il PASS. Controlli deterministici e copertura sopra riportati. Runtime di test, reti e volume testing rimossi; alias browser e workspace/copie delle dipendenze temporanei rimossi; log, snapshot e copertura preservati. Nessuna migration/seed/restart o rollout della demo, che resta healthy.
- **Decision and impact:** Quality cursor avanzato al contenuto R2 identificato dal suo hash, con HEAD ancora `8d59919` perché non è stato richiesto alcun commit. Due advisory di sola copia restano non bloccanti: qualificazione di /skills nella guida workspace e lista non esaustiva di risorse nella guida tenancy; le DRC/EXP e la nuova guida sono esplicite e normative. Nessun codice collaterale modificato e artefatti utente preservati.
- **Next action:** Creare l'operazione compatta di chiusura e comunicare la funzionalità, i test e la necessità del rollout separato.

### Demo activation follow-up checkpoints

#### Checkpoint 2026-10-27: autorizzazione del rollout locale e nuovo baseline

- **Event:** Dopo la richiesta di aggiornare la UI demo, l'utente autorizza anche migration, grant SELECT e aggiornamento del runtime necessari, senza reset.
- **Planner prediction:** Il baseline originario escludeva un rollout non richiesto; l'attivazione richiedeva una separata autorizzazione.
- **Subagent claims:** Quattro locator e quattro analyzer identificano la demo a otto servizi, i vincoli DRC/EXP e i guard storici non riutilizzabili per una nuova promozione. Il pattern finder individua le recipe root Make e gli snapshot già esistenti.
- **Orchestrator finding:** Complessità medium+ per DDL sul database popolato e consumer aggiornati. Servono backup privato, controlli di identità/dati/credenziali, consumer quiescenti e ordine migration, grant, startup. I vecchi guard non vanno indeboliti: l'overlay storico è di primo provisioning, con contesto tracked-only e 51 grant; il nuovo delta include Go non tracciato già revisionato e richiede 52 grant, non una nuova credenziale.
- **Independently verified facts:** ChezMoi sync exit 0; fetch e branch approvata invariati con remoto 0/0; tutti i 76 hash R2 identici. Demo Docker `envai-console-demo-20261022`, UI immagine statica, PHP bind-mounted, gateway immagine phase1. Root Make migrate:status mostra solo tre Pending: `2026_10_25_000001_add_error_message_to_wiki_operation_files`, `2026_10_25_000001_create_project_chat_crons_tables`, `2026_10_27_000001_create_project_skills_table`. Tutte lette e schema-only. Il cron non introduce configurazioni obbligatorie per lo startup né nuovi grant Go; le credenziali opzionali non vengono aggiunte.
- **Decision and impact:** Nuova area operativa privata, sorgenti dallo snapshot verificato source-v16, nessun cambio di codice o vecchi guard. Solo grant SELECT additivo sulla nuova tabella al ruolo scenario_gateway esistente, nessun reprovisioning o rotazione. PostgreSQL, FFS, Redis, edge, PgBouncer, volumi e porte da preservare; console e gateway da aggiornare, PHP da sospendere/riprendere soltanto quanto necessario per la migration.
- **Next action:** Preparazione delegata con immagini e verifiche, senza mutazioni dei dati demo fino alla revisione del leader; poi promozione circoscritta e verifica reale non a pagamento.

#### Checkpoint 2026-10-27: preparazione e correzioni del follow-up demo

- **Event:** Immagini e backup pronti, preflight e verifiche private corretti prima di mutare la demo.
- **Planner prediction:** V-002 prevedeva tre migration pending sulla base dell'ultima coda visualizzata da migrate:status.
- **Subagent claims:** L'operatore rileva sei Pending e si ferma senza migration; prepara immagini, backup e operator privati. Le correzioni vengono prodotte solo nell'area privata, mai nell'applicazione.
- **Orchestrator finding:** La precedente osservazione era parziale: tail mostrava solo le ultime tre. La lettura completa verifica anche source_summary wiki, original-file pipeline e precisione timestamp, tutte già nel baseline approvato e schema-only. L'autorizzazione dell'utente copre le migration necessarie al runtime corrente, non un limite numerico di tre; nessun nuovo requisito funzionale. L'allowlist viene fissata a sei nomi, ledger finale 63, senza permettere altre migration.
- **Independently verified facts:** Tutte e sei lette dal leader, nessun DML o seed. Preflight reale: zero violazioni del nuovo vincolo wiki_sources, 57 migration applicate, 51 grant tabella e 12 di colonna, spool e lavoro attivo vuoti. Individuati e corretti prima della promozione: confronto audit che avrebbe rifiutato i due legittimi nuovi eventi login/logout; baseline runtime sovrascrivibile; cleanup che doveva catturare subito l'ID POST; timestamp audit naive/aware. Il leader riesegue 209 test con mock, 1918/1973 linee private coperte (97,21%), preflight, PHP lint, shell syntax, verifica immagini e hash sorgenti: PASS. Due backup custom 0600 validati e 1267 righe in 49 tabelle business più 5 righe in 8 tabelle FFS inventariate; nessun dato modificato durante la preparazione.
- **Decision and impact:** Solo due nuove immagini scoped da source-v16, vecchie conservate per rollback. Demo ancora identica e healthy. Nuova allowlist di sei approvata dal leader entro lo scope operativo già autorizzato, con controlli SQL prima/dopo. Due eventi di audit autenticato saranno ammessi solo come append esatto e attribuito, senza ignorare o rimuovere audit preesistenti.
- **Next action:** Congelare pacchetto operativo e richiedere quality e security focalizzati prima della promozione live; eseguire il rollout solo dopo PASS di entrambi.

#### Checkpoint 2026-10-27: promozione parziale, recovery e resume controllato

- **Event:** La promozione applica le sei migration e il grant, poi il verificatore PDO si ferma prima del cambio immagini; recovery ripristina gli stessi otto servizi sani.
- **Planner prediction:** V-002 richiede schema e grant prima di aggiornare i consumer, con preservazione dei dati e recupero non distruttivo.
- **Subagent claims:** Prima esecuzione interrotta al post grant per PDO nativo su pool transazionale; nessun CRUD, audit o nuova immagine ancora in uso. La successiva correzione limita l'emulazione prepare al solo client del verificatore sulla porta 6432.
- **Orchestrator finding:** Nessuna modifica a Go, Laravel o PgBouncer necessaria: è una compatibilità del client PDO di controllo. Il resume non può ripetere migration, grant, backup o baseline. Si aggiunge un percorso con stato post-DDL esatto, originali backup e metadata immutabili, PHP già healthy e solo sostituzione console/gateway.
- **Independently verified facts:** Gate operativo R2 quality e security PASS sul pacchetto `1badf884445f2dd4186e37c17025a79f6651121000432217d64f91f301b647da`; il precedente FAIL sul parser PROJECT_ID era stato corretto con regressione sulla forma reale e preflight dell'utente verificato. Dopo lo stop, confronto reale: 49 tabelle/1267 righe business e 8/5 FFS invariati, quattro tabelle nuove vuote e zero audit nuovi; ledger 63/0 pending, grant 52/12. Il leader riesegue 261 test e resume read-only con pooled SELECT e tre 42501 PASS. Nuovi quality e security PASS sul pacchetto R3 `13a42e83b2c39bd1a59518ef0e74c1a55bd4e5fadb50c27d8db51cb69cc785bd`.
- **Decision and impact:** Resume autorizzato dal leader nello scope dell'utente già approvato. Nessun rollback o restore del database, nessuna nuova credential o immagine ricostruita; solo correzione e verifica del client operativo.
- **Next action:** Resume con sole due sostituzioni e postflight completo.

#### Checkpoint 2026-10-27: immagini attive e correzione della prova asset

- **Event:** Resume attiva console e gateway nuovi mantenendo gli altri sei container; postflight si ferma prima del CRUD per una falsa assunzione sui nomi degli asset.
- **Planner prediction:** V-002 richiede UI realmente aggiornata e verificata su entrambe le origini.
- **Subagent claims:** L'HTML skills risponde 200, ma nessuno dei chunk hashati Next.js contiene /skills nel filename, come invece presumeva il vecchio checker.
- **Orchestrator finding:** Il nome del chunk non è un requisito. La correzione sostituisce l'assunzione con una prova più forte: hash e dimensione esatti dell'HTML di `/srv/skills/index.html` e di tutti gli asset referenziati nell'immagine già congelata, con controlli di path e origine. Nessun cambiamento al prodotto o ai suoi permessi.
- **Independently verified facts:** Manifest offline riproducibile: HTML 55836 byte SHA-256 `fa00ec19e68548c84eb3c64eada25ad102739addf2e47a9bd9cc43797ea9ecde`, 14 riferimenti a 13 asset unici (12 JavaScript, un CSS). Il leader riesegue 276 test con copertura 2829/2931, 96,52%, e verifica immagine/manifest; quality R4 PASS sul pacchetto `c5d64a8a3a9768f171830eaff9936a6e328f1fe942849882e62d663a240612dd`. Security R3 mantenuta su schema, grant, segreti e operator core invariati; nessuna review automatica aggiuntiva su sole verifiche degli asset frontend.
- **Decision and impact:** Nessun nuovo restart o resume. Basta completare una sola volta il target postflight sul runtime già healthy; nessun audit autenticato o dato temporaneo esisteva ancora.
- **Next action:** Postflight reale e verifica finale indipendente del leader.

#### Checkpoint 2026-10-27T20:32:50+01:00: demo operativa e dati preservati

- **Event:** Postflight reale completo PASS e conferma indipendente finale del leader.
- **Planner prediction:** V-002: servizi nuovi, dati vecchi preservati, CRUD non a pagamento e ruolo runtime read-only.
- **Subagent claims:** Target root `demo-skills-postflight` termina 0; pagina e asset su VPN/loopback passano, CRUD temporaneo completato e rimosso, due audit di autenticazione soltanto.
- **Orchestrator finding:** La demo è effettivamente aggiornata, non solo compilata. Il confronto finale ammette soltanto due nuovi audit login/logout attribuiti al medesimo utente nella finestra della prova; tutti i vecchi record restano invariati. Nessuna prova SSE pagata viene inventata.
- **Independently verified facts:** Letto integralmente final-postflight.log; leader riesegue i GET reali con manifest su VPN e loopback: HTML e 13 asset match, guest 401, JWKS 200. Root Make migrate:status non mostra pending. Otto servizi healthy; console `53d19a091b4ae566339ab3e31154db5b04a4a90e434dd0f4bd3799c0df93e5fe` su immagine `e83388153911d065a8d314d5c38f3f5c8eff62d4016bbe664a5bd25be3375db0`, gateway `fe06c146c96ca89599b5ed69fe89ac5a57105fda0cc4f584f5b8f24da2571361` su `2fc4ece5d37205d91c6c121c5b76853a9a4581b6f338a488c66a154aa70c16b7`. Gli altri sei ID, volume, tre reti e due bind invariati. CRUD via sessione/CSRF con 201/200/200/204/404 PASS e project_skills finale vuota. 49 tabelle e 1267 righe preesistenti uguali, FFS 8 tabelle/5 righe uguali; audit 105 a 107, soli auth.login e auth.logout consentiti. Pooled ruolo 52/12 e tre scritture 42501 PASS. Tutti i 76 hash applicativi e 55 operator invariati; nessun one-off residuo, Git ancora HEAD 8d59919 e indice vuoto.
- **Decision and impact:** Follow-up completato. Demo lasciata accesa, due backup 0600 pre-DDL e vecchie immagini preservati. Credenziali non ruotate né riscritte, metadata del file privato invariati; nessuna attestazione di confronto byte-level dei segreti nell'ultimo postflight. Nessun reset, seed, paid call, commit o push.
- **Next action:** Consegna all'utente della pagina Skill di progetto e registrazione dell'update nell'operazione esistente.

### CI follow-up checkpoints

#### Checkpoint 2026-10-27T22:12:36+01:00: baseline della correzione CI

- **Event:** L'utente autorizza la correzione dopo commit/push `107968e` e prima CI remota.
- **Planner prediction:** Le verifiche upstream e i gate devono passare senza indebolire test o invarianti.
- **Subagent claims:** Quattro locator e analyzer individuano i due file di test, la dipendenza FK e il lint v2.13.2; nessuna modifica effettuata.
- **Orchestrator finding:** Complessità bassa e meccanica, nessuna race o scelta architetturale: eliminare il metodo inutilizzato del probe e abbreviare i quattro selector promossi; aggiungere la migration della skill alla lista di rollback del test, così down avviene prima e up dopo i suoi parent. Conservare tutte le asserzioni e aggiungere regressioni di presenza ove utili.
- **Independently verified facts:** ChezMoi exit 0, fetch remoto e divergenza 0/0 sulla stessa branch già approvata. Sorgenti, workflow e migration letti. Execution CI 40583345871: Go race e debug contract PASS, lint FAIL; control CI 40583345923: Pint PASS, un test migration FAIL su 20772 asserzioni. Console e release automation PASS. Solo due artefatti estranei non tracciati, preservati nello status ignorato.
- **Decision and impact:** Correzione solo test e trace, nessun cambio a schema, API, permessi o runtime. Non serve una security review automatica di nuovi componenti core, perché non vengono modificati. Nessuna migration o prova sulla demo.
- **Next action:** Writer singolo e verifiche indipendenti; nessun amend o force-push.

### Parent skill access follow-up checkpoints

#### Checkpoint 2026-10-27T22:24:54+01:00: diagnosi confermata e correzione autorizzata

- **Event:** L'utente segnala che l'orchestratore dichiara di non avere skill_list e autorizza esplicitamente di correggerlo prima della CI.
- **Planner prediction:** Tutti gli agenti del progetto, incluso il parent, devono poter usare le skill con i normali permessi di lettura.
- **Subagent claims:** Quattro locator, analyzer e pattern finder confermano la separazione fra catalogo root chiuso e tool knowledge creati soltanto per i figli.
- **Orchestrator finding:** La precedente conferma universale era troppo ampia. Il test di condivisione verificava che il parent ricevesse il risultato del figlio, non che potesse chiamare direttamente skill_list/read. Non è un problema del salvataggio UI e non si corregge aggiungendo tool client o cambiando l'agente.
- **Independently verified facts:** Query root Make read-only su demo: agente indicato è orchestrator del Demo Team, read/list/stat true, skill_list/skill_read e cron già in tools_enabled. In loop.go root tools è delegate_task/set_chat_title, poi cron e client; delegate.go risponde unknown_tool agli altri. child.go usa buildSubagentTools e prompts.go aggiunge read_skills soltanto ai figli. Branch, remoto e ChezMoi verificati; correzioni CI e dati utente preservati.
- **Decision and impact:** Complessità medium+ per autorizzazione e dispatch core, ma root cause e meccanismo correttivo sono deterministici: writer singolo, nessuna race. Riutilizzare le due schema/tool primitive esistenti con whitelist esatta e gate read/list prima dell'esecuzione. Nessuna concessione di write, generic filesystem, code o altri tool. Prompt parent limitato ai tool effettivamente esposti. Security focalizzata obbligatoria.
- **Next action:** Implementazione delegata, test parent senza figlio, errori/negativi/eventi e copertura delta almeno 80%; aggiornamento del gateway senza perdere modifiche dell'utente né interrompere turni attivi.

#### Checkpoint 2026-10-27: parent read-only verificato e gate passati

- **Event:** Fix root e correzioni CI verificate sullo snapshot immutabile source-v17.
- **Planner prediction:** V-004 richiede prova del catalogo e dell'esecuzione del parent senza delega, con i soli permessi read/list.
- **Subagent claims:** Backend aggiunge parent_skills.go e 11 test con subcase; riusa schema e executor dei figli, senza modificare API, schema o definizione agente. Docwriter chiarisce i due tool del parent e i generici riservati ai figli.
- **Orchestrator finding:** Handler instrada solo skill_read/list dopo whitelist, permessi e lifecycle; il gate per-call di admission resta prima del dispatch. Shared builder evita duplicati e preserva l'ordine child. Guidance limitata ai tool disponibili e senza corpo skill; eventi e accounting root coerenti, persistenza metadata-only invariata.
- **Independently verified facts:** Lettura completa dei nuovi file e diff. Root Make Go full race: 2896 pass su 37 package, 188 skip condizionali preesistenti; vet/build PASS, golangci-lint 2.13.2 globale 0 issue. Go delta 111/111 linee strumentate proxy, 100%. PHP test di rollback 1/16 PASS, poi intera inventory Feature/Unit 4024 PASS, uno skip condizionale esistente, 20819 asserzioni, Pint 1122 PASS. Primo tentativo PHP completo con Xdebug oltre il limite di 20 minuti: interrotto soltanto il processo nel testing privato, stessa inventory rieseguita senza coverage, nessun test saltato per ottenere verde. Nessun codice PHP applicativo cambiato.
- **Decision and impact:** Pacchetto `/home/lorenzo/.cache/envai-parent-skills-20261027/evidence/parent-skills-review-package.json`, SHA-256 `bf868459ab84ae1f352bdd90ccc37da0f3dda6685616a94f0149f8378c8c3134`: quality-gate-a PASS e security-review-specialist-a PASS, read-only/response-only. Advisory non bloccante: tre casi di parsing usano un FS non contante; i gate di autorizzazione usano invece il contatore e zero accessi è dimostrato. Tutti i test precedenti mantenuti; rimosso solo un helper mai chiamato, non un test.
- **Next action:** Solo gateway demo, dopo preflight corrente; nessuna migration o cambio utente.

#### Checkpoint 2026-10-27T23:39:25+01:00: fix parent attivo sulla demo

- **Event:** Gateway nuovo attivato da source-v17 e verificato indipendentemente dal leader.
- **Planner prediction:** V-004 prevede il refresh del solo gateway senza perdere i cambiamenti dell'utente intervenuti dalla prima promozione.
- **Subagent claims:** Operatore sostituisce solo gateway via root Make, dopo idle e nuovo baseline corrente; tutti i dati e gli altri sette container restano identici.
- **Orchestrator finding:** La skill utente esistente e gli aggiornamenti di tools_enabled non vengono toccati. La definizione corrente ha list/read true, mentre i nomi manuali possono essere inesatti: l'accesso nativo ora dipende dai permessi e non da quella lista. Non serve ricreare agente o chat, e non è stato inviato alcun turno a un provider reale per collaudare.
- **Independently verified facts:** Nuovo gateway `35549eb8b447fe0afe9d2cab5bfee81d07c7996973dba7b43efa2a103069091a`, immagine `sha256:396ef21999ea146a858b28c63962b686deb28fcf2a3649af2850770bf3be6bac`, revision `ffcca68cf43b7c0e24014ec0851faef5bc78c2585035bcd577802da16b979c68`. Il leader conferma 8 health e 7 ID invariati, immagine/revision esatte, HTTP reali su entrambe le origini (healthz/skills/JWKS 200, ATP capabilities guest 401), 9 hash del delta invariati. Confronto immediatamente prima/dopo: business 53/2848 e FFS 8/5 esattamente uguali, zero audit nuovi, un project_skill utente preservato. Ledger 63, grant 52/12, spool e attività zero; env uguale in memoria e segreti non stampati. Nessun altro restart, DDL, key o seed. Testing PHP e suo volume eliminati; demo lasciata accesa.
- **Decision and impact:** V-004 completata lato codice/demo. Vecchia immagine gateway 2fc4 conservata per recovery solo immagine, non la più vecchia phase1. Prove private in `/home/lorenzo/.cache/envai-parent-skills-20261027/evidence/`, inclusi promotion-postcheck e metadata compare. Riprendere V-003 per pubblicazione e CI.
- **Next action:** Commit correttivo e push autorizzati, poi attendere tutti i run remoti; nessuna dichiarazione anticipata di CI verde.

#### Checkpoint 2026-10-27T23:55:44+01:00: pubblicazione correttiva e CI verde

- **Event:** Commit `097fe450a48e0a95580a5eb9b06cf75538c2d4e5` e push autorizzati sulla stessa branch; quattro workflow CI e otto check della PR 53 PASS.
- **Planner prediction:** V-003 non si chiude sul solo risultato locale, ma richiede la successiva CI remota senza test indeboliti.
- **Subagent claims:** Nessuno nuovo; pubblicazione e attesa CI eseguite dal leader.
- **Orchestrator finding:** I due errori iniziali sono corretti: golangci-lint e PHPUnit passano. Console invariata rispetto al commit precedente: il primo browser run cattura un GET legittimo della skill workspace ancora in volo dopo il conteggio iniziale; non è una regressione del parent Go. Un solo rerun completo del job verifica la nondeterministicità senza cambiare aspettative o introdurre skip.
- **Independently verified facts:** Execution CI 40596648008 PASS, Control 40596648035 PASS, Release/edge 40596648036 PASS, Console 40596648014 PASS al secondo tentativo (job 122517340497). Otto check finali PASS: Go race, lint, debug UI contract, PHPUnit, Pint, console quality, edge integration e release Python. Il primo fallimento Console resta visibile nel tentativo precedente: filesystem.spec.ts:239, expected tre richieste ma ricevuta una quarta lettura del dettaglio; file non modificato dal delta. Git remoto e locale allineati sul fix, indice e tracked worktree puliti, artefatti utente esclusi.
- **Decision and impact:** Chiudere V-003 e V-004. Non correggere codice frontend fuori delta per mascherare una race preesistente; segnalarla come advisory. Pubblicare la sola chiusura Markdown in un commit distinto, senza nuove review automatiche di codice o sicurezza.
- **Next action:** Consegna finale e registrazione compatta del fix nell'operazione già esistente; demo resta accesa.

## Plan-variation ledger

### Variation V-001: indisponibilità della coppia documentale

- **Baseline reference:** Fase 2, slice documentazione e governance; fase 4, correzioni di conformità.
- **Discovered evidence:** Entrambi i writer configurati rifiutano il budget massimo della richiesta con OpenRouter 402 prima di iniziare; dettagli per membro nel checkpoint.
- **Decision:** Nessun aggiramento mediante altri ruoli o modifica delle configurazioni agent non richiesta. Proseguite solo implementazioni e verifiche indipendenti, poi handoff bloccato.
- **Scope and downstream impact:** Nuova DRC, chiarimenti DRC/EXP, guida feature/console e grant runbook restano mancanti; quality FAIL non derogato. La prova del ruolo tramite PgBouncer resta da completare.
- **Approval:** Requisiti funzionali e branch confermati dall'utente; nessuna autorizzazione a saltare gate o a riconfigurare i modelli.
- **Resolution:** Aperta, serve ripristinare disponibilità/credito o budget dei writer configurati prima della chiusura.

### Resolution of variation V-001: disponibilità ripristinata e gate superato

- **Baseline reference:** Variation V-001 e checkpoint di handoff bloccato.
- **Discovered evidence:** Ripristino riferito dall'utente, writer documentali nuovamente disponibili; correzioni documentali verificate e sette test di trasporto PgBouncer effettivamente passati.
- **Decision:** Ripresa del medesimo piano, senza cambiare la coppia di ruoli, le assegnazioni dei modelli o i requisiti funzionali.
- **Scope and downstream impact:** Tutti i documenti mancanti sono presenti; quality-gate-a PASS chiude il blocco senza deroghe.
- **Approval:** Approvazioni funzionali e della branch originali mantenute; nessuna pubblicazione o operazione sulla demo autorizzata implicitamente.
- **Resolution:** Chiusa nel checkpoint quality PASS e chiusura verificata.

### Variation V-002: attivazione completa della demo richiesta successivamente

- **Baseline reference:** Non-goal originario di nessun rollout e requisito migration, grant, consumer della feature.
- **Discovered evidence:** L'utente richiede la nuova UI demo; la migration e il runtime mancanti impedirebbero una pagina funzionale. Dopo la domanda di scope, risponde procedi autorizzando esplicitamente anche questi interventi senza reset.
- **Decision:** Aggiunto follow-up operativo in tre passi: preparazione privata e backup; promozione con consumer quiescenti e sole tre migration pending schema-only; verifiche di dati, ACL, health, UI e CRUD non a pagamento.
- **Scope and downstream impact:** Demo locale soltanto, nessuna pubblicazione Git, modifica all'applicazione, seed, nuova credenziale o chiamata paid. Il contesto di build deve includere i file non tracciati già nel pacchetto revisionato; i vecchi guard di primo provisioning restano invariati.
- **Approval:** UI e attivazione backend autorizzate dall'utente nel follow-up. Reset e cancellazione di dati preesistenti esclusi.
- **Resolution:** In corso; subordinata a backup e prove indipendenti, quality e sicurezza operativa proporzionate.

### Resolution of variation V-002: demo aggiornata e verificata

- **Baseline reference:** V-002 e i suoi checkpoint operativi.
- **Discovered evidence:** Backup validi, sei migration schema-only applicate, grant SELECT isolato, console/gateway nuovi, due gate di readiness e quality correttivi passati, postflight reale completo e controlli indipendenti finali PASS.
- **Decision:** Chiudere il follow-up come completato, mantenendo la demo accesa e le evidenze/backup privati.
- **Scope and downstream impact:** UI disponibile sulle origini VPN/loopback esistenti; nessun dato vecchio eliminato o riassegnato e nessuna modifica dell'applicazione dopo i gate precedenti.
- **Approval:** Attivazione completa autorizzata dall'utente dopo la domanda esplicita su migration, grant e runtime, senza reset.
- **Resolution:** Chiusa nel checkpoint finale delle 20:32.

### Variation V-003: correzione della prima CI remota

- **Baseline reference:** Fase 3, verifiche upstream e lint; fase 4, chiusura e successiva pubblicazione autorizzata.
- **Discovered evidence:** La suite locale mappata non includeva il test storico di rollback parent, e vet non sostituisce golangci-lint. La prima CI remota identifica entrambi gli errori; i test Go e la console passano.
- **Decision:** Aggiungere il percorso migration upstream alle verifiche e il lint esatto della CI, correggendo soltanto i due test. Non cambiare i requisiti o i vincoli FK corretti del prodotto.
- **Scope and downstream impact:** Due file di test e le trace esistenti; nessun deployment o schema nuovo. Nuovo commit correttivo sulla stessa branch/PR 53.
- **Approval:** L'utente risponde sì alla proposta esplicita di correggere, committare e ripetere CI.
- **Resolution:** In corso, chiudere solo con gate locale e tutti i run remoti passati.

### Variation V-004: accesso nativo read-only del parent alle skill

- **Baseline reference:** Ipotesi originaria: snapshot condiviso e tool normali per tutti gli agenti; fase 3, parent e subagenti.
- **Discovered evidence:** Il parent condivide st.fs ma non il catalogo o dispatcher dei due tool. La prova precedente di risultati delegati non dimostra accesso diretto; conferma data all'utente corretta esplicitamente.
- **Decision:** Esporre e instradare soltanto skill_list e skill_read nel root in base a list/read, riusando primitive skill esistenti. Aggiungere guidance coerente, eventi knowledge e accounting metadata senza leggere skill in automatico nel prompt.
- **Scope and downstream impact:** Runtime Go e regressioni del parent, security/quality core, solo gateway demo da aggiornare dopo PASS. Configurazione dell'agente e altri servizi invariati; nessuna nuova API, tabella, credenziale o permission.
- **Approval:** L'utente risponde sì, assolutamente sì alla proposta esplicita di correggere prima di riprendere CI; autorizzazione al refresh demo nell'ambito della stessa feature già attivata.
- **Resolution:** In corso; V-003 resta aperta fino alla successiva CI verde.

### Resolution of variations V-003 and V-004: parent e CI chiusi

- **Baseline reference:** V-003 prima CI remota e V-004 accesso diretto del parent.
- **Discovered evidence:** Fix runtime testato senza figli, gate quality/security PASS, solo gateway demo sostituito con dati e sette servizi intatti; commit correttivo pubblicato e tutti i quattro workflow remoti verdi.
- **Decision:** Entrambi i follow-up completati. La precedente conferma troppo ampia sull'accesso del parent è corretta dal codice e da una regressione specifica, non soltanto dalla documentazione.
- **Scope and downstream impact:** Due tool nativi read-only esposti secondo read/list, nessuna nuova API, tabella, credenziale o capacità di scrittura; agenti e skill utente preservati.
- **Approval:** Correzione e pubblicazione autorizzate dall'utente; priorità al bug parent confermata esplicitamente prima di riprendere CI.
- **Resolution:** Chiuse nel checkpoint CI verde. Advisory Console noto, invariato, non bloccante e non nascosto.

## Closure evidence

### Final outcome

Completato e pubblicato su `feature/user-company-projects`, PR 53: feature `107968e` seguita dal fix `097fe45`. API e console gestiscono le skill condivise; orchestratore e subagenti le leggono dal medesimo snapshot per-turn. Il parent riceve direttamente skill_list/read secondo i permessi, senza delega e senza accesso write o code aggiunto. Demo aggiornata e healthy, dati e skill dell'utente preservati, zero nuove migration/grant/login per il fix parent. Tutti i workflow del fix PASS; Console passa dopo un solo rerun completo di un test preesistente invariato e nondeterministico. Nessun amend, force-push, seed o chiamata paid. One-off e database testing rimossi; demo e backup lasciati disponibili.

### Quality and security evidence

Quality finale PASS sul pacchetto R2 SHA-256 `4725858579b437666a84aa3fe0fd2a71e6cc3c56d701cff5af3e4826254525eb`; security PASS sul pacchetto originale SHA-256 `1a3904ed97b58d97609868694ed5c4e61d59aea5f18d0d5c82db5c8b273cc875`, mantenuto con verifica byte-per-byte dei 61 file applicativi invariati. Entrambi i judgment sono read-only/response-only. Test, copertura e limiti sono dettagliati nei checkpoint e nei JSON sotto `/home/lorenzo/.cache/envai-project-skills-20261027/evidence/`. Nessun esito remoto CI, provider live, corpus reale, smoke FFS o browser con backend reale viene dichiarato.

Quality e security operativi: preparazione R2 `1badf884445f2dd4186e37c17025a79f6651121000432217d64f91f301b647da` PASS, correzione/resume R3 `13a42e83b2c39bd1a59518ef0e74c1a55bd4e5fadb50c27d8db51cb69cc785bd` PASS; quality asset/postflight R4 `c5d64a8a3a9768f171830eaff9936a6e328f1fe942849882e62d663a240612dd` PASS, security core R3 invariata. Prove live e backup sotto `/home/lorenzo/.cache/envai-project-skills-demo-20261027/metadata/`. L'assenza di prove live nel primo pacchetto applicativo è un limite storico: è ora integrata da HTTP e CRUD reali non a pagamento, ma non da un turno SSE autenticato o provider live.

Fix parent: quality-gate-a e security-review-specialist-a PASS sul pacchetto `parent-skills-review-package.json`, SHA-256 `bf868459ab84ae1f352bdd90ccc37da0f3dda6685616a94f0149f8378c8c3134`. Prove indipendenti e snapshot source-v17 conservati sotto `/home/lorenzo/.cache/envai-parent-skills-20261027/evidence/`. Copertura delta Go 111/111, 100% come proxy di riga; la sola chiusura Markdown ha test e copertura eseguibili N/A, con lint/link/diff statici.

### Operation record

[Operazione delle skill condivise di progetto](../operations/2026-10-27-project-shared-skills.md), con update di attivazione demo e successiva correzione del parent/CI, collegata a questo piano senza duplicarne il ledger.
