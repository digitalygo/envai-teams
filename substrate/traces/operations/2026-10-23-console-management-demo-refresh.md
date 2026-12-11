---
status: completed
created_at: 2026-10-23
updated_at: 2026-10-28
files_edited:
  - substrate/traces/plans/2026-10-22-console-management.md
  - substrate/traces/operations/2026-10-23-console-management-demo-refresh.md
  - apps/console/src/components/project-overview.tsx
  - apps/console/src/components/shell/management-shell.tsx
  - apps/console/src/lib/tenancy/project-context.tsx
  - apps/console/src/components/agents/agent-editor.tsx
  - apps/console/src/components/teams/team-editor.tsx
  - apps/console/src/components/workspaces/workspace-manager.tsx
  - apps/console/src/components/filesystem/filesystem-explorer.tsx
  - apps/console/src/lib/filesystem/service.ts
  - apps/console/src/lib/api/query-client.ts
  - docs/contributing/console.md
  - AGENTS.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - apps/console/src/app/projects/new/page.tsx
  - apps/console/src/components/projects/project-create-view.tsx
  - apps/console/src/components/shell/context-selectors.tsx
  - apps/console/src/lib/tenancy/project-creation.ts
  - apps/console/src/lib/tenancy/service.ts
  - apps/console/messages/it/tenancy.json
  - apps/console/tests/project-create-view.test.tsx
  - apps/console/tests/project-creation.test.ts
  - apps/console/tests/project-context.test.tsx
  - apps/console/tests/management-shell.test.tsx
  - apps/console/tests/tenancy-service.test.ts
  - apps/console/tests/app-pages.test.tsx
  - apps/console/e2e/project-create.spec.ts
  - apps/console/e2e/support.ts
  - apps/console/src/app/api-keys/page.tsx
  - apps/console/src/components/apikeys/api-keys-view.tsx
  - apps/console/src/components/apikeys/api-keys-manager.tsx
  - apps/console/src/components/apikeys/api-keys-list.tsx
  - apps/console/src/components/apikeys/api-key-reveal.tsx
  - apps/console/src/components/apikeys/create-api-key-form.tsx
  - apps/console/src/lib/apikeys/schemas.ts
  - apps/console/src/lib/apikeys/service.ts
  - apps/console/src/lib/apikeys/status.ts
  - apps/console/src/lib/apikeys/api-keys-form-state.ts
  - apps/console/src/lib/api/request.ts
  - apps/console/src/components/shell/shell-nav.ts
  - apps/console/src/i18n/messages.ts
  - apps/console/messages/it/apikeys.json
  - apps/console/messages/it/shell.json
  - apps/console/tests/apikeys-fixtures.ts
  - apps/console/tests/apikeys-form-state.test.ts
  - apps/console/tests/apikeys-schemas.test.ts
  - apps/console/tests/apikeys-service.test.ts
  - apps/console/tests/apikeys-view.test.tsx
  - apps/console/tests/api-request.test.ts
  - apps/console/e2e/api-keys.spec.ts
  - substrate/traces/plans/2026-10-23-console-api-keys.md
  - substrate/traces/plans/2026-10-28-api-key-dialogs-test-chat.md
  - apps/console/src/components/ui/dialog.tsx
  - apps/console/tests/ui-dialog.test.tsx
  - apps/console/tests/apikeys-copy.test.tsx
  - apps/console/e2e/dialogs.spec.ts
  - apps/control-plane/app/Services/Auth/ApiKeyService.php
  - apps/control-plane/app/Http/Requests/v1/ApiKey/StoreApiKeyRequest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/ApiKey/StoreApiKeyActionTest.php
  - apps/control-plane/tests/Unit/Services/Auth/ApiKeyServiceTest.php
  - apps/control-plane/tests/Unit/Auth/ApiKeyGuardTest.php
  - apps/control-plane/tests/Unit/Models/ApiKeyStatusTest.php
  - apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md
  - docs/reference/authentication.md
  - docs/reference/api.md
  - docs/envai-api-sdk-foundation.md
  - packages/contracts/openapi.yaml
  - docs/openapi.yaml
