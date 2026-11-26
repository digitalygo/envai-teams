---
status: completed
created_at: 2026-10-27
updated_at: 2026-10-27
files_edited:
  - substrate/traces/plans/2026-10-27-project-shared-skills.md
  - substrate/traces/operations/2026-10-27-project-shared-skills.md
  - apps/console/e2e/project-skills.spec.ts
  - apps/console/messages/it/shell.json
  - apps/console/messages/it/skills.json
  - apps/console/src/app/skills/page.tsx
  - apps/console/src/components/shell/shell-nav.ts
  - apps/console/src/components/shell/shell-sidebar.tsx
  - apps/console/src/components/skills/project-skill-editor.tsx
  - apps/console/src/components/skills/project-skill-support.tsx
  - apps/console/src/components/skills/project-skills-list.tsx
  - apps/console/src/components/skills/project-skills-view.tsx
  - apps/console/src/i18n/messages.ts
  - apps/console/src/lib/skills/form-state.ts
  - apps/console/src/lib/skills/schemas.ts
  - apps/console/src/lib/skills/service.ts
  - apps/console/tests/management-shell.test.tsx
  - apps/console/tests/skills-form-state.test.ts
  - apps/console/tests/skills-page.test.tsx
  - apps/console/tests/skills-schemas.test.ts
  - apps/console/tests/skills-service.test.ts
  - apps/console/tests/skills-view.test.tsx
  - apps/control-plane/app/Actions/v1/ProjectSkill/DeleteProjectSkillAction.php
  - apps/control-plane/app/Actions/v1/ProjectSkill/GetProjectSkillAction.php
  - apps/control-plane/app/Actions/v1/ProjectSkill/IndexProjectSkillAction.php
  - apps/control-plane/app/Actions/v1/ProjectSkill/StoreProjectSkillAction.php
  - apps/control-plane/app/Actions/v1/ProjectSkill/UpdateProjectSkillAction.php
  - apps/control-plane/app/Http/Middleware/PreserveWikiRawDescriptionWhitespace.php
  - apps/control-plane/app/Http/Requests/v1/ProjectSkill/DeleteProjectSkillRequest.php
  - apps/control-plane/app/Http/Requests/v1/ProjectSkill/GetProjectSkillRequest.php
  - apps/control-plane/app/Http/Requests/v1/ProjectSkill/IndexProjectSkillRequest.php
  - apps/control-plane/app/Http/Requests/v1/ProjectSkill/StoreProjectSkillRequest.php
  - apps/control-plane/app/Http/Requests/v1/ProjectSkill/UpdateProjectSkillRequest.php
  - apps/control-plane/app/Http/Resources/v1/ProjectSkill/ProjectSkillCollection.php
  - apps/control-plane/app/Http/Resources/v1/ProjectSkill/ProjectSkillResource.php
  - apps/control-plane/app/Models/ProjectSkill.php
  - apps/control-plane/app/Policies/ProjectSkillPolicy.php
  - apps/control-plane/app/Providers/AppServiceProvider.php
  - apps/control-plane/app/Services/Cleanup/ContentCutService.php
  - apps/control-plane/database/factories/ProjectSkillFactory.php
  - apps/control-plane/database/migrations/2026_10_27_000001_create_project_skills_table.php
  - apps/control-plane/routes/api.php
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - apps/control-plane/substrate/directives/orchestration/DRC-envai-project-shared-skills.md
  - apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - apps/control-plane/tests/Feature/Http/Actions/v1/ProjectSkill/DeleteProjectSkillActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/ProjectSkill/GetProjectSkillActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/ProjectSkill/IndexProjectSkillActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/ProjectSkill/StoreProjectSkillActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/ProjectSkill/UpdateProjectSkillActionTest.php
  - apps/control-plane/tests/Feature/Services/Cleanup/ContentCleanupServiceTest.php
  - apps/control-plane/tests/Unit/Migrations/CompanyProjectTenancyMigrationRollbackTest.php
  - apps/control-plane/tests/Unit/ScenarioTestingRoleTest.php
  - apps/execution-plane/internal/fakesystem/project_skills.go
  - apps/execution-plane/internal/fakesystem/project_skills_test.go
  - apps/execution-plane/internal/orchestrator/delegate.go
  - apps/execution-plane/internal/orchestrator/loop.go
  - apps/execution-plane/internal/orchestrator/parent_skills.go
  - apps/execution-plane/internal/orchestrator/parent_skills_test.go
  - apps/execution-plane/internal/orchestrator/project_skills.go
  - apps/execution-plane/internal/orchestrator/project_skills_postgres_test.go
  - apps/execution-plane/internal/orchestrator/project_skills_runtime_test.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/skills/create_skills.md
  - apps/execution-plane/internal/orchestrator/skills/read_skills.md
  - apps/execution-plane/internal/orchestrator/store_project_skills.go
  - apps/execution-plane/internal/orchestrator/store_project_skills_test.go
  - apps/execution-plane/internal/orchestrator/tools.go
  - docs/concepts/tenancy.md
  - docs/contributing/console.md
  - docs/envai-aaas-postgres-redis-deployment.md
  - docs/guides/project-skills.md
  - docs/guides/workspace-knowledge.md
  - docs/index.md
  - docs/openapi.yaml
  - docs/reference/api.md
  - docs/self-hosting/deployment.md
  - docs/self-hosting/tenancy-cutover-runbook.md
  - docs/self-hosting/upgrades.md
  - packages/contracts/openapi.yaml
  - scripts/scenario-testing/provision-role.php
