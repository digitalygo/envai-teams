---
document_type: mycelium-plan
plan_id: 2026-10-21-console-foundation
status: completed
created_at: 2026-10-21
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-21
last_updated_at: 2026-10-22
---

# Console Next.js con login e dashboard

## Current execution snapshot

- **Status:** Completed localmente, con verifiche indipendenti e risorse effimere rimosse.
- **Baseline identity:** `2026-10-21-console-foundation`, versione 1.
- **Execution baseline:** `5ae12ad33470c3c0b90e5c6607e79ffb8dc52723`, branch `feature/user-company-projects` già autorizzato; quality cursor iniziale sullo stesso SHA.
- **Active phase:** Fasi 1-3 chiuse; nessuna pubblicazione eseguita.
- **Last verified checkpoint:** 2026-10-22: root Make su checkout senza dipendenze, UI, immagine di produzione, gate e cleanup verificati.
- **Last successful checks:** 110 unit test, 25 browser test, lint/format/typecheck/build, reale flusso Laravel, intera integrazione edge, 249 test del motore CI, regression Make/harness e actionlint PASS. Coverage linee 252/253 (99,6%), funzioni 64/64 (100%), rami 158/162 (97,53%).
- **Open blockers:** Nessuno. CI dichiarata ma non eseguita su GitHub, nessun commit/push/deploy; immagine console compilata ma non aggiunta alla pubblicazione automatica dei tre componenti esistenti.
- **Required approvals and gates:** Nuova UI autorizzata esplicitamente dopo il precedente limite di scope. Quality sulle slice eseguibili; security focalizzata sull'integrazione edge/auth-cache, non review indiscriminata del backend immutato. Nessun commit/push/deploy autorizzato in questo incarico.
- **Next action:** Consegna all'utente delle basi e dei comandi documentati; ulteriori schermate, pubblicazione e deploy richiedono un nuovo incarico.

## Planner baseline

### Problem statement

Creare `apps/console` in questo monorepo con Next.js, pagina di login e dashboard che mostra l'utente autenticato. Riutilizzare integralmente le sessioni Laravel; aggiungere logout per chiudere il ciclo. Nessun secondo backend, NextAuth, schema, endpoint o autenticazione simulata nel prodotto.

### Research and evidence

- [Regole repository](../../../AGENTS.md) e [contribuzione](../../../.github/CONTRIBUTING.md): root Makefile, test delta, niente commenti nuovi, seed locali e nessun reset implicito.
- [Tenancy](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md) e [aspettativa company/progetti](../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md): sessioni umane, CSRF, separazione dalle key. Il vecchio limite UI riguarda la consegna tenancy, superata per questa slice dall'incarico esplicito.
- `CsrfAuthAction`, `LoginAuthAction`, `MeAuthAction`, `DestroySessionAuthAction`, `LoginAuthRequest` e `Auth/UserResource` verificati direttamente: GET csrf restituisce `data.csrf_token`; login/me restituiscono `data` con id, nome, email, verifica email e flag globale. Logout è 204. Login errato è 401, non 422; qualsiasi Authorization sulle route auth è rifiutato.
- L'utente non verificato può leggere `/auth/me`; la dashboard non deve confondere il flag globale con un ruolo company. Login/logout ruotano la sessione/token; acquisire un CSRF valido prima di ogni mutazione, senza avviare bootstrap concorrenti.
- Nessuna console o vincolo di framework precedente. Next.js 16.4 e patch di sicurezza verificati tramite fonte ufficiale; il writer risolve le versioni stabili disponibili e conserva il lockfile, senza affidarsi a versioni ipotetiche.

### Hypotheses, decisions, and rationale