rationale:
  - Promuovere la console gestionale approvata nella demo locale preservando database, account, chiavi e contenuti esistenti.
  - Aggiungere il fake filesystem con database e ruolo dedicati, senza pubblicare il servizio raw.
  - Completare la creazione progetti richiesta dall'utente riusando l'endpoint e i permessi amministrativi esistenti.
  - Aggiungere la gestione delle chiavi di progetto richiesta dall'utente, proteggendo il token una tantum e soddisfacendo nella demo la dipendenza Redis della revoca.
supporting_docs:
  - ../plans/2026-10-28-api-key-dialogs-test-chat.md
  - 2026-10-24-console-team-test-chat.md
  - ../plans/2026-10-23-console-api-keys.md
  - ../plans/2026-10-22-console-management.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - ../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - ../../../docs/contributing/console.md
---

# Aggiornamento della demo console gestionale

## Summary of changes

Costruite le nuove immagini console ed edge e promossa la configurazione FFS privata sulla demo locale approvata. L'account è stato verificato tramite la route Laravel firmata standard, le letture gestionali richieste hanno restituito HTTP 200 e i cinque servizi sono rimasti attivi.

## Technical reasoning

La promozione ha usato esclusivamente il root Makefile e le definizioni private in `/home/lorenzo/.cache/envai-console-demo-20261022/`. I tre consensi richiesti sono stati passati come variabili CLI. La ricreazione controllata ha cambiato soltanto il container PostgreSQL: immagine e volume sono rimasti identici e lo snapshot prima/dopo ha verificato schema, ACL, inventario e conteggi delle tabelle Envai invariati. In seguito è stato creato il database FFS separato e migrato con il proprio ruolo senza privilegi sulle tabelle Envai.

Il catalogo modelli era vuoto, quindi è stato eseguito soltanto `ModelCatalogSeeder`. Non sono stati eseguiti migration Envai, `DemoFixtureSeeder`, reset, cleanup dei contenuti, CRUD di agenti o workspace, o richieste a provider, mail, Sprite, converter o S3 live.

L'email dell'account risultava non verificata. Un URL firmato temporaneo è stato generato con Laravel in un file privato `0600`, consumato tramite la route HTTP autenticata esistente e rimosso insieme al helper temporaneo. Nessun accesso diretto al database per aggiornare il flag è stato usato.

## Impact assessment

La demo resta disponibile a `http://100.115.67.57:8111/console/` tramite VPN e a `http://127.0.0.1:8111/console/` in locale. Le uniche pubblicazioni host dell'edge sono `100.115.67.57:8111` e `127.0.0.1:8111`; il servizio FFS non ha porte host. Il database e il volume Envai esistenti, l'account e le vecchie chiavi sono stati preservati. Non è stato creato un workspace di esempio.

La readiness del servizio FFS, il database e le letture delle collezioni sono stati verificati. Non è stata eseguita una prova di lettura o scrittura di file, download, object storage S3 o CRUD; tali capacità non sono dichiarate pronte. Non sono stati modificati file di sorgente o configurazione pubblici. I digest e gli esiti di qualità e security forniti dall'utente restano evidenza precedente e non sono stati ricalcolati.

## Validation steps

Comandi di build, promozione e verifica eseguiti dal repository root. Gli argomenti `COMPOSE`, `DC` e le approvazioni sono stati passati sulla command line, senza leggere il root `.env`.