rationale:
  - Condividere istruzioni fisse tra workspace e team del progetto senza concedere scrittura agli agenti runtime.
  - Conservare isolamento e gestione delle skill workspace, riusando autorizzazione e componenti esistenti.
supporting_docs:
  - ../plans/2026-10-27-project-shared-skills.md
  - ../../../docs/guides/project-skills.md
  - ../../../apps/control-plane/substrate/directives/orchestration/DRC-envai-project-shared-skills.md
  - ../../../docs/self-hosting/tenancy-cutover-runbook.md
---

# Skill condivise e fisse di progetto

## Riepilogo delle modifiche

Aggiunta la risorsa `project_skills`, condivisa fra workspace e team del progetto, gestita tramite API Laravel e pagina `/console/skills/`. Gli agenti la vedono come skill read-only, anche quando possono scrivere skill del workspace.

L'esecuzione completa e la ripresa dopo il blocco dei writer sono registrate nel [piano delle skill condivise](../plans/2026-10-27-project-shared-skills.md). Non esisteva un'operazione da riusare per questa risorsa: le operazioni precedenti riguardavano soltanto i file dei workspace.

## Ragionamento tecnico

- Tabella separata, migration incrementale Laravel e cinque Action scaffoldate con il generatore ufficiale. Il contesto di progetto governa autorizzazione e query; il creatore rimane solo audit nullable.
- Configurazione letta da Go una volta per turno tramite il ruolo con solo `SELECT`. Il facade filesystem immutabile blocca sia `skill_write` sia `write` generico, senza ampliare i permessi di lettura.
- Precedenza built-in, progetto, workspace. Una collisione nasconde il file workspace senza cancellarlo; gli aggiornamenti API valgono dal turno successivo.
- Le skill di progetto non vengono copiate nel servizio fake filesystem. Il confine HTTP e le partizioni delle skill workspace restano invariati.
- Console e API riusano principal, sessioni, CSRF e componenti esistenti, senza nuovi ruoli o chiamate a provider. La [guida delle skill di progetto](../../../docs/guides/project-skills.md) descrive contratto e limiti.

Issue endpoint: ENVAS-82 elenco, ENVAS-81 dettaglio, ENVAS-83 creazione, ENVAS-84 aggiornamento, ENVAS-85 eliminazione.

## Impatto