- Next.js App Router e TypeScript, export statico con basePath `/console`, pagine login/dashboard e shell iniziale senza dati personali. API same-origin `/api/v1/auth/*`; nessun dato utente al build e nessun runtime Node necessario in produzione.
- Axios, TanStack Query, Zod, Tailwind/shadcn e next-intl; Bun con lockfile. Non introdurre Zustand senza una necessità di stato UI condiviso.
- Login email/password con errori accessibili e stati pending; dashboard visibile soltanto dopo `/me`, redirect su 401, errore di rete distinto da credenziali errate, logout con pulizia della cache e gestione corretta degli errori. Nessuna password, token o identità in storage persistente.
- Interfaccia italiana, responsive, sobria: superfici chiare calde, contrasto elevato e un accento, ispirazione al riferimento locale PostHog senza copiarne asset o marchi. Nessuna statistica finta, link inattivo o immagine generata.
- Edge inoltra solo `/console` e `/console/*` al server statico separato; tutti i percorsi API, `/admin`, health e streaming restano funzionanti. Verificare il layout effettivo dell'export e i path asset, non presumere che basePath modifichi le directory fisiche.
- Aggiungere cache-control no-store sulle risposte auth via edge, senza cambiare la logica Laravel. Nessun URL API ambientale nel bundle: la stessa immagine funziona sotto il dominio del deploy.
- Tooling e container della console indipendenti, comandi root Makefile e CI dedicata riusabile come gate di release. Non estendere il motore di pubblicazione immagini in questa fondazione; documentare il build esplicito dell'immagine console.

### Planned phases

#### Phase 1: UI e client auth

- **Objective:** Console funzionante, tipizzata e testabile contro il contratto Laravel.
- **Planner predictions:** Nuovi file soltanto in `apps/console/`; configurazione Next, componenti, traduzioni, servizi/hook, test e lockfile.
- **Proposed steps:** Scaffold minimo, componenti accessibili, client/API validation, login e session guard, dashboard dati reali, logout e gestione errori/cache.
- **Predicted verification:** Lint, typecheck, build statico e test con almeno 90% coverage della logica applicativa; browser su caricamento, login errato/corretto, reload, scadenza, logout e viewport mobile.
- **Completion criterion:** Nessun dato finto o auth locale; tutte le transizioni coperte, nessun dato privato nell'HTML statico e nessun flash di dashboard non autorizzata.

#### Phase 2: edge, tooling e integrazione

- **Objective:** Esecuzione riproducibile e same-origin senza regressioni sulle API.
- **Planner predictions:** Root Makefile/compose/gitignore, Dockerfile console e server statico, Caddy edge e test, workflow CI dedicato e gate di release. Nessuna migration o modifica PHP applicativa.
- **Proposed steps:** Runner Node/Bun, static runtime non privilegiato, route precisa della console, auth no-store, smoke del routing e harness privato per Laravel reale.
- **Predicted verification:** Build immagine e runtime smoke, test edge vecchi e nuovi, statiche CI, integrazione HTTP con cookie/CSRF contro database effimero migrato da Laravel e `DemoFixtureSeeder` eseguito solo in local.
- **Completion criterion:** UI e asset serviti sotto `/console`, autenticazione reale dimostrata, API/streaming/admin/legacy invariati, nessun servizio principale toccato.

#### Phase 3: accettazione e documentazione

- **Objective:** Consegna verificata con comandi utilizzabili e risorse temporanee rimosse.
- **Planner predictions:** Documentazione console e precisazione del vecchio scope UI nelle autorità, operation record riusando eventuali evidenze pertinenti.
- **Proposed steps:** Verifica indipendente del leader, QA visiva desktop/mobile, quality gate, security focalizzata dell'edge, correzioni e cleanup del solo task.
- **Predicted verification:** Manifest congelati, log e coverage, screenshot, Markdown/link e diff-check, risorse e artefatti utente invariati.
- **Completion criterion:** Gate applicabili PASS, limiti espliciti e nessuna risorsa effimera attiva salvo richiesta dell'utente.

## Execution ledger

### Ledger rules

Baseline precedente congelato prima delle modifiche. Il leader aggiorna lo stato e distingue claim dei writer da verifiche indipendenti; nessun subagent modifica questo piano.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-21: avvio autorizzato