```bash
make -f Makefile -f /home/lorenzo/.cache/envai-console-demo-20261022/verification.mk COMPOSE=/home/lorenzo/.cache/envai-console-demo-20261022/compose DC=/home/lorenzo/.cache/envai-console-demo-20261022/compose-exec demo-guard
make -f Makefile -f /home/lorenzo/.cache/envai-console-demo-20261022/verification.mk COMPOSE=/home/lorenzo/.cache/envai-console-demo-20261022/compose DC=/home/lorenzo/.cache/envai-console-demo-20261022/compose-exec demo-config demo-ffs-prepare-tests demo-http-guard-tests
make -f Makefile -f /home/lorenzo/.cache/envai-console-demo-20261022/verification.mk COMPOSE=/home/lorenzo/.cache/envai-console-demo-20261022/compose DC=/home/lorenzo/.cache/envai-console-demo-20261022/compose-exec DEMO_FRONTEND_BUILD_APPROVED=1 demo-build
make -f Makefile -f /home/lorenzo/.cache/envai-console-demo-20261022/verification.mk COMPOSE=/home/lorenzo/.cache/envai-console-demo-20261022/compose DC=/home/lorenzo/.cache/envai-console-demo-20261022/compose-exec DEMO_FFS_PG_RECREATE_APPROVED=1 DEMO_FFS_PROMOTION_APPROVED=1 demo-ffs-promote
make -f Makefile -f /home/lorenzo/.cache/envai-console-demo-20261022/verification.mk COMPOSE=/home/lorenzo/.cache/envai-console-demo-20261022/compose DC=/home/lorenzo/.cache/envai-console-demo-20261022/compose-exec DEMO_FFS_PG_RECREATE_APPROVED=1 DEMO_FFS_PROMOTION_APPROVED=1 DEMO_FRONTEND_BUILD_APPROVED=1 demo-start
make -f Makefile -f /home/lorenzo/.cache/envai-console-demo-20261022/verification.mk COMPOSE=/home/lorenzo/.cache/envai-console-demo-20261022/compose DC=/home/lorenzo/.cache/envai-console-demo-20261022/compose-exec DEMO_FFS_PG_RECREATE_APPROVED=1 DEMO_FFS_PROMOTION_APPROVED=1 DEMO_FRONTEND_BUILD_APPROVED=1 demo-verify
make -f Makefile -f /home/lorenzo/.cache/envai-console-demo-20261022/verification.mk COMPOSE=/home/lorenzo/.cache/envai-console-demo-20261022/compose DC=/home/lorenzo/.cache/envai-console-demo-20261022/compose-exec DEMO_FFS_PG_RECREATE_APPROVED=1 DEMO_FFS_PROMOTION_APPROVED=1 DEMO_FRONTEND_BUILD_APPROVED=1 demo-inventory
```

Risultati: guard e configurazione PASS; 16 test di preparazione FFS e 13 test HTTP PASS; build console/edge PASS; migrazioni FFS alla versione 4 PASS; due verifiche SQL negative con `42501` PASS; cinque servizi healthy; ownership e bind edge esatti; login, cookie, CSRF, asset e logout PASS su VPN e loopback; log privi delle credenziali cercate. Le letture autenticate `GET /api/v1/companies`, `GET /api/v1/companies/{companyId}/projects`, `GET /api/v1/agents`, `GET /api/v1/teams` e `GET /api/v1/workspaces` hanno restituito HTTP 200. `git diff --check` PASS; il riepilogo delle modifiche tracked è rimasto a 34 file, 890 aggiunte e 230 rimozioni rispetto allo stato iniziale.

I container finali sono PostgreSQL `2e3fb8c1aedcba80b96c0fdf382155f6d0e54b4f7d10dcc1f55c130207d6e163`, FFS `655b7718d2c43040a1284274cdfc28e90e0c9e68591c6b7c6e7787d54a072d6c`, control plane `5bd3bbb922d5b823f66b0a62a76be501e51ce7acc4e8e314feaca89dace589a8`, console `991a0f516b832424b3ffebc9c2fa225be1872076d509ad5ef26a82513340f669` ed edge `2e0fd1601300c2f9ccae3f0d2c3ebd66006263c8bac72103fcacf26da1f1d157`. Il piano vivente contiene i limiti e i digest di review forniti dall'utente; la revisione browser del leader resta il prossimo handoff.

## Update 2026-10-23: consegna della console gestionale verificata

### Implementazione e correzioni