- Skill disponibili a tutti gli agenti autorizzati a leggere nel progetto, con lo stesso snapshot per orchestratore e subagenti.
- Eliminare progetto o company rimuove anche il contenuto delle skill; eliminare un singolo workspace non le rimuove.
- Per attivare la feature in un ambiente occorre applicare `2026_10_27_000001_create_project_skills_table.php`, concedere il solo `SELECT` al ruolo Go e poi avviare i consumer aggiornati. Il [runbook di cutover](../../../docs/self-hosting/tenancy-cutover-runbook.md) mantiene questo ordine.
- Delta locale su `feature/user-company-projects`, HEAD `8d59919`: nessun commit, push o rollout richiesto né eseguito. Nessuna migration, seed o ricostruzione della demo; servizi demo healthy con uptime preesistente.

## Validazione

Verifiche eseguite dal leader su snapshot privati, tramite i target root Make e i relativi override isolati:

| Controllo | Esito |
| --- | --- |
| Pest delta e upstream collegati | 80 test, 1239 asserzioni PASS su PostgreSQL 18 testing |
| Pint | 1122 file PASS |
| Go completo con race detector | 2857 test/sottotest PASS, 37 package; 188 skip ambientali dichiarati |
| Go vet e build | PASS |
| Ruolo Go attraverso PgBouncer transaction | 7 test principali e 17 subtest PASS, zero skip; SELECT positivo e INSERT/UPDATE/DELETE negati con 42501 |
| Console lint, formato, typecheck, test, build, browser | Tutti i sei target PASS; 1186 unit test, 88 Playwright, export statico 16 route |
| Markdown, link e snippet | 15 file PASS, 226 target relativi e 28 snippet Bash validi; correzioni Markdown con test e copertura eseguibili N/A |
| Copertura delta | PHP 201/207, 97,10%; Go 221/240, 92,08% come proxy di riga; console 244/252, 96,83% |

Tutte le cinque Action e la Resource sono al 100% di copertura delta; ogni Request è almeno al 97%. Nessun test è stato indebolito, eliminato o saltato per ottenere verde.

Il quality gate finale è **PASS** sul pacchetto R2 SHA-256 `4725858579b437666a84aa3fe0fd2a71e6cc3c56d701cff5af3e4826254525eb`, dopo la correzione dei tre finding documentali/operativi. La security review **PASS** sul pacchetto precedente SHA-256 `1a3904ed97b58d97609868694ed5c4e61d59aea5f18d0d5c82db5c8b273cc875` rimane valida sui 61 file applicativi byte-identici; nessuna review automatica aggiuntiva su sole correzioni Markdown. Il leader ha riconfermato 76/76 hash finali dopo il judgment.

Le prove sono conservate sotto `/home/lorenzo/.cache/envai-project-skills-20261027/evidence/` e `go-pg/evidence/`; snapshot finale `source-v16`. Container, reti, volume testing, alias browser e copie delle dipendenze temporanee sono stati rimossi. Restano due advisory di sola copia non bloccanti nelle guide preesistenti, documentati nel piano. Nessuna CI remota, chiamata a provider live, prova su corpus reale, smoke FFS o browser con backend reale viene dichiarata.

## Update 2026-10-27: attivazione della demo richiesta dall'utente

### Riepilogo dell'attivazione