- **Event:** Avvio della console dopo la scelta esplicita di Next.js nel monorepo.
- **Planner prediction:** Scope ridotto a login, utente autenticato e logout, senza nuova logica server.
- **Subagent claims:** Locator e analyzer confermano endpoint disponibili e assenza di console precedente.
- **Orchestrator finding:** BasePath isolato evita collisioni con `/admin` e API; il contratto effettivo prevale sulla frase documentale che attribuisce 422 al login errato.
- **Independently verified facts:** Chezmoi exit 0; pull fast-forward già allineato; letto il codice auth, Caddy e Compose; Bun assente sull'host, runtime container necessario; nessun dato applicativo letto o modificato.
- **Decision and impact:** Due writer su ownership disgiunte: frontend in apps/console, backend su integrazione e harness privato. Provider di backend-dev-a e quality-gate-a indisponibili per errori 402 precedenti, usare i rispettivi fallback; backend-dev-c escluso per l'incidente già documentato.
- **Next action:** Implementazione e test, senza pubblicazione automatica.

#### Checkpoint 2026-10-21: UI e sessione verificate

- **Event:** Console realizzata e corretta dopo ispezione indipendente; nessun endpoint, principal o schema aggiunto.
- **Planner prediction:** UI client-only, stato server in TanStack Query, CSRF/sessioni Laravel, dashboard soltanto dopo identità verificata.
- **Subagent claims:** Frontend consegna inizialmente 80 test e 23 E2E; i successivi incarichi correttivi mantengono tutti i casi e aggiungono prove su cache, transizioni, formatter e contrasto.
- **Orchestrator finding:** Corretti cached user A dopo login B, dati vecchi prioritari su un errore 401, mancata rivalidazione dopo mount/focus, credenziali trattenute dalla mutation e pannello mobile che spingeva il form sotto la prima schermata. La dashboard mostra flag globale e verifica email reali senza inventare ruoli company. Tolte promesse di schermate gestionali non ancora implementate.
- **Independently verified facts:** Root Make su workspace privato nuovo: install/lint/formatcheck/typecheck/test/build/E2E PASS. 110 test unitari, 25 browser test, zero test eliminati o saltati. Coverage 99,6% linee, 100% funzioni, 97,53% rami. Verifica Browser Use contro PHP/PostgreSQL/Caddy reali: login errato 401, login corretto, nome/email del seeder locale, reload, redirect dell'utente già autenticato, logout e ritorno protetto da guest; storage browser vuoti. Desktop 1440 e mobile 320 px senza overflow, bottone a 533 px di una viewport da 700. Contrasto border input corretto da 1,33 a 3,61; placeholder 6,72 e bottone 5,57. Nessun dato utente nell'export statico.
- **Decision and impact:** Frontend accettato sul package di 63 file `bae85a68df735d1be99f22ec0e5a040502a42abad17b1ebbd45a112876ab5fbd`. TypeScript 6.0.3 scelto perché l'ESLint Next installato richiede una versione sotto 6.1; non è un downgrade di un progetto precedente. Primitive UI native in stile shadcn, non dichiarate generate dal CLI.
- **Next action:** Verificare integrazione edge/tooling e tutti i prerequisiti di una macchina senza dipendenze.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-21: edge, log e reale Laravel

- **Event:** Integrazione same-origin realizzata e verificata; corretto il log di credenziali CSRF introdotte dal nuovo client.
- **Planner prediction:** `/console` isolato, API e streaming invariati, runtime statico non privilegiato e auth no-store.
- **Subagent claims:** Backend implementa Dockerfile console, runner, route, CI e harness. L'HTTP del primo harness dava 500 mentre la CLI autentica correttamente.
- **Orchestrator finding:** `artisan serve` rimuove variabili dal processo HTTP quando ricarica un `.env` presente: nel solo harness è stato usato `--no-reload`, senza modificare Laravel. Il vero export produce `out/login/index.html`, non `out/console/login/index.html`. La prima CLI Make esportava variabili prima dei default e produceva path vuoti; ordine corretto e regressioni aggiunte. Il confronto delle liste workflow ha richiesto aggiornare il test canonico di ownership alla nuova CI, non indebolirlo.
- **Independently verified facts:** Tutti i vecchi test edge, flush SSE, health, legacy 404, query redaction e percorsi PHP rimangono verdi. Nuove prove live: redirect console/asset/404, path neighbor `/consolefoo`, auth no-store con neighbor escluso, runtime uid 65534/capability rimossa. Un probe sintetico del leader aveva dimostrato CSRF nei log; aggiunti filtri canonici `X-Csrf-Token` e `X-Xsrf-Token`, con test di forwarding originale e assenza nei log di successo e 502, insieme a Cookie/Authorization. Nuovo probe del leader conferma assenza. Actionlint 1.7.12 e 249 test Python PASS, più regression Make e harness esistente.
- **Decision and impact:** Security focalizzata `PASS` sul package iniziale completo `0a3173293ddaf7e7a9490a70094729be39b7cc97e8e6328dc902b1f4ea88a7d9`; quality frontend e integrazione `PASS`. CSP/frame-ancestors resta hardening opzionale, non finding bloccante. Runtime con rete fra servizi verificato su Docker perché Podman locale manca di aardvark-dns; dove compatibile è stato usato Podman. Nessuno stack principale è stato avviato.
- **Next action:** Riprodurre install/build/test-edge da dipendenze completamente vuote prima della chiusura.