La parte precedente è il report dell'operatore delegato sul solo aggiornamento runtime. I riferimenti a esiti forniti dall'utente indicavano il prompt ricevuto dall'operatore dal leader, non un'attestazione dell'utente finale. L'accettazione indipendente e l'intera implementazione sono documentate qui e nel [piano completato](../plans/2026-10-22-console-management.md).

Implementate selezione company/progetto, nuova panoramica operativa, gestione agenti e prompt/configurazione, team con orchestratore e membri ordinati, workspace ed explorer con skills e memoria. Il client usa solo le API Laravel esistenti: niente nuovo backend, auth, schema Envai o chiamata raw al FFS dal browser. I tool sono assegnabili all'agente, senza una nuova UI di registrazione dei client tool.

Le correzioni hanno coperto scope espliciti non disponibili senza fallback, cache dopo cambio progetto/utente e 401, bozze e operazioni pending, identità dei form quando una risorsa è già in cache, JSON array/oggetto realmente restituito da Laravel, campi sconosciuti conservati negli update, guard delle credenziali prima dello smoke e contenuti HTML/SVG trattati come testo. Il contesto resta nei parametri URL, mai il contenuto dei file o dei prompt.

### Prove del leader

- Sei target root console PASS: lint, formattazione, tipi, unit test, build ed E2E canonici con build normale. 506 test unitari e 49 browser, senza skip o rimozioni; coverage linee 96,67%, rami 93,30%.
- Backend reale e browser sulla precedente integrazione 8122: agenti/prompt/configurazione conservata dopo reload, team/membri, workspace, skill annidata, memoria, cancellazioni e conferma di bozza. Cross-project 404 e download testo 200.
- Demo VPN aggiornata: il leader ha rieseguito postflight FFS e auth su entrambe le origini, incluse le negative 42501 sulle tabelle Envai. Browser desktop: nuova panoramica entro la viewport da 1000 px. Browser sulla VPN: skill creata, modificata e ricaricata dal FFS reale, poi workspace temporaneo eliminato tramite API autorizzata. Mobile 320 px senza overflow ed editor a 16 px. La demo non è stata popolata con nuovi esempi permanenti.
- Quality PASS per shared/overview, agenti/team e workspace/file. L'operatore ha avuto un FAIL sullo smoke privo del controllo immediato del listener: guard corretto, 13 regressioni aggiunte, 29 test helper rieseguiti dal leader, judgment e security focalizzata PASS.

Il manifest frontend completo di 124 file è `5813dcf8673cce82208993ae1e192cb9aaf04fb58399c8925b6014f9b1b46826`; il package privato corretto è `dcb953eccbb6590b306558d50cac6eb5baf54afd64f66e2cab0198d2a56c1c18`. Hash e limiti di ciascun gate sono nel piano. La verifica FFS riguarda `/healthz` e operazioni testuali sul database, non la readiness S3: binari, upload, conversioni e object storage live non sono dichiarati configurati.

### Stato consegnato