Dopo la prima consegna del solo codice, l'utente ha richiesto l'aggiornamento della demo e autorizzato esplicitamente migration, grant SELECT e runtime necessari, senza reset. Questa sezione aggiorna lo stato runtime storico sopra riportato: ora [Skill di progetto nella demo](http://100.115.67.57:8111/console/skills/) è attiva, insieme alle nuove API e al gateway che legge le skill condivise.

### Ragionamento operativo

Le sorgenti sono rimaste quelle di `source-v16`: tutti i 76 hash applicativi sono invariati. Il contesto completo include i file Go non tracciati già revisionati; il vecchio stager tracked-only e i guard di primo provisioning sono stati conservati, non indeboliti. L'operatore privato nuovo vive sotto `/home/lorenzo/.cache/envai-project-skills-demo-20261027/`, con file `0600` e directory `0700`, usando il root Makefile e la stessa demo Docker.

Il controllo completo ha trovato sei migration pending, non soltanto le ultime tre mostrate inizialmente: source summary wiki, metadati original-file, precisione timestamp, errore wiki, cron e project_skills. Il leader le ha lette tutte e confermate schema-only, senza DML, seed o backfill. Dopo due backup custom privati di entrambi i database, gateway e PHP sono stati sospesi; Laravel ha applicato le sei migration e il ruolo `scenario_gateway` ha ricevuto soltanto `SELECT ON project_skills`, passando da 51 a 52 grant tabella con 12 grant di colonna invariati. Nessun ruolo o segreto è stato ricreato o ruotato.

Il verificatore PDO nativo su PgBouncer si è fermato dopo il grant, prima del cambio immagini. Recovery ha riavviato gli stessi container, e una correzione limitata al client PDO del checker ha abilitato gli emulate prepares sulla sola connessione di verifica `6432`. Un resume separato ha impedito di ripetere migration, grant, backup e baseline. La seconda interruzione era l'assunzione errata che i chunk Next.js includessero il nome della route: sostituita con hash e dimensioni esatte della pagina e di tutti gli asset dell'immagine congelata. Nessuna di queste correzioni ha cambiato il prodotto o i suoi permessi.

### Impatto e stato finale

- Otto servizi healthy e demo lasciata accesa. Solo console e gateway ricreati; PostgreSQL, FFS, Redis, edge, PgBouncer e control-plane mantengono i sei ID precedenti, come volume, tre reti e due binding VPN/loopback.
- Console: container `53d19a091b4ae566339ab3e31154db5b04a4a90e434dd0f4bd3799c0df93e5fe`, immagine `sha256:e83388153911d065a8d314d5c38f3f5c8eff62d4016bbe664a5bd25be3375db0`.
- Gateway: container `fe06c146c96ca89599b5ed69fe89ac5a57105fda0cc4f584f5b8f24da2571361`, immagine `sha256:2fc4ece5d37205d91c6c121c5b76853a9a4581b6f338a488c66a154aa70c16b7`.
- Nessuna migration pending su 63. Nessun reset, seed, DB restore, nuova credenziale, key CRUD, provider live o turno a pagamento.
- Preservate tutte le 1267 righe preesistenti in 49 tabelle business e le cinque righe in otto tabelle FFS. La skill temporanea della prova è eliminata; project_skills torna vuota. Le uniche due nuove righe permanenti sono gli audit di login e logout del collaudo, strettamente attribuiti e validati; gli audit precedenti sono intatti.
- Credenziali non ruotate o riscritte e metadata del file privato invariati; non si attribuisce all'ultimo postflight un confronto byte-level dei segreti che non ha eseguito.
- Backup pre-DDL `promotion-console_demo.dump` e `promotion-envai_fake_filesystem.dump` conservati sotto `metadata/backups/`, `0600`, così come le vecchie immagini per recupero image-only. Nessun one-off residuo.

Il profilo operativo corrente è il nuovo `compose` privato, non il vecchio overlay phase1. Per leggere lo stato usare root Make con `COMPOSE=/home/lorenzo/.cache/envai-project-skills-demo-20261027/compose` e `DC=/home/lorenzo/.cache/envai-project-skills-demo-20261027/compose-exec`. Non rieseguire inizializzazione, promote, resume o collaudo CRUD già completati per un normale refresh del browser.

### Prove e gate del follow-up

- Il leader ha rieseguito 276 test sintetici del tooling; copertura Python 2829/2931, 96,52%. Nessun test eliminato, indebolito o saltato.
- Quality e security di preparazione R2 PASS su `1badf884445f2dd4186e37c17025a79f6651121000432217d64f91f301b647da`; quality e security resume R3 PASS su `13a42e83b2c39bd1a59518ef0e74c1a55bd4e5fadb50c27d8db51cb69cc785bd`. Quality della correzione asset/postflight R4 PASS su `c5d64a8a3a9768f171830eaff9936a6e328f1fe942849882e62d663a240612dd`, con security core R3 invariata.
- Target reale `demo-skills-postflight` exit 0: sessione umana e CSRF, skill temporanea creata 201, letta/modificata e ricaricata 200, eliminata 204 e successivo dettaglio 404. Confronto finale dei record precedenti PASS, audit esatti +2 PASS e pooled SELECT-only con INSERT/UPDATE/DELETE rifiutati `42501` PASS.
- Il leader ha letto il log completo e ripetuto direttamente i GET su entrambe le origini: pagina skills di 55836 byte, SHA-256 `fa00ec19e68548c84eb3c64eada25ad102739addf2e47a9bd9cc43797ea9ecde`, e 13 asset unici byte-identici all'immagine (14 riferimenti HTML). Guest 401 e JWKS 200. Otto health, ID/immagini e assenza di migration pending verificati nuovamente.
- Prove sotto `metadata/final-postflight.log`, `leader-live-http.json`, `crud-operation.json`, `crud-audit-allowlist.json` e `promotion-compare-final-*.json`. Tutti i 55 hash operator e 76 applicativi riconfermati dopo il collaudo.

Nessuna CI remota, prova di turno SSE autenticato, provider live o smoke dei file workspace dichiarata. Nessun commit, push o altro repository modificato. Il [piano](../plans/2026-10-27-project-shared-skills.md) conserva il ledger delle interruzioni e delle correzioni senza riscrivere la prima consegna.

## Update 2026-10-27: accesso diretto del parent e correzione CI

### Riepilogo della correzione

Dopo la pubblicazione della feature `107968e`, l'utente segnala che l'agente demo `agt_01M0SEED000000000000000001` non riceve skill_list. La diagnosi reale conferma che è l'orchestratore: il suo filesystem condivideva già lo snapshot, ma il catalogo e dispatcher root non includevano i tool skill. La conferma precedente era quindi troppo ampia; il test allora esistente copriva il risultato del figlio, non una chiamata diretta del parent.

Il fix autorizzato `097fe450a48e0a95580a5eb9b06cf75538c2d4e5` espone direttamente i due tool nativi read-only all'orchestratore e aggiunge la regressione mancante. La correzione comprende anche il fixture di rollback PHP e il lint dei test Go segnalati dalla prima CI. Nessuna modifica alla definizione dell'agente per aggirare il bug.

### Ragionamento tecnico del fix parent

- `skill_list` richiede `list`; `skill_read` richiede `read`, indipendentemente dai nomi in tools_enabled. Whitelist di due nomi, gate admission per-call e controllo permessi/lifecycle prima di ogni accesso al filesystem o al testo built-in.
- Schema e risoluzione delle skill sono riusati dai figli, con lo stesso st.fs immutabile per-turn e precedenza built-in, progetto, workspace. Nessun nuovo read/list/stat generico, wiki, write, skill_write, execute o server tool per il parent.
- Guidance limitata ai tool effettivamente disponibili, senza iniettare i corpi Markdown nel system prompt e senza sovrascrivere il custom prompt dell'agente.
- Eventi knowledge attribuiti al parent e accounting una volta per tentativo, senza cambiare le whitelist content-free di trace, journal e completions.
- Test di rollback aggiornato con project_skills prima del down dei parent e dopo l'up: vincoli FK e migration applicative restano invariati. Tutte le asserzioni originarie mantenute, due aggiunte. Rimosso soltanto un helper Go inutilizzato, non una funzione test; quattro selector promossi semplificati.

### Impatto e attivazione

Solo il gateway demo è stato sostituito, a consumer idle, dopo entrambi i gate PASS. Nuovo container `35549eb8b447fe0afe9d2cab5bfee81d07c7996973dba7b43efa2a103069091a`, immagine `sha256:396ef21999ea146a858b28c63962b686deb28fcf2a3649af2850770bf3be6bac`, source revision `ffcca68cf43b7c0e24014ec0851faef5bc78c2585035bcd577802da16b979c68` da source-v17.

Gli altri sette ID, env, credenziali, volume, reti e porte restano invariati. Confronto sul nuovo baseline corrente, non quello della prima promozione: 53 tabelle business/2848 righe e FFS 8/5 esattamente uguali prima/dopo. Skill dell'utente e modifiche recenti dell'agente preservate, zero nuovi audit; migration ledger 63 e grant 52/12 invariati. Nessun DDL, seed, key, login o provider paid per questo fix. Demo lasciata accesa e testing privato rimosso. Il parent può usare i tool dal prossimo messaggio, senza ricreare agente o chat.

Per leggere lo stato basta il profilo corrente. Per eventuali rebuild o ricreazioni future del gateway occorre anche l'override `/home/lorenzo/.cache/envai-parent-skills-20261027/gateway.override.yaml`, con snapshot e revision verificati; usare soltanto il vecchio profilo skills senza questo override ripristinerebbe l'immagine precedente.

### Verifiche e pubblicazione

| Controllo | Esito |
| --- | --- |
| Go completo race, vet e build | 2896 test/sottotest PASS su 37 package; 188 skip ambientali preesistenti; vet/build PASS |
| golangci-lint esatto CI v2.13.2 | 0 issue su tutti i package |
| Parent senza delega | 11 test con subcase: catalogo reale, lettura built-in/progetto/workspace, permessi/negativi, snapshot/isolamento, eventi/usage e assenza di contenuto nelle completion |
| PHP completo | 4024 PASS, uno skip condizionale preesistente, 20819 asserzioni; regression rollback separata 1/16 PASS |
| Pint | 1122 file PASS |
| Copertura delta Go applicativo | 111/111 linee strumentate proxy, 100%; test-only PHP/Go CI con copertura applicativa N/A e suite eseguite |
| Root Make e HTTP demo | Otto health PASS, sette ID preservati, immagine/revision esatte; entrambe le origini healthz/skills/JWKS 200, ATP capabilities guest 401 |

Il primo tentativo PHP completo con Xdebug superava il limite locale di 20 minuti: soltanto il processo del testing privato è stato fermato, poi la stessa intera inventory è passata senza coverage. Nessun test è stato eliminato, indebolito o aggiunto agli skip.

Quality-gate-a e security-review-specialist-a **PASS** sul pacchetto `parent-skills-review-package.json`, SHA-256 `bf868459ab84ae1f352bdd90ccc37da0f3dda6685616a94f0149f8378c8c3134`. Nove file del delta riconfermati dal leader dopo il deploy. Evidenze in `/home/lorenzo/.cache/envai-parent-skills-20261027/evidence/`; nessuna attestazione di turno reale a pagamento.

Commit e push su `feature/user-company-projects`, [PR 53](https://github.com/digitalygo/envai-teams/pull/53), senza amend o force-push. Tutti i workflow del fix terminano PASS: [Execution CI](https://github.com/digitalygo/envai-teams/actions/runs/40596648008), [Control CI](https://github.com/digitalygo/envai-teams/actions/runs/40596648035), [Release/edge CI](https://github.com/digitalygo/envai-teams/actions/runs/40596648036) e [Console CI](https://github.com/digitalygo/envai-teams/actions/runs/40596648014).

Segnale fuori delta registrato, non nascosto: Console falliva al primo tentativo su filesystem.spec.ts:239, conteggio di tre richieste prima del completamento di un quarto GET legittimo. Un unico rerun dell'intero job, con test e codice invariati, passa anche tutti gli 88 browser test. Nessuna modifica frontend collaterale; il primo tentativo resta nella cronologia. La sola chiusura Markdown ha test e copertura eseguibili N/A, con controlli statici di lint, link e diff.