#### Checkpoint 2026-10-21T22:58:18Z: prerequisiti di clean checkout corretti e verificati

- **Event:** Verifica da checkout vuoto riuscita con la configurazione root reale, senza eccezioni nell'harness.
- **Planner prediction:** I comandi pubblici devono funzionare autonomamente in CI e per un nuovo contributore.
- **Subagent claims:** Prima prova privata con tmpfs più grande non sufficiente ad accettare i default pubblici; respinta come prova conclusiva. Due tentativi Podman di installazione vuota sono stati fermati per incompatibilità DNS già nota, senza dichiarare PASS.
- **Orchestrator finding:** `test-edge` chiamava `console-build` senza installare dipendenze: aggiunta dipendenza ordinata da `console-install`, provata dal test Make. Il cache Bun nel `/tmp` da 512 MB causava ENOSPC; collocarlo dentro i sorgenti faceva analizzare dipendenze al lint. Soluzione definitiva: mount dedicato `/bun-cache`, directory host sorella del workspace, creata con l'UID del contributore. Docker conferma OOMKilled al limite di 2 GB: solo il tooling passa a 4 GB, non il runtime statico da 256 MB.
- **Independently verified facts:** Leader ha usato root `compose.yaml`, env file `/dev/null`, progetto unico e `run --no-deps`: da tre directory assenti, install 488 pacchetti, lint/format/typecheck/110 test/build/25 E2E tutti PASS. Un secondo workspace/dependency/cache completamente vuoto ha eseguito `make test-edge`: install in 11,21 s, build in 16,6 s e intera suite edge PASS. Ripetuti 249 test Python, regression Make/harness e actionlint. Log `leader-separate-cache-console-*.log`, `leader-release-clean-edge.log` e `leader-latest-*.log` sotto H privato.
- **Gate evidence:** Overlay di quattro file `e08444e967e7416ff0d376aa8d10425b74c7a60e872925a818cbbc6ec11fe6bc` quality `PASS`. Cambiamenti successivi al security review limitati a dipendenze Make, cache e limite memoria del tooling; nessuna nuova superficie applicativa auth/API/schema. Frontend e regole edge identici al package security già verificato. Configurazione e wiring non hanno una percentuale di line coverage strumentata: sono provati dai test di esecuzione pulita e routing, non dichiarati coperti artificialmente al 100%.
- **Decision and impact:** Accettare i default pubblici corretti, mantenendo hardening runtime e test esistenti. Nessuna soglia ridotta o test saltato.
- **Next action:** Compilare anche l'immagine di produzione completa, rimuovere risorse e scrivere operation record.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-22: consegna locale e cleanup