La [demo VPN](http://100.115.67.57:8111/console/) resta accesa con cinque servizi, dati Envai preesistenti e volume preservati, nuovo FFS interno e account verificato con la normale route firmata. Nessuna esposizione raw del filesystem, modifica firewall/ACL, integrazione alpha, commit o push.

Rimossi i cinque servizi dell'integrazione privata 8122, volume e reti, più dieci reti vuote dei test. Conservati 113 file di coverage, log e manifest in `/home/lorenzo/.cache/envai-console-management-20261022/verification/`. Segreti dell'integrazione rimossi; zero match nei file leggibili, dieci file privati illeggibili e 64 symlink saltati senza escalation. Placeholder ignorati root-owned lasciati intatti; artefatti utente e tmp a 700 invariati.

Documentation-writer-a era indisponibile per errore provider 402 e il fallback B ha esaurito il budget alla rifinitura. Il leader ha applicato soltanto le correzioni minime di accuratezza e stato consentite ai Markdown esistenti. Nessun altro ruolo ha sostituito i writer per aggirarne i vincoli.

Per un arresto usare il target privato `demo-stop`. La ripresa è in due passi: `demo-start-database`, poi `demo-start` con `DEMO_FFS_PROMOTION_APPROVED=1`, sempre dalla root con `-f Makefile -f "$D/verification.mk" COMPOSE="$D/compose" DC="$D/compose-exec"` e `D=/home/lorenzo/.cache/envai-console-demo-20261022`. Non rieseguire inizializzazione, migration Envai o fixture demo.

## Update 2026-10-23: creazione progetti dalla console

### Summary of project creation changes

La segnalazione dell'utente era un flusso frontend mancante, non un errore dei permessi backend. Aggiunti il collegamento Nuovo progetto sotto il selettore, l'azione nello stato senza progetti e `/console/projects/new/`, con nome obbligatorio, descrizione facoltativa e azienda di destinazione esplicita. La creazione seleziona il progetto restituito, senza creare agenti, team, workspace o chiavi predefiniti.

### Project creation implementation choices

La console chiama soltanto l'esistente `POST /api/v1/companies/{company}/projects` con sessione Laravel e CSRF. L'azione è disponibile agli admin della company e ai super admin globali anche quando manca il campo company role; un ruolo assente non concede diritti agli altri utenti. Laravel mantiene l'autorizzazione su ogni richiesta. Nessuna modifica a API, contratti, schema, credenziali, dipendenze o ruoli.

I limiti 255/5000 contano i code point Unicode, come Laravel. Errori di validazione conservano la bozza; i guard proteggono navigazione e richieste pendenti. La pagina di creazione richiede un'azienda ma non un progetto esistente e non forza il precedente progetto nell'URL. Le risposte tardive sono ignorate prima di aggiornare cache o navigazione se componente, utente o azienda non corrispondono più.

Il primo judgment quality è stato FAIL per una finestra tra commit e useEffect passivo nell'aggiornamento dell'identità. La correzione delegata usa useLayoutEffect per sincronizzazione e cleanup sincroni; due regressioni riproducono un completamento in quella finestra tramite layout effect e un root React dedicato. Il writer ha fornito la prova red/green, poi il leader ha rieseguito tutti i gate e ottenuto PASS sul delta intero più correzione. Lo scope e la matrice dei permessi sono rimasti invariati.

### Project creation impact

L'utente ha confermato di continuare su `feature/user-company-projects`, senza merge con `alpha`. Il baseline è lo stato non committato della console già consegnata, non HEAD. Il delta applicativo comprende 16 file console e quattro aggiornamenti Markdown minimi che registrano l'estensione richiesta, oltre a questo record operativo. Snapshot e verifiche si trovano in `/home/lorenzo/.cache/envai-console-project-creation-20261023/`.

La demo esistente è rimasta in Docker, senza migrazione di runtime. Il tooling ha usato il fallback Docker poiché Podman è presente ma il backend DNS non dispone di aardvark-dns. Nessun aumento di privilegi o modifica alla configurazione container. La promozione tramite i target root e privati esistenti ha ricreato soltanto la console: container `67550b18d6f11800fec1555738422ea98868692e03ffc8d81ded350fb2c930fe`, immagine `sha256:301f5c545a7b644ff40cb0443032c11c40e4cacb42b03163f493e65b228533e6`. Container ID di PostgreSQL, FFS, control-plane ed edge, volume e reti sono invariati; cinque servizi healthy e bind VPN/loopback invariati. Nessuna migration, seed, reset o chiamata a provider.

### Project creation validation

- Il leader ha eseguito i sei target root `console-lint`, `console-formatcheck`, `console-typecheck`, `console-test`, `console-build` e `console-e2e` dopo la correzione finale: tutti PASS, lint senza warning, 547 unit test in 39 file e 55 test browser. Nessun test eliminato, saltato o indebolito.
- Coverage linee complessiva 96,55%, rami 93%; intersezione delle linee aggiunte o modificate rispetto allo snapshot con Istanbul: 113/119, pari al 94,96%. Il nuovo wrapper pagina ha coverage 100%. Coverage HTML, riepilogo, mapping delta e log sono conservati nella directory verification privata.
- Judgment finale di quality-gate-b PASS. Nessun security gate automatico: delta frontend-only con backend, autenticazione e autorizzazione invariati. I test Playwright simulano Laravel; non sono presentati come prove delle policy backend.
- Il leader ha poi verificato nella demo reale VPN login, collegamento, form e due creazioni mediante UI, attivazione del nuovo ID e persistenza dopo reload. Il progetto vuoto ha mostrato zero agenti, team e workspace. La prima transizione ha mostrato uno stato di rete temporaneo, risolto al reload; la ripetizione strumentata ha restituito POST 201 e tutte le letture 200, senza errore finale. Nessuna modifica fuori delta per quel segnale transitorio.
- I due soli progetti QA sono stati eliminati mediante l'endpoint autorizzato, verificando prima ID, nome temporaneo e company. La cleanup restituisce HTTP 200 con stato completed, non 204. La collezione finale contiene nuovamente soltanto l'ID progetto originale; nessun contenuto preesistente è stato rimosso.
- Browser reale a 320 px: larghezza documento 320, input a 16 px e altezza 44 px. Revisione visiva desktop a 1440 px completata.
- Il leader ha rieseguito `demo-check` e `demo-check-edge-bindings`, verificato HTTP 200 per la nuova pagina da VPN e loopback, e confrontato gli ID runtime. L'operatore aveva inoltre eseguito `demo-verify` con prove reali di cookie, CSRF, login/logout e scansione dei log.
- Manifest sorgenti delta `e2ad00e072b15ed8f0d19aba02439d3cbd1bdaebd870b73f64694e0993885b92`; frontend completo `326f8ef1a4888ee903a952957d02b2b97aba3c869ac9ad7917b93a467e7db7d5`. I digest sono calcolati su nome file, separatore nullo, contenuto e separatore nullo, in ordine del manifest, non sui byte JSON del manifest. Il primo preflight dell'operatore aveva confuso queste due misure e si era fermato senza cambiamenti; la verifica indipendente ha chiarito il blocco e confermato i sorgenti congelati prima e dopo la promozione.

La demo utente resta accesa. Gli artefatti e le risorse effimere dei test sono rimossi conservando le evidenze. Nessun commit, push o merge; HEAD e indice Git invariati.

## Update 2026-10-23: chiavi API di progetto

### Modifiche alla sezione chiavi

Aggiunta [Chiavi API](http://100.115.67.57:8111/console/api-keys/) nella sidebar: elenco metadati e stato, creazione con nome e scadenza e revoca confermata. La sezione usa soltanto gli endpoint Laravel esistenti e resta accessibile a ogni sessione autorizzata sul progetto, inclusi i company user assegnati, senza requisito admin o dipendenza dal creatore della chiave.

### Decisioni sul token e sul runtime

Il token di creazione viene consegnato mediante callback sincrono allo stato locale effimero, mentre i servizi restituiscono alle cache solo metadati. Dismiss, uscita, cambio identità o progetto e logout non permettono di recuperarlo. Guard sincroni proteggono risposte tardive e navigazione pending; la revoca aggiorna lo stato soltanto dopo HTTP 204. Lo scope resta completions:write, senza inventare nuovi permessi granulari. Sono disponibili i quattro preset di scadenza esistenti. Su HTTP VPN la copia manuale supplisce all'API clipboard non disponibile.

L'assenza di Redis nella demo impediva il completamento della revoca esistente. Preparato e verificato un Redis volatile dedicato, non root e read-only, con risorse limitate e nessuna porta host o volume persistente. La nuova rete interna ammette soltanto Redis e control-plane. La promozione ha ricreato control-plane per il nuovo host Redis e console per gli asset; PostgreSQL, FFS, edge, volume, credenziali e bind sono preservati. Nessuna modifica a backend API, schema o autorizzazioni; nessuna migration, seed, reset o chiamata a provider. I helper sono privati, esterni al repository; baseline e manifest sono collegati dal [piano completato delle chiavi](../plans/2026-10-23-console-api-keys.md).

### Impatto della consegna chiavi

La demo passa da cinque a sei servizi healthy, senza nuove esposizioni VPN o pubbliche. La console consegnata usa immagine `sha256:beb197f9514d8e7bce620f72e748687b390a4bf5a16cf4b880fe94498def7a12`; container console `01d4c6f0305b45b2e42b0d39ee361fcbdc21a78bb0a025b8577e14d17967c308`, control-plane `4002cac9e3dfe5dc912af3798cdd987e0b2a1ed3dc1a3ebcb6ea213a5165deb5` e Redis `56876938ec9e93087ed97c6a1d0b56369365f417b7792b1fbf6eca18a01ad164`. Il leader ha verificato gli ID reali e rifiutato il refuso PostgreSQL del report delegato, confrontando lo snapshot originale con docker inspect.

Il branch resta `feature/user-company-projects` con approvazione dell'utente, senza merge con alpha, commit o push. Il test reale ha creato e revocato una sola chiave in un progetto QA dedicato, poi rimosso soltanto quel progetto con cleanup completed. I due progetti rimasti e le vecchie chiavi non sono stati modificati.

### Verifiche della sezione chiavi

- Il leader ha eseguito indipendentemente tutti i sei target console sulla revisione finale: lint senza warning, formattazione, tipi, 623 unit test, build e 62 browser test PASS. I vecchi spec E2E sono byte-identici al baseline; sette nuovi casi nel file chiavi. Nessun test rimosso o saltato.
- Coverage esatta del delta frontend 186/189 linee eseguibili, 98,41%; complessiva 96,72%. Trace indipendente helper privati 255/279, 91,40%. Target privato di preparazione PASS con 16 test FFS, 13 guard HTTP e 19 Redis, oltre a validazione Compose e bash-n.
- Quality-gate-b PASS e security-review-specialist-b PASS in modalità read-only, response-only sul package combinato di 36 file `360d0a59b274e21dcd78376c74810797e8fc9eab96d55a6f1c87963af828f91f`. La review security è motivata dal nuovo trattamento dei segreti e dalla configurazione runtime auth. Rimangono espliciti i limiti della demo: Redis senza password su rete interna dedicata e HTTP sulle sole origini VPN e loopback.
- Promozione tramite Makefile root e target privati, con flag CLI esplicito, confronti di ownership e snapshot, sincronizzazione denylist con comando esistente, verifiche di health, binding, cookie, CSRF e log. Il leader ha rieseguito i controlli runtime e il confronto dei manifest dopo la promozione e dopo QA.
- Browser reale: creazione 201, un solo campo token, storage e URL privi del segreto, copia manuale disponibile sulla VPN, font token 16 px e documento largo 320 px su viewport mobile. Dismiss e reload non ripristinano il token; elenco 200 senza token. La credenziale QA autorizzava una lettura workspaces con 200 prima della revoca; dopo la conferma la DELETE ha restituito 204, il metadato revoked è persistito e la stessa lettura è stata rifiutata con 401. Nessuna richiesta a pagamento o token in output, screenshot o file.
- Log, coverage HTML e mapping, snapshot e manifest conservati in `/home/lorenzo/.cache/envai-console-api-keys-20261023/verification/`; scansione di 161 artefatti senza token reali. Rimossi workspace, dipendenze e rete effimeri dei test; i sei servizi della demo utente restano accesi.

## Update 2026-10-28: popup centrati e creazione chiavi in due step

### Nuovo flusso delle chiavi

L'utente richiede il popup impostazioni, poi la visualizzazione/copia del token, e segnala popup in alto a sinistra e copia non funzionante. La sezione [Chiavi API della demo](http://100.115.67.57:8111/console/api-keys/) ora mostra elenco e pulsante Crea chiave. Un solo dialog controllato passa da nome/scadenza a reveal una tantum dopo POST 201; non esiste più il form inline. Il token resta locale ed effimero e non entra nella mutation cache, che riceve solo metadata. Sono preservati guard di identità/scope, risposte tardive, pending e mutua esclusione create/revoke.

Questa estensione supera la sola selezione manuale descritta sopra per HTTP: Copia prova Clipboard API, poi il comando legacy su selezione reale del campo. Segnala successo soltanto se la chiamata riesce; altrimenti conserva la selezione e spiega la copia manuale. Nessun cambio di TLS o permessi del browser per usare il prodotto.

### Decisioni sui popup e sulla scadenza

La causa condivisa era il margin auto UA azzerato da Tailwind preflight. Il dialog nativo ripristina margin auto, larghezza/altezza limitate e scroll interno, gestisce Tab/ShiftTab, Escape, ritorno focus e pending. Il click del bordo o scrollbar interno non è un backdrop. Il side sheet Eventi e i menu ancorati restano intenzionalmente distinti.

Aggiunto il preset `1h` nella validazione, nel servizio, negli schemi UI e nei contratti speculari. Server row expires_at e JWT exp corrispondono a 3600 secondi; default manuale 30d e 90d/1y/never invariati. Nessuna nuova API, claim, migrazione o grant. Il motivo del preset breve è la chiave automatica della chat, descritta nell'[update della chat](2026-10-24-console-team-test-chat.md) e nel [piano completato](../plans/2026-10-28-api-key-dialogs-test-chat.md).

### Promozione console e prove

- Leader root Make: sei target console PASS, 1270 unit test/65 file, 105 Playwright, export 16 route; 111 Pest/1125 asserzioni su PG18 privato, Pint 1122 PASS, Go auth race PASS. Copertura UI delta 191/194 (98,45%) da dati per-linea Istanbul confrontati con summary; PHP delta 2/2 (100%), ApiKeyService 29/29 e StoreApiKeyRequest 10/10.
- Browser Use su fixture HTTP privata, non il backend reale: impostazioni/reveal centrati, mobile 320px con input 16px e scroll, copia legacy con evento reale e selezione completa, Escape rimuove il token e ripristina il trigger. Gli E2E verificano anche il round-trip del clipboard Chromium, pending e consumer comuni.
- Quality-gate-a e security-review-specialist-a PASS sul pacchetto `86573d262d37005091fee4c1fc1d73126f41bd29dbd6d3f2e8197adecdfe1011`, read-only/response-only. Il ledger conserva i fallimenti e le correzioni; nessun test indebolito per ottenere verde. Le asserzioni della UI manuale eliminata sono sostituite dal flusso automatico richiesto e dai suoi casi di sicurezza.
- Solo console ricreata: container `0ad97d5300e9d4b4a89f8d041aadea98c6c29eff648a883f618d4215651a8d8d`, immagine `sha256:1b8223f708209a70c73a3d2ca85faa7fd093cd63e3b40a85ef9c6acd3407dda2`. Otto servizi healthy, sette ID preservati incluso gateway parent-skills `35549eb8...`; nessun restart PHP o gateway. Export congelato 125 file, tree `8969c149fe79efd1d6d223fc9d5e65b2e838050be24eaaa9cd9c369ffc23ed0a`.
- Confronti completi, non soli conteggi: 53 tabelle/3012 righe business e FFS 8/5 uguali prima/dopo, audit 111 invariati, api_keys sette invariati, ledger/grant 63/52/12. Il leader verifica HTTP reale su VPN e loopback: HTML esatti e 13 asset della pagina chiavi, 15 della chat, identici all'export. Nessun login, key mint, DML, reset, seed o paid call per QA reale.

Evidenze e raw coverage conservati sotto `/home/lorenzo/.cache/envai-api-key-dialogs-20261028/evidence/`. Preview, testing DB/volume/reti, copie dipendenze e alias browser temporanei rimossi; demo lasciata accesa. Il profilo corrente `console-compose` della stessa directory combina base, override gateway parent-skills e console nuova: non usare il vecchio profilo base da solo per ricreare consumer, perché conterrebbe l'immagine gateway precedente. Vecchie immagini e backup preservati. Codice locale non committato o pubblicato in questo task; nessuna CI remota o test di provider reale dichiarato. Sole modifiche Markdown di chiusura: test e coverage eseguibili N/A, controlli statici di lint/link/diff.