- **Event:** Fasi 1-3 completate; implementazione lasciata non committata sul branch autorizzato.
- **Planner prediction:** Consegna con log, coverage, documentazione e zero risorse effimere attive.
- **Subagent claims:** Cleanup completato sui soli progetti, immagini e cache registrati; preservati log/manifest/coverage e immagini base condivise.
- **Independently verified facts:** Leader conferma package finale di 73 file `ae7d3c32ca187f1bcf17922cfda6db315977c9bed0f1ceed98fd6912c511c286` senza drift, index vuoto, nessun container task Docker o Podman, tmp utente a 700 e binario invariato. `make console-image` sull'ultimo Dockerfile ha costruito l'immagine completa con uid 65534, poi rimossa per ID esatto. Coverage finale conservata in H/verification/final-coverage. Documentazione e autorità aggiornate limitatamente alla console account; signup/reset e schermate CRUD non implementati. Nessuna key/API aggiunta, provider live o database applicativo toccato.
- **Decision and impact:** Consegna locale verificata, non esito GitHub: CI configurata ma nessun nuovo commit/push. L'immagine console va costruita esplicitamente; la pipeline dei tre componenti esistenti non è stata estesa per pubblicarla. `console-dev` serve soltanto una preview senza API; il login reale passa dall'edge.
- **Next action:** Consegnare i percorsi e la guida, nessun deploy implicito.

## Plan-variation ledger

### Variation V-001: TypeScript compatibile con il lint installato

- **Baseline reference:** Toolchain stabile aggiornata per Next.js.
- **Discovered evidence:** TypeScript 7 non è supportato dal typescript-eslint incluso nella versione Next installata; peer dichiarato inferiore a 6.1.
- **Decision:** Usare TypeScript 6.0.3 con lockfile, invece di un insieme di versioni non compatibili.
- **Scope and downstream impact:** Solo tooling della nuova console, nessuna API o semantica alterata.
- **Approval:** Decisione tecnica interna alla scelta Next.js approvata; non cambia requisiti osservabili.
- **Resolution:** Lint, typecheck, build e test PASS sulle versioni risolte.

### Variation V-002: cache e memoria del tooling

- **Baseline reference:** Comandi riproducibili e runtime leggero.
- **Discovered evidence:** Cache Bun in tmpfs esaurito; lint attraversava una cache nei sorgenti; build Next effettivamente OOM al limite tooling 2 GB.
- **Decision:** Cache separata persistente solo per lo sviluppo e tooling limitato a 4 GB; produzione static console invariata a 256 MB.
- **Scope and downstream impact:** Make, Compose, Dockerfile e regressioni; nessuna nuova applicazione server o dipendenza dai servizi dati per lint/build.
- **Approval:** Correzione dei comandi richiesti, nessuna nuova funzionalità o relax dei controlli.
- **Resolution:** Doppia verifica indipendente da directory vuote sulla configurazione root, quality overlay PASS.

## Closure evidence

### Final outcome

`apps/console` contiene Next.js statico, login email/password, dashboard dell'utente autenticato e logout. Sono presenti traduzioni italiane, UI responsive/accessibile, client Zod/Axios/TanStack Query, test e comandi root containerizzati, runtime statico e CI. Non sono presenti nuove API, autenticazione NextAuth, dati privati di build, statistiche fittizie o schermate di gestione non richieste.

### Quality and security evidence

| Package | SHA256 | Esito |
| --- | --- | --- |
| Frontend, 63 file | `bae85a68df735d1be99f22ec0e5a040502a42abad17b1ebbd45a112876ab5fbd` | Quality PASS |
| Integrazione iniziale, 10 file | `833b5a7e77e154581c6fca36cc6963a8005b74a5556970deeb9d4242a1103e8b` | Quality PASS |
| Security iniziale, 73 file | `0a3173293ddaf7e7a9490a70094729be39b7cc97e8e6328dc902b1f4ea88a7d9` | Security focalizzata PASS |
| Overlay default build, quattro file | `e08444e967e7416ff0d376aa8d10425b74c7a60e872925a818cbbc6ec11fe6bc` | Quality PASS |
| Manifest finale composto, 73 file | `ae7d3c32ca187f1bcf17922cfda6db315977c9bed0f1ceed98fd6912c511c286` | Hash verificato dopo cleanup, senza gate cumulativo inventato |

Log, manifest e coverage rimangono privati sotto `/home/lorenzo/.cache/envai-console-foundation-20261021/`. Zero test rimossi/saltati; tutte le verifiche del delta sono passate. Il vecchio backend PHP/Go non è stato modificato e le relative suite applicative non sono state rieseguite per i soli documenti e la nuova console; i routing reali sono stati provati tramite edge.

### Operation record

[Console account Next.js](../operations/2026-10-22-console-foundation.md).
