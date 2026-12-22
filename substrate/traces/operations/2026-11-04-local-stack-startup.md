---
status: completed
created_at: 2026-11-04
updated_at: 2026-11-20
files_edited:
  - apps/control-plane/app/Services/Billing/FallbackBillingPolicy.php
  - apps/control-plane/app/Services/Billing/SourceBindingValidator.php
  - apps/control-plane/app/Services/AI/Lifecycle/StateTransitionService.php
  - apps/control-plane/app/Services/AI/Exceptions/ProviderResponseException.php
  - apps/control-plane/tests/Feature/Services/Billing/FallbackImageBillingPolicyTest.php
  - apps/control-plane/tests/Unit/Services/AI/BlackForestLabs/BflProviderDriverTest.php
  - apps/control-plane/tests/Unit/Services/AI/Fal/FalProviderDriverTest.php
  - apps/control-plane/tests/Unit/Services/AI/Vertex/VertexPayloadMappingTest.php
  - packages/contracts/openapi.yaml
  - docs/openapi.yaml
  - apps/control-plane/app/Actions/v1/ProviderWebhook/Handle.php
  - apps/control-plane/app/Jobs/AI/ProcessProviderWebhookEvent.php
  - apps/control-plane/app/Services/AI/Lifecycle/ProviderWebhookProcessor.php
  - apps/control-plane/app/Console/Commands/RecoverProviderWebhookEvents.php
  - apps/control-plane/app/Services/AI/Enums/ProviderEventStatus.php
  - apps/control-plane/routes/console.php
  - apps/control-plane/substrate/directives/images/DRC-async-image-generation-lifecycle.md
  - apps/control-plane/tests/Feature/Http/Actions/v1/ProviderWebhook/HandleTest.php
  - apps/control-plane/tests/Unit/Jobs/AI/ProcessProviderWebhookEventTest.php
  - apps/control-plane/tests/Feature/Console/Commands/RecoverProviderWebhookEventsTest.php
  - apps/control-plane/tests/Feature/Http/HttpRuntimeConcurrencyTest.php
  - apps/control-plane/tests/Feature/Services/Media/MediaConcurrencyTest.php
  - apps/control-plane/tests/Feature/Console/Commands/PruneExpiredArtifactsTest.php
  - apps/control-plane/tests/Support/ConcurrentDatabaseWorker.php
  - apps/control-plane/docker/8.5/Dockerfile
  - substrate/traces/operations/2026-11-04-local-stack-startup.md
  - /var/home/cristian/.cache/envai-teams-local/runtime.mk
  - /var/home/cristian/.cache/envai-teams-local/mailpit.compose.yaml
  - apps/console/bun.lock
  - apps/control-plane/substrate/directives/infrastructure/DRC-console-follow-redirects-security-patch.md
  - tmp/teams-local-api-20261118/runtime/
  - substrate/traces/plans/2026-11-18-local-image-api-collaudo.md
rationale:
  - Avviare lo stack locale richiesto sul branch approvato, senza interferire con gli altri progetti.
  - Sostituire il pin MongoDB non più disponibile con la versione pubblicata nello stesso repository.
  - Consegnare le email applicative al Mailpit locale invece del driver log, senza avviare ResendBox.
  - Conservare le impostazioni SMTP nel processo HTTP figlio di artisan serve, oltre che nei comandi CLI.
  - Fornire una nuova istanza locale isolata per configurazione e collaudo API immagini, preservando ambienti e dati precedenti.
supporting_docs:
  - ../../../../1-1-1-envai-be/substrate/traces/plans/2026-11-20-image-callback-cost-followup.md
  - /tmp/envai-image-followup-20261120/runtime-activation.txt
  - ../../../docs/getting-started/installation.md
  - ../../../docs/contributing/development.md
  - ../../../docs/contributing/resendbox.md
  - ../../../.github/CONTRIBUTING.md
  - ../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../plans/2026-11-18-local-image-api-collaudo.md
  - ../../../apps/control-plane/substrate/directives/infrastructure/DRC-console-follow-redirects-security-patch.md
---

# Avvio dello stack locale

## Riepilogo delle modifiche

Avviati dieci servizi locali tramite il Makefile root e Docker Compose. La console risponde su [console locale](http://localhost:8111/console/). L'unica modifica applicata alla configurazione versionata è il pin `php8.5-mongodb`, da `2.5.3` a `2.5.5`, mantenendo il suffisso esatto `-1+ubuntu24.04.1+deb.sury.org+1`.

L'utente ha approvato sia il branch `feature/user-company-projects`, diverso dal default risolto `alpha`, sia la correzione del pin dopo il primo tentativo fallito. Prima della modifica, il branch pulito è stato sincronizzato con fast-forward a `6f61fe03b4b547034cdea4768a99db3623baa289`. Nessun commit o push.

## Motivazioni tecniche

Su questa workstation non esistevano stack Envai Teams, root `.env` o dipendenze PHP. I profili demo privati citati nelle vecchie trace appartengono a un'altra workstation e non sono stati riutilizzati.

Podman è stato preferito nel preflight, ma i probe hanno riscontrato incompatibilità dei bind mount con SELinux enforcing e con la mappatura rootless del processo PHP. Le risorse temporanee dei probe sono state rimosse e il socket Podman è tornato inattivo. Il fallback Docker non ha richiesto modifiche a SELinux, privilegi o configurazione del sistema.

La build iniziale falliva perché il vecchio pacchetto MongoDB non era disponibile. La versione `2.5.5` per Ubuntu Noble è stata verificata tramite ricerca web e lettura aggiornata dell'[indice ufficiale dei pacchetti MongoDB nel PPA](https://ppa.launchpadcontent.net/ondrej/php/ubuntu/pool/main/p/php-mongodb/). Repository, chiave di firma, versione PHP e tutte le altre dipendenze dichiarate sono invariati.

La soluzione riusa `make install` e `make up-edge`, senza nuovi script. Il root `.env` è stato inizializzato dal template documentato, con permessi `0600` e password database casuale. Il primo Composer install ha incontrato `MissingAppKeyException` durante la discovery dei comandi, prima dello step ordinario di generazione della chiave. Una chiave applicativa è stata quindi generata privatamente nel file ancora privo di chiave e `make install` è stato rieseguito con successo. Nessuna correzione al codice applicativo e nessun segreto negli output.

## Impatto

Sono rimasti avviati `pgsql`, `redis`, `mailpit`, `pgbouncer`, `control-plane`, `scheduler`, `queue-worker`, `gateway`, `console` ed `edge`. Il container toolchain `gateway-dev`, creato dal target generale, è terminato con codice zero.

Gli endpoint principali sono:

- Console: [accesso locale](http://localhost:8111/console/).
- Registrazione: [registrazione locale](http://localhost:8111/console/register/).
- Control plane: `127.0.0.1:8110`.
- Gateway: `127.0.0.1:8081`.
- PostgreSQL: `127.0.0.1:5433`.
- Redis: `127.0.0.1:6380`.
- PgBouncer: `127.0.0.1:6433`.
- SMTP Mailpit: `127.0.0.1:1026`; dashboard: [Mailpit locale](http://localhost:8027/).
- Porta Reverb pubblicata: `127.0.0.1:8083`, senza attestazione di un processo Reverb attivo.

La porta Vite `5174` conserva la pubblicazione wildcard del Compose originale, ma nessun server Vite è avviato. Le altre pubblicazioni sono su loopback. Gli override dipendono dalla shell: ripetere gli export sotto prima di futuri comandi lifecycle, senza affidarsi ai valori legacy del template `.env`.

Le 65 migrazioni esistenti sono state applicate al nuovo database locale. Nessuna migration modificata o aggiunta, nessun comando seed, reset, flush o test distruttivo. Gli altri progetti Docker non sono stati ricreati. La precedente immagine condivisa `sail-8.5/app` è conservata anche come `sail-8.5/app:preserved-envai-06f2eecf`; i container degli altri progetti hanno mantenuto la propria immagine.

`OPENROUTER_API_KEY` e `FAKESYSTEM_API_URL` restano vuoti. Non sono stati sincronizzati modelli, creati utenti o chiavi API, eseguiti turni AI o contattati provider a pagamento. Il gateway usa il fallback filesystem in memoria per chat, non storage persistente condiviso. La presenza di Mailpit non attesta consegna o configurazione SMTP applicativa. La verifica non comprende login, registrazione effettiva, email o un turno completo.

### Comandi per riprendere o arrestare

Dopo l'aggiornamento Mailpit descritto sotto, eseguire dalla root usando sempre il profilo privato. Il file `runtime.mk` conserva gli override delle porte e include l'overlay SMTP. Non usare il semplice `make up` o `make restart`: ometterebbe l'overlay e ripristinerebbe il mailer log.

```bash
make -f Makefile -f /var/home/cristian/.cache/envai-teams-local/runtime.mk ps
```

Per riavviare servizi fermati, conservando dati e chiave applicativa:

```bash
make -f Makefile -f /var/home/cristian/.cache/envai-teams-local/runtime.mk up-edge
```

Per arrestare anche il profilo edge, conservando i volumi:

```bash
make -f Makefile -f /var/home/cristian/.cache/envai-teams-local/runtime.mk \
  COMPOSE="docker compose --profile edge -f compose.yaml -f /var/home/cristian/.cache/envai-teams-local/mailpit.compose.yaml" down
```

Conservare i due file del profilo: risiedono nella cache locale, non in Git. Non rieseguire l'inizializzazione come reset e non usare `fresh` o `clean`.

## Verifiche

Il leader ha letto il file modificato e verificato indipendentemente il delta rispetto al baseline, quindi eseguito:

- `git diff --check`: PASS; una sola riga di configurazione modificata prima di questo record.
- `python3 -m unittest discover -s .github/scripts/tests -p test_dev_tool_installation.py -v`: 4 test PASS.
- `python3 -m unittest discover -s .github/scripts/tests -p test_wiki_runtime_configuration.py -v`: 12 test PASS.
- `make COMPOSE="docker compose --profile edge" DC="docker compose exec -T" build`: PASS, con cache della build completa eseguita dal delegato.
- `make ... php`: PHP `8.5.12`, estensione MongoDB caricata `2.5.5`, versione pacchetto esatta verificata con `dpkg-query` nel container.
- `make ... artisan ARGS="migrate:status --no-interaction"`: 65 migrazioni eseguite, nessuna pending.
- Edge `/healthz`, `/api/v1/up`, gateway `/health`, `/console/` e `/console/register/`: HTTP 200; i due health JSON dichiarano `up`.
- Ispezione runtime: dieci servizi attivi, healthy dove previsto un healthcheck; bind corrispondenti agli override.

Quality gate `quality-gate-a`: PASS sul delta e sulle verifiche indipendenti. Security focalizzata `security-review-specialist-a`: PASS; permessi privati confermati e confronto in memoria con zero occorrenze di chiave applicativa o password database nei log privati e nei log container. Nessun segreto o fingerprint viene conservato in questo record.

Coverage applicativa N/A: la modifica è un pin di configurazione, senza nuove linee applicative eseguibili. La build reale e le verifiche di caricamento/versione coprono direttamente la modifica. Nessuna suite Pest con `RefreshDatabase` è stata eseguita sul database locale.

I log di installazione, retry, build e smoke restano in `/tmp/envai-local-run`, directory `0700` e file `0600`. I servizi richiesti sono lasciati avviati; nessun server di test effimero resta attivo.

## Aggiornamento 2026-11-04: consegna email a Mailpit

### Configurazione e impatto

Su richiesta esplicita dell'utente, Laravel ora invia le email alla casella Mailpit già attiva, invece di scriverle nei log. Nessun ResendBox o servizio esterno è stato avviato. Questo aggiornamento supera la precedente limitazione sulla configurazione SMTP, ma non attesta l'esecuzione dei flussi reali di registrazione, invito o recupero password.

Il profilo privato `/var/home/cristian/.cache/envai-teams-local/mailpit.compose.yaml` imposta `MAIL_MAILER=smtp`, `MAIL_HOST=mailpit`, `MAIL_PORT=1025`, `MAIL_SCHEME=smtp` e `MAIL_URL="null"` su control plane, scheduler e worker. Le credenziali SMTP rimangono nulle e il mittente esistente è preservato. Il file `runtime.mk`, caricato insieme al Makefile root, conserva le porte e fornisce il target `mail-apply` limitato ai tre servizi PHP con `--no-deps --no-build --pull never`. Directory privata `0700`, file `0600`; nessuna modifica a `.env`, template o sorgenti versionati.

Sono stati ricreati soltanto i tre container PHP. Gli altri sette container, incluso Mailpit, hanno conservato gli ID originali; nessun inbox reset, modifica database o chiamata a pagamento. La casella è accessibile dalla [dashboard Mailpit locale](http://localhost:8027/).

### Correzione verificata delle immagini

Il primo operatore ha importato il filesystem del container perché il vecchio ID immagine non era più presente dopo la build con cache. Il leader ha rifiutato questa deviazione dal piano. La correzione delegata usa l'immagine canonica già costruita dal Dockerfile del repository, `sail-8.5/app:latest`, ID `sha256:3a457d3670f7fc4ac3b86f9cebdf956094aa7c4a4723167f57f8f00c7cf6fb61`, senza build o pull aggiuntivi. L'immagine importata e gli artefatti temporanei sono stati rimossi. L'evidenza privata conserva la deviazione come tentativo rifiutato, non come preservazione dell'ID originale.

Il leader ha verificato l'immagine canonica nei tre container, PHP `8.5.12`, MongoDB `2.5.5`, i sette ID invariati e l'assenza dell'immagine importata. La security ha verificato l'assenza di artefatti rootfs residui e di segreti nei file privati.

### Verifiche della consegna

- Lettura dei due file privati, `config-check` eseguito dal leader e dry-run di `mail-apply`: PASS.
- `artisan about --only=drivers` eseguito tramite root Make su tutti e tre i servizi PHP: `Mail = smtp`; ambiente SMTP coerente e nessuna config cache.
- Prova indipendente del leader con il mailer predefinito Laravel: un solo messaggio sintetico a destinatario unico `.invalid`, arrivo verificato tramite ID nella API Mailpit, cancellazione del solo ID di prova e successiva risposta 404. I messaggi preesistenti non sono stati cancellati e Mailpit non è stato riavviato.
- Health edge, control plane, gateway e dashboard Mailpit: HTTP 200.
- `git diff --check`: PASS; il pin Dockerfile precedente è invariato. Lo snapshot iniziale è nella directory status ignorata.
- Quality gate `quality-gate-a`: PASS. Security focalizzata `security-review-specialist-a`: PASS sullo stato corretto.

Test e coverage applicativa N/A: solo configurazione runtime privata, senza nuove linee di codice applicativo. La prova SMTP reale copre il comportamento richiesto. Le evidenze sanificate restano nel profilo privato; nessun corpo email o token viene riportato qui.

## Aggiornamento 2026-11-04: ambiente del processo HTTP e verifica email

### Causa della mancata consegna

L'utente ha segnalato che il reinvio della verifica non raggiungeva Mailpit. La precedente prova da CLI aveva verificato SMTP, ma non il processo HTTP. Tre audit di reinvio riuscito per un account non verificato corrispondevano a notifiche scritte nei log, mentre la casella era vuota. La diagnosi ha contato soltanto i blocchi e confrontato gli orari, senza mostrare destinatari, corpi o link firmati.

`Illuminate\Foundation\Console\ServeCommand::startProcess()` elimina le variabili ambiente non incluse nella propria allowlist quando esiste `.env` e il reload è abilitato. Le variabili `MAIL_*` del Compose erano quindi disponibili ai comandi CLI ma non al server PHP figlio, che rileggeva il mailer log dal file legacy.

### Correzione del runtime

Aggiunto esclusivamente `--no-reload` al `SUPERVISOR_PHP_COMMAND` del control plane nell'overlay privato, preservando comando, host, porta e immagine. Il target privato `http-mail-apply` ricrea solo il control plane con `--no-deps --no-build --pull never`. Gli altri nove container e tutte le immagini sono invariati. Nessuna modifica a sorgenti, vendor, `.env`, autenticazione o dati utente.

Il flag conserva l'ambiente Compose nel processo HTTP. Come conseguenza, le successive modifiche a `.env` richiedono un riavvio controllato del control plane; il normale caricamento dei file PHP rimane attivo. Continuare a usare il profilo privato documentato sopra.

### Verifiche e limiti

- Il leader ha letto il codice framework e i due file privati, eseguito `config-check`, verificato il flag nel comando del processo effettivo e rieseguito `http-mail-apply`: PASS, applicazione idempotente e dieci ID container invariati nella ripetizione.
- Provata indipendentemente la notifica originale `VerifyEmail`, non un messaggio raw: modello utente sintetico solo in memoria, destinatario `.invalid`, rendering Markdown e percorso firmato standard. Arrivo in Mailpit confermato; origine `localhost:8111`, route canonica, firma e scadenza controllate soltanto in memoria. Il marker sintetico non compare nei log applicativi.
- Eliminato soltanto l'ID del messaggio sintetico, con successiva risposta 404. Nessuna modifica o cancellazione di email e log reali, nessun account di prova persistito e nessuna sessione utente intercettata.
- Health edge, control plane e gateway: PASS. Permessi privati e immagine canonica preservati. `git diff --check`: PASS.
- Quality gate `quality-gate-a`: PASS. Security focalizzata `security-review-specialist-a`: PASS. Test e coverage applicativa N/A per la sola configurazione privata.

La lettura diretta dell'ambiente `/proc` del processo figlio è negata dall'isolamento del container; non sono stati aggiunti privilegi. Il comando in esecuzione e il codice del framework attestano il percorso di propagazione. La prova di notifica non usa la sessione HTTP dell'utente: la conferma finale dal pulsante della console resta affidata al suo reinvio. Evidenza sanificata in `http-mail-fix-evidence.json` nel profilo privato.

## Aggiornamento 2026-11-05: ripresa dei container esistenti

### Modifiche e motivazione

L'utente ha confermato `feature/user-company-projects` e la conservazione di tutte le modifiche locali. La console era già attiva; un delegato backend ha avviato soltanto i nove container fermi, in ordine datastore, PgBouncer, servizi PHP, gateway ed edge. Docker è stato mantenuto per non migrare l'ambiente esistente.

Il Makefile root non espone `start` e `up-edge` include una build. Il delegato ha quindi usato regole temporanee GNU Make `--eval`, senza creare file, con entrambi i Makefile e il `COMPOSE` privato esistente. Le regole eseguono soltanto `$(COMPOSE) start` sui servizi nominati; per edge è stato mantenuto esplicitamente `--profile edge` insieme all'overlay Mailpit. Nessuna build, pull, ricreazione, installazione, migrazione, seed, reset o modifica di configurazione.

### Impatto

I dieci servizi richiesti restano attivi. Console su `http://localhost:8111/console/`, control plane su 8110, gateway su 8081 e Mailpit su 8027. Container e immagini conservano le identità precedenti. Le regole SMTP e `--no-reload` sono preservati. La chiave OpenRouter e l'URL fake filesystem risultano ancora non configurati: l'avvio non certifica esecuzioni AI o persistenza del filesystem condiviso.

### Verifiche

- Il leader ha verificato indipendentemente HTTP 200 da edge health, API health, console, login, registrazione, control plane, gateway e Mailpit; la console login è stata aperta nel browser senza autenticazione.
- Ispezione diretta: dieci servizi attivi e healthy dove previsto; il leader ha verificato in memoria l'override SMTP e le sole presenze booleane delle due configurazioni mancanti.
- Letti i manifest pre/post: nomi, ID container e ID immagini sono invariati; cambiano soltanto gli stati dei nove container riavviati. La console non è stata riavviata.
- Il diff applicativo corrente coincide byte per byte con il baseline privato. Branch, HEAD e modifiche preesistenti sono preservati. `git diff --check` è passato prima dell'aggiornamento di questo record.
- Evidenze private in `~/.cache/envai-teams-local/restore-20261105T113337Z/`. Snapshot iniziale nella directory status già ignorata. Nessun segreto incluso nel record.
- Test e copertura N/A; gate automatici di qualità e sicurezza implementativa non applicabili perché il delta posseduto è solo operativo e documentale, senza nuove configurazioni eseguibili. Nessuna richiesta AI, invio email o modifica dati è stata eseguita per la verifica. Stack di verifica concorrenti non appartenenti a questo task sono stati lasciati intatti.

## Aggiornamento 2026-11-05: verifica funzionale di posta e servizi

### Richiesta e attività

L'utente ha richiesto anche il funzionamento effettivo dei servizi, non soltanto container avviati. Un delegato backend ha esercitato le notifiche originali Laravel `VerifyEmail`, `ResetPassword` e `CompanyInvitationNotification` con utenti solo in memoria, destinatari sintetici `.invalid` e token privi di account o inviti reali. Nessun broker password, registrazione, modifica credenziali o nuova configurazione.

Il leader ha letto il piccolo helper di prova privato e ripetuto indipendentemente i controlli. La prima ripetizione ha preservato un job applicativo già in corso senza aggiungere una prova di coda; alla successiva ripetizione a coda vuota, il worker ha elaborato una notifica sintetica tramite il job framework esistente `SendQueuedNotifications` con `AnonymousNotifiable`. Le normali notifiche invito dell'applicazione restano sincrone: la prova non ne modifica il contratto.

### Risultati verificati

- Tre notifiche dirette e una tramite coda sono arrivate al Mailpit reale. Oggetti, contenuti presenti e origini locali dei link sono stati controllati solo in memoria, senza conservare corpi o URL firmati.
- SMTP effettivo su control plane, scheduler e worker: `mailpit:1025`, mailer `smtp`, URL null, origine `http://localhost:8111`. Nessun override temporaneo ha mascherato la configurazione.
- Eliminati esclusivamente gli ID email della singola prova, poi verificati 404. Nell'ultima prova indipendente entrambe le email preesistenti sono state conservate; nessun inbox wipe. Il job sintetico è stato consumato e rimosso, senza job falliti residui.
- Connessioni PostgreSQL, Redis e PgBouncer provate con operazioni di lettura; health control plane e gateway 200. Dieci container e processi worker/scheduler attivi, con 18 eventi nella lista schedule. Nessuna ricreazione o riavvio.
- Il conteggio iniziale del helper per `failed` era un falso positivo: intercettava anche la descrizione testuale del comando recovery immagini. La verifica indipendente case-sensitive ha trovato 120 invocazioni recovery con `DONE` e zero `FAIL`; la query di recovery è stata verificata dal delegato soltanto con SELECT, senza invocarne l'handler.
- Esiste invece un limite distinto: il log Laravel registra `models:sync-openrouter` terminato con codice 1 alle 12:00 e 13:00 UTC, anche se il riepilogo scheduler del sottoprocesso mostra `DONE`. La configurazione effettiva dello scheduler non contiene la chiave OpenRouter; il client account-scoped rifiuta esplicitamente tale assenza. Nessuna sincronizzazione o chiamata provider è stata forzata. AI e catalogo modelli non sono dichiarati pronti.

### Impatto e limiti

La casella è disponibile su `http://localhost:8027/`. Le prove certificano consegna locale SMTP e consumo della coda, non invio a caselle email esterne, reset reale di password, account verificati o flussi autenticati dal browser. Per completare la dipendenza OpenRouter occorre una credenziale applicativa autorizzata; le credenziali dell'harness non vengono riusate.

Helper ed evidenza sanificata sono in `~/.cache/envai-teams-local/services-mail-20261105/`; l'evidenza finale registra il PASS indipendente e la pulizia selettiva. Lo snapshot di questo follow-up è `../status/2026-11-05-supporting-services-mail-workspace-state.md`. Le quattro deleghe locator primarie hanno fallito con errore provider 402 senza modifiche; i fallback e il backend alternativo hanno completato il lavoro.

Nessuna modifica a codice, configurazioni versionate, `.env`, profilo privato o immagini. Hash dei file osservati, identità container e status Git coincidono prima/dopo ciascuna prova. Altri attori hanno proseguito modifiche console dopo tali confronti; non viene dichiarata immobilità dell'intero worktree durante tutta la sessione. `git diff --check` è passato. Test applicativi e copertura N/A, gate automatici implementativi non applicabili al delta esclusivamente operativo/documentale; non si attribuiscono a questo follow-up i test del lavoro concorrente. Nessun server di verifica effimero rimane, i servizi richiesti restano attivi.

## Aggiornamento 2026-11-06: disponibilità e posta riconfermate

### Attività e motivazione

L'utente ha richiesto nuovamente BudgetMind ed Envai Teams. Il branch approvato `feature/user-company-projects` è rimasto invariato; il nuovo HEAD `f7a7906` e le modifiche in corso alle impostazioni progetto sono stati preservati. Tutti i dieci servizi Envai erano già attivi: nessun avvio, riavvio, build o ricreazione era necessario.

Il delegato backend alternativo non ha eseguito azioni, interpretando come conflitto la sincronizzazione dotfiles già completata dal leader e il divieto di modificare configurazioni applicative. Il primario era escluso per l'errore provider noto della sessione. Poiché non servivano operazioni lifecycle, il leader ha eseguito direttamente soltanto le verifiche indipendenti con gli strumenti e il helper già esistenti, senza implementare correzioni.

### Verifiche indipendenti

- Edge, API pubblica, console, login console, control plane, gateway e Mailpit rispondono HTTP 200. Tutti i dieci container sono running e healthy dove previsto, senza restart nuovi.
- Prima del riuso, il helper privato già letto è stato verificato sul suo hash `91a378e4c93f670349047f46a0ee3fcaaf2691ea24a2f3928e145dfff001b125`.
- La nuova prova ha consegnato tre notifiche applicative sintetiche e una notifica tramite la coda database reale. Il worker ha consumato il job, senza residui o failed job. Tutte le email della prova sono state eliminate per ID e verificate 404; le due email preesistenti sono state conservate.
- SMTP effettivo dei tre processi PHP, `--no-reload`, connessioni PostgreSQL/Redis/PgBouncer e 18 eventi dello scheduler sono riconfermati. Il contatore testuale `failure_markers` del helper mantiene il limite già documentato e non è una misura di job falliti.
- Evidenza finale sanificata in `~/.cache/envai-teams-local/services-mail-20261105/evidence.json`, con timestamp del 6 novembre. Hash dei file osservati, stato Git e ID container invariati durante la prova. `git diff --check` passato; snapshot iniziale nella directory status ignorata.

### Impatto e limiti

Console su `http://localhost:8111/console/`, Mailpit su `http://localhost:8027/`, lasciati attivi. Posta e worker sono verificati in locale, non verso destinatari esterni. La configurazione OpenRouter resta assente e le dipendenze AI non sono dichiarate operative. Nessuna chiamata provider, account persistito, reset, migrazione, seed o modifica a sorgenti/configurazioni/credenziali. Gli altri progetti non sono stati toccati.

Il delta posseduto consiste soltanto in snapshot e aggiornamenti dei record operativi; nessun cambiamento eseguibile. Test applicativi e copertura N/A, gate implementativi di qualità e sicurezza non applicabili. Nessuna risorsa di verifica effimera rimane attiva.

## Aggiornamento 2026-11-09: ripresa dello stack esistente

### Attività e motivazione

L'utente ha confermato il branch `feature/user-company-projects`, HEAD `d0fce9eaa950dca209d23963590321d2dbb6e0a1`, e la conservazione delle modifiche locali. Sincronizzazione dotfiles riuscita e `git pull --ff-only` senza aggiornamenti. Lo snapshot iniziale è nella directory status ignorata.

Un delegato backend ha avviato i nove container fermi, lasciando intatta la console già attiva. Sono stati riutilizzati root Makefile, profilo privato e overlay Mailpit tramite regole temporanee `--eval` che eseguono soltanto `$(COMPOSE) start`: datastore e Mailpit, PgBouncer, servizi PHP, gateway, edge. Docker è stato mantenuto per conservare l'ambiente esistente. Nessuna build, pull immagini, ricreazione, installazione, migrazione, seed, reset o modifica a configurazioni e credenziali.

### Verifiche indipendenti

- Tutti i dieci servizi richiesti sono running e healthy dove previsto. Il leader ha riconfermato HTTP 200 da edge `/healthz`, API `/api/v1/up`, console e login su 8111, control plane `/up` su 8110, gateway `/health` su 8081 e Mailpit su 8027.
- Confronto diretto tra manifest iniziale e container correnti: ID, immagini immutabili, mount e comandi preservati. La console conserva l'avvio del 6 novembre; il timestamp del manifest è quello di creazione, non di avvio. Nessun falso esito del primo confronto fra i due campi viene trattato come riavvio reale.
- Due campioni indipendenti a distanza di dieci secondi confermano stabilità dei venti servizi complessivi di BudgetMind ed Envai Teams. SMTP `mailpit:1025` e `--no-reload` del control plane sono stati riconfermati in memoria, senza stampare l'ambiente.
- Hash dei profili e file osservati invariati; branch, HEAD e modifiche preesistenti preservati. `git diff --check` passato prima dell'aggiornamento di questo record. Evidenze private in `~/.cache/envai-teams-local/restore-20261109T085333Z/`.

### Impatto e limiti

Console disponibile su `http://localhost:8111/console/` e Mailpit su `http://localhost:8027/`; servizi lasciati avviati. La presenza effettiva di `OPENROUTER_API_KEY` e `FAKESYSTEM_API_URL` è stata controllata solo come booleano: entrambi restano vuoti. AI, sincronizzazione catalogo e filesystem condiviso non sono quindi dichiarati pronti. Nessuna chiamata provider, email di prova, login o modifica dati è stata eseguita per la verifica.

Il delta implementativo è nullo: test, copertura e quality gate implementativo N/A. Nella ricerca dell'altro progetto, due delegati hanno esposto la chiave Envai di BudgetMind nei transcript degli strumenti. La review focalizzata dell'incidente resta `BLOCKED`; l'utente è stato informato e la remediation richiede una rotazione coordinata autorizzata. Questo risultato non viene attribuito ai servizi Envai Teams né convertito in un PASS. Nessuna risorsa di verifica effimera resta attiva.

## Aggiornamento 2026-11-10: reload OpenRouter bloccato prima della ricreazione

### Richiesta e decisione

L'utente ha autorizzato la ricreazione del solo gateway per caricare la chiave OpenRouter già presente nel root `.env`, lasciando invariato il filesystem. Rimane il branch approvato `feature/user-company-projects`, HEAD `d0fce9eaa950dca209d23963590321d2dbb6e0a1`. Dotfiles sincronizzati; fetch origin con zero commit avanti o indietro. Il lavoro concorrente su console, log di progetto e contratti è stato registrato nello snapshot ignorato `../status/2026-11-10-openrouter-gateway-reload-workspace-state.md` e preservato.

Il preflight indipendente ha confermato che il profilo privato richiederebbe una sola variazione ambientale: `OPENROUTER_API_KEY` da vuoto al valore esistente. Tuttavia il tag `envai-gateway:local` non corrisponde più all'immagine del container attivo. L'immagine attiva `sha256:3286799f2582c4fd79b1a8067622894ef0c95bb858dc3e96b89c9f995d02d76d` non è più disponibile nell'image store Docker; il tag locale risolve invece a `sha256:e7a50639923712bc07c4c32269cca3bdae1c64e723a4dd8b866a5e8270e673ba`.

Il delegato backend si è fermato prima di creare l'override o invocare la ricreazione. Il leader ha ripetuto `docker image inspect` sull'ID attivo, confermando l'assenza, e sul tag locale, confermando la divergenza. Nessun archivio immagine è stato trovato nel profilo cache locale. Non è stato tentato export/import o commit del filesystem del container. Usare l'immagine locale differente o ricostruire il gateway cambierebbe il binario oltre alla chiave e richiede una decisione esplicita dell'utente e verifica dedicata.

### Verifiche e impatto

- Il gateway originale `2e89a653fd93` è rimasto running e healthy; il leader ha riconfermato HTTP 200 da gateway, edge, API e console.
- Il leader ha confrontato le 35 identità container correnti con il manifest iniziale: tutte preservate. Nessun servizio è stato riavviato, ricreato, compilato o aggiornato.
- Le verifiche read-only del delegato riportano zero turni, invocazioni, operazioni wiki o consegne cron attive e zero record spool o quarantena. Nessuna richiesta provider o inferenza eseguita.
- Il delegato ha confrontato 2635 file tracciati e non tracciati, stato Git, root `.env`, profilo Make e overlay Mailpit: invariati prima dell'aggiornamento di questo record. `git diff --check` è passato anche nella verifica del leader.
- La chiave OpenRouter resta assente dal gateway: il reload richiesto non è completato. `FAKESYSTEM_API_URL` resta vuoto e `WIKI_ENABLED=false`; nessun servizio filesystem, mount o token è stato configurato.
- Evidenza privata e sanitizzata in `~/.cache/envai-teams-local/gateway-reload-20261110T102358Z/`, directory `0700` e file `0600`. Nessun valore o fingerprint di singole credenziali conservato negli output.

Il delta posseduto è solo documentale e il tentativo operativo si è fermato senza applicazione: test, copertura e quality/security gate implementativi N/A. Nessun esito viene presentato come reload riuscito o risoluzione del precedente incidente BudgetMind. Occorre recuperare l'immagine originale da una fonte fidata oppure autorizzare la verifica e l'uso di un'immagine differente. Nessuna risorsa temporanea creata.

## Aggiornamento 2026-11-18: istanza dedicata per il collaudo immagini

### Modifiche e motivazione

Su richiesta dell'utente è stata creata una nuova istanza Podman `teams-local-api-20261118`, distinta dallo stack Docker descritto sopra e dal collaudo Envai BE già esistente. Il branch `alpha`, default risolto e approvato, era sincronizzato a `83979ec1ce939f0313dffefcc586cac7d3426301`. La procedura e le evidenze complete sono nel [piano eseguito](../plans/2026-11-18-local-image-api-collaudo.md).

L'unica modifica al codice di prodotto è la correzione autorizzata di `follow-redirects 1.16.1` a `1.16.2` nel lockfile console, con relativa integrità; manifest e altre risoluzioni restano invariati. La decisione è registrata nella [direttiva circoscritta](../../../apps/control-plane/substrate/directives/infrastructure/DRC-console-follow-redirects-security-patch.md). La console usa un'immagine separata ricostruita con tale lockfile, non il vecchio artefatto.

Configurazione, seeder locale e test del nuovo ambiente risiedono soltanto sotto `tmp/teams-local-api-20261118/`, già ignorato da Git. Le migrazioni Laravel esistenti sono state applicate una volta al nuovo database; i dati di prova sono stati creati tramite un seeder esplicito, attivo solo in locale. Nessun reset, seed o migrazione fa parte del normale avvio dell'istanza conservata. Non sono state modificate configurazioni o credenziali di altri ambienti.

### Accesso e uso

- Console: [accesso all'istanza dedicata](http://127.0.0.1:8121/console/login/).
- API dal computer host: `http://127.0.0.1:8121/api/v1`.
- Account: `images-owner@envai.local`, email verificata e ruolo amministratore della sola azienda di prova, non super amministratore globale.
- Progetto: `Collaudo immagini`, ID `prj_01M7Q0K804G8RVR6KX7CMCZZ9H`.
- Password: file privato `tmp/teams-local-api-20261118/.secrets/owner-credentials.env`, campo `BOOTSTRAP_OWNER_PASSWORD`.
- Chiave API di progetto, emessa dal servizio nativo con durata 30 giorni: file privato `tmp/teams-local-api-20261118/.secrets/project-api-key.txt`. Il suo ID pubblico è `key_01M7Q0K80BGRFTTXSKMHN8XF9Q`; il valore non è riportato nelle trace.

Dalla root di `envai-teams`, per verificare lo stato:

```bash
make -f Makefile -f tmp/teams-local-api-20261118/runtime/runtime.mk local-status
```

Per avviare o riprendere esclusivamente questa istanza, con verifica dell'identità del database e senza ricreare dati:

```bash
make -f Makefile -f tmp/teams-local-api-20261118/runtime/runtime.mk local-up
```

Per fermarla conservando il volume PostgreSQL:

```bash
make -f Makefile -f tmp/teams-local-api-20261118/runtime/runtime.mk local-down
```

Non usare i target generici `fresh` o `clean`, non cancellare la directory privata e non sostituire il profilo con il Compose dello stack precedente. `local-init` ora verifica soltanto l'istanza conservata; non la reinizializza. L'indirizzo host non è un endpoint remoto già configurato per i container di Envai BE.

### Verifiche e protezioni locali

Il leader ha verificato indipendentemente login e modifica del progetto nel browser reale, persistenza dopo ricaricamento e ripristino della descrizione originale, oltre alla lista della singola chiave attiva senza mostrarne il valore. La sessione di verifica è stata chiusa esplicitamente.

Il risultato finale comprende 41 test runtime con 433 asserzioni, 44 controlli eseguibili dei comandi Make, 17 verifiche HTTP reali e Pint su 14 file. La copertura delle righe PHP, includendo anche gli entrypoint non coperti unitariamente, è `484/549`, 88,1%. Sono passati anche 67 test indipendenti dei servizi auth nativi con 241 asserzioni. La console invariata dopo la patch ha superato 2272 test unitari, con copertura righe 97,05%, build di produzione e 226 test browser.

Quality gate finale `quality-gate-a`: PASS. Security finale `security-review-specialist-a`: PASS sul manifest dei 19 file runtime, SHA-256 `21fb0679b447270fa9b3b947e8308ecddd73281a7397a7c4e46ddca9fa718082`. I precedenti blocchi sono stati corretti, non ignorati perché l'ambiente è locale: variabili segrete ereditate escluse, identità verificata su connessione e riconnessione Laravel e prima dei job, upload temporanei nativi in tmpfs e cache di configurazione obsoleta resa inutilizzabile tramite percorso fissato sotto mount in sola lettura. I riavvii automatici `unless-stopped` sono mantenuti.

La scansione filesystem Trivy 0.76.2 con database aggiornato del 18 novembre ha confermato la correzione della HIGH nell'inventario console canonico. Le quattro HIGH residue nel report sono metadati di sviluppo del lockfile di una dipendenza pubblicata nella cache, distinti dal grafo effettivamente risolto, senza ignore o deroghe di raggiungibilità. Restano dichiarate le incertezze di applicabilità di livello inferiore su HtmlSanitizer meta-refresh e OpenTelemetry. La scansione non attesta le immagini binarie, i pacchetti OS o l'assenza di problemi nei tool di sviluppo. Evidenze sanificate sotto `tmp/teams-local-api-20261118/evidence/`.

### Impatto e limiti

Restano avviati soltanto i sette servizi richiesti nella nuova istanza: PostgreSQL, Redis volatile senza volume, control plane, worker, scheduler, console ed edge. Solo edge pubblica `127.0.0.1:8121`. I tre servizi PHP usano la rete interna senza uscita e il sorgente in sola lettura; directory segreti `0700`, quattro file `0600`. Nessun server o container di test effimero rimane avviato.

Provider, bucket e credenziali S3 restano vuoti; sono selezionati S3 privato e cifratura, senza fallback locale in chiaro. Fatturazione disattivata, mailer array, nessun Go gateway o fake filesystem avviato. Questo consegna API, console e gestione del progetto, non una generazione reale o una chat operativa. Collegamento a Envai BE, callback HTTPS e configurazione autorizzata di provider e storage restano necessari per il collaudo completo. Nessuna chiamata a pagamento, scrittura S3 reale, invio email esterno, pubblicazione, commit o push.

## Aggiornamento 2026-11-18: caricamento delle chiavi provider

### Configurazione e limiti

L'utente ha inserito le chiavi nel file privato canonico e ne ha confermato l'applicazione. Caricate nei soli tre servizi PHP le sei chiavi presenti: OpenAI, Vertex, Fal, Replicate, Recraft e BytePlus; Black Forest Labs rimane vuoto. Il controllo confronta in memoria input privato, ambiente e configurazione Laravel senza mostrare valori o fingerprint di credenziali. I tre segreti originari e i dati rimangono invariati. Sono stati ricreati soltanto i tre container PHP; gli altri undici servizi BE/Teams hanno conservato gli ID.

I placeholder espliciti in Compose usano la singola sorgente privata, senza env_file; Make elimina le sette variabili provider ereditate prima dell'interpolazione. PHPUnit usa chiavi fittizie in tutti gli adapter e le asserzioni confrontano booleani per non stampare valori reali in caso di errore. Nessuna credenziale provider è copiata in BE, frontend o servizi non PHP.

Il checker di readiness è stato eseguito senza HTTP. OpenAI, Vertex, Recraft e BytePlus non segnalano configurazione mancante; Fal richiede FAL_WEBHOOK_USER_ID e Replicate REPLICATE_WEBHOOK_SECRET. Questa prova non attesta validità o credito degli account. Storage S3/bucket e callback pubbliche restano da configurare, i 34 modelli BE sono inattivi e la rete PHP rimane senza egress. Nessuna chiamata provider, upload reale, scrittura S3 o generazione paid.

### Verifier e verifica finale

La security ha identificato che il precedente mount read-only della directory segreti dava al verifier accesso non necessario alle nuove chiavi finanziarie. Il blocco è stato corretto, non derogato: il verifier monta soltanto owner credential, chiave progetto e marker, come tre file read-only sotto tmpfs privata 0700, e usa solo la rete interna. Il controllo metadata del file canonico è stato spostato nel contesto Make autorizzato. Un probe indipendente conferma le tre sole presenze, l'assenza del file canonico e dell'env applicativo, l'assenza delle variabili provider e i modi 0700/0600. I container effimeri vengono rimossi.

Il leader ha rieseguito root Make: 45 test/549 asserzioni, copertura PHP completa 483/548 (88,1%), 65 controlli Make, 17 verifiche HTTP e Pint su 14 file. Quality-gate-a e security-review-specialist-a: PASS sul manifest finale di 19 file, SHA-256 `b906500889d23007f804aa1934c97d093636df9f582454e1ca69db7c6fdf1ab3`. Il fallback B aveva terminato senza implementare; C ha completato soltanto questa correzione preservando il lavoro utile.

Nuova scansione filesystem Trivy 0.76.2 con database corrente: report SHA-256 `013a6483f3b8b7dd5d0b16ff79f30ebdcf6d018e0c330a6d71d63e92f5bdc977`, stessi sei hash di dipendenza e stesse limitazioni di inventario già documentate. Nessun ignore, downgrade o pretesa di scansione OS/immagini. Evidenze sanificate in `tmp/teams-local-api-20261118/evidence/providers-20261118/`; il [piano eseguito](../plans/2026-11-18-local-image-api-collaudo.md) distingue questa configurazione dall'integrazione immagini E2E ancora incompleta.

## Aggiornamento 2026-11-18: caricamento della configurazione Contabo

### Configurazione e impatto

L'utente ha indicato endpoint `https://eu2.contabostorage.com` e bucket `cristian-prati-dev`, quindi inserito le due credenziali S3 nel file privato canonico. I soli tre servizi PHP ora caricano tali credenziali, regione `eu2`, indirizzamento path-style e URL pubblico vuoto. Rimangono cifratura, visibilità privata, IMDS disabilitato, Redis volatile e guardie dell'identità database. Nessun file privato è stato riscritto o mostrato.

Sette file runtime ignorati modificati; nessuna modifica a codice applicativo, schema, dipendenze, BE o FE. Make esclude anche le due variabili AWS ereditate. Il preflight riconosce il target privato autorizzato invece di richiedere S3 vuoto. PHPUnit forza credenziali fittizie in tutti gli adapter. Il flag facoltativo `LOCAL_CONFIG_ONLY=1` limita l'applicazione ai tre servizi PHP senza cambiare il normale avvio o saltare la verifica database; i test PHP usano un container effimero e il database `testing` già verificato.

Sono stati ricreati soltanto i tre servizi PHP; gli altri undici servizi BE/Teams conservano ID e orari di avvio, e tutti e quattordici rimangono attivi. La rete PHP resta interna senza uscita. Nessun provider o S3 è stato contattato e non è stata attivata alcuna generazione.

### Verifiche e limiti

Il leader ha rieseguito root Make: 47 test con 688 asserzioni, copertura PHP runtime completa `489/554` (88,2%), 77 casi Make, 17 verifiche HTTP e Pint su 14 file. Gli audit indipendenti confrontano solo in memoria file privato, ambiente e configurazione dei tre servizi per AWS, sei provider e tre segreti originari. Verificati anche rete interna, assenza di credenziali nei servizi ausiliari, tre soli mount privati del verifier e pulizia delle risorse effimere.

Quality-gate-a e security-review-specialist-a: PASS sul pacchetto di 23 file runtime e audit, SHA-256 `79568bfb27e6fbf67161059be3774a0ec7dccf815c2c705a2918f34fa9b2cbef`. Il manifest dei soli 19 file runtime è `a01f6934a4c5d815994315e5ab70cc4e30c633ef119ab7d814949a0c167681c5`. La scansione Trivy filesystem aggiornata produce `90177d54a8965714c9f0d5791005f4e7c7808fd2dd84c2060cf751b2638d4407`, con sei hash canonici invariati e le limitazioni già dichiarate, senza nuova pretesa di scansione OS o immagini. Evidenze in `tmp/teams-local-api-20261118/evidence/s3-20261118/`.

Questo risultato attesta caricamento della configurazione, non validità delle credenziali o raggiungibilità di Contabo. Privacy, versioning e object lock del bucket restano da verificare. Uscita Internet, callback HTTPS, attivazione dei modelli e chiamate a pagamento richiedono le rispettive autorizzazioni. Il [piano aggiornato](../plans/2026-11-18-local-image-api-collaudo.md) conserva il blocco esplicito sulla connettività e non dichiara concluso il collaudo E2E.

## Aggiornamento 2026-11-19: connettività e GPT Image 2 configurati

### Configurazione verificata

Completata la connettività applicativa autorizzata senza modificare Pi o dotfiles. I tre servizi PHP Teams raggiungono provider e Contabo. Il tunnel temporaneo espone soltanto il callback Envai firmato e quello Replicate protetto dalla firma nativa; Fal, Black Forest Labs e le altre API, console e download restano esclusi dall'ingresso pubblico. L'origine interna SDK e gli artefatti firmati relativi rimangono invariati.

La chiave di firma Replicate, necessaria anche al controllo nativo dell'intera catena di fallback, è stata recuperata tramite endpoint account in sola lettura e registrata in un solo campo del file privato canonico. Non sono stati mostrati valori o passati segreti negli argomenti. La rotazione o rimozione della configurazione ferma e verifica chiuso il gateway prima di applicare PHP, quindi controlla convergenza e readiness prima della riapertura; una breve indisponibilità callback durante l'applicazione è intenzionale.

Verificati accesso, privacy, versioning e object lock Contabo, oltre a una piccola prova nativa di cifratura, scrittura, lettura, decifratura e cancellazione dell'esatto oggetto sintetico. Nessun record media persistito o chiave Redis di prova rimane. Un seeder Laravel esplicito, locale e vincolato al database di collaudo rende selezionabile `teams:openai/gpt-image-2`, preservando gli altri 47 modelli e il prezzo indicativo `0.128000`. L'API picker autorizzata in-process restituisce 200 e un solo modello con generazione e modifica immagini; non viene dichiarato un login o test browser.

### Verifiche e blocco esterno

Verifiche indipendenti finali: 155 test Pest con 1037 asserzioni, copertura PHP completa 88,8%, 126 casi CLI, 17 controlli HTTP e Pint su 21 file; curation BE 8 test/101 asserzioni con copertura classi 96,0%, callback 3/20 con 88,8%, connection 43/189. Helper importazione segreto: 6 test e 89,1% delle righe eseguibili tracciate. Quality-gate-a e security-review-specialist-a: PASS sul manifest finale di 47 file `eaf45c7c0d36f612055059d04d56dde98c88a553e6d04aec713b60166456712c`. I blocchi precedenti sono corretti e conservati nel piano, non derogati. Le scansioni filesystem aggiornate mantengono hash canonici invariati e limiti di inventario dichiarati, senza attestazione OS/immagini.

Sedici servizi richiesti restano attivi, inclusi gateway e tunnel temporanei; nessun container di verifica rimane. Per riconciliare il collegamento usare il Makefile root con il profilo runtime e target `callback-up`; per fermare soltanto il tunnel e il gateway usare `callback-down`. Nessun commit, push, merge o reset dati.

La generazione reale non è dichiarata riuscita: durante la verifica finale risulta un'operazione fallita delle 12:29 CET, associata all'owner ma con origine iniziante non stabilita. OpenAI registra `429 / credit_balance_exhausted`, e la prediction Replicate è fallita. Non è stata rilanciata, cancellata o riprezzata; la contabilità incerta resta tale. Serve verifica del credito API dell'account operatore prima di un nuovo test avviato separatamente. Evidenze e limiti completi nel [piano di collaudo](../plans/2026-11-18-local-image-api-collaudo.md) e in `tmp/teams-local-api-20261118/evidence/connectivity-policy-correction-20261119/`.

## Aggiornamento 2026-11-20: callback asincroni e HTTP concorrente

### Riepilogo e motivazione

Corretto il collo di bottiglia immagini approvato dopo la verifica dei 93 secondi di blocco: il callback autentica e persiste l'evento cifrato, poi accoda soltanto l'identificatore. Interpretazione, download, trasformazione, storage e finalizzazione rimangono nel worker, con i guard nativi e senza contenuto nella coda. Recovery limitato agli eventi attivi e all'originale deadline, senza nuovi endpoint, schema, dipendenze o policy finanziarie.

### Correzioni e verifiche

Lock ordinati request/attempt/event, timeout job 180 secondi, lease e overlap 240 e visibilità database locale 240 proteggono duplicati e worker interrotti. Il test negativo reale ha mostrato perché la vecchia visibilità 90 poteva causare MaxAttemptsExceeded prima del middleware. Quattro worker HTTP locali evitano il monopolio del singolo processo anche per il download degli artefatti.

Il primo security gate ha bloccato un'ulteriore race: l'errore dispatch HTTP poteva sovrascrivere il claim Processing di un worker. Corretto il solo predicato a Queued; regressione con DatabaseJob/Fiber dimostra claim conservato, Accepted finale, una sola transizione e nessuna ripresa superflua. Il finding è corretto, non derogato.

Leader root Make: 184 test nativi/1185 asserzioni, 157 runtime/1072, Pint esplicito quattordici file e diff check passano. Coverage delta conservativa 195/207, 94,20%, Action 93,92%. Quality e security source PASS sul manifest di sedici file `3900c584020f23b15dbcb6ffe06c5e0d8c59829fdcddfafb764afa3c1dcf69cf`. Trivy 0.76.2, DB del 20 novembre e inventari canonici: zero HIGH/CRITICAL; residui inferiori valutati senza certificazione OS/immagine.

### Attivazione e limiti

Applicazione canonica config-only con gateway chiuso prima del refresh e riconciliazione prima della riapertura. Ricreati i tre servizi PHP nativi; la riconciliazione ha richiesto anche il refresh dei tre consumer BE API/Horizon/scheduler. Volumi, chiavi, dati, console, edge, tunnel, Reverb e frontend preservati. Il leader verifica master PHP più quattro worker, visibilità 240, health 200, sorgenti corrispondenti e sedici servizi attivi.

Nessuna nuova generazione, chiamata provider o mutazione finanziaria. Tre hold storici da 0,128 EUR rimangono pendenti per costo sconosciuto: dettagli individuali già purgati e ricerca ufficiale non forniscono prova di costo zero. La scelta sullo storno eccezionale è stata richiesta ma non presunta. La correzione callback è conclusa; il seguito contabile non è dichiarato risolto. Evidenze e stato nel piano collegato e sotto `/tmp/envai-image-followup-20261120/`.

## Aggiornamento 2026-11-20: nuova regola cliente per i fallback futuri

### Riepilogo e confini

Dopo consenso esplicito del developer, verified-fallback-v1 addebita soltanto i componenti verificati dei nuovi fallback immagini. Tentativi certamente falliti senza costo settled sono assorbiti dall'applicazione, con fonte fornitore ancora unknown, mai zero. La regola è server-pinned e non retroattiva; le tre vecchie prenotazioni restano sospese. Normativa e aspettativa billing aggiornate come eccezione stretta, nessun nuovo ruolo, API, schema o dipendenza.

### Correzioni verificate

Pin e set assorbito nei JSON privati esistenti, contabilità cliente separata dagli aggregati source unknown e customer_charge opzionale nel GET. L'SDK consumer usa gli extra nativi. Non sono assorbiti timeout/esiti incerti, errori sintetici di recupero risultati, withholding locale, successo senza prezzo o dati prezzo respinti. FAL distingue il proprio ERROR dalle risposte sintetiche dopo COMPLETED; Vertex distingue rating locale da SAFETY/blocked booleano esplicito. BFL conserva osservazioni quote non settled attraverso ACK/errori/risultato, senza promuoverle a prezzi effettivi; dati respinti non diventano stime USD. Un prezzo settled esplicito rimane conservato, e non viene nascosto dall'assorbimento.

La pubblicazione del prezzo usa l'ultimo marker sotto lock dopo I/O degli artefatti, evitando una race che cancellava un rifiuto concorrente. Brick Math controlla lo scaling dei crediti prima del cast intero; overflow non diventa zero. Il mirror legacy cost_usd viene scritto solo nel range DECIMAL(16,8), mantenendo il prezzo esatto e la finalizzazione anche per valori superiori. Il backend rifiuta importi positivi quando non esiste alcun componente prezzato e non ripiega sul totale fornitore dopo un settlement con set assorbito.

### Verifiche, attivazione e pubblicazione

Leader root Make: 1483 test/7307 asserzioni, backend Sail 320/2274; Pint 38/76. Delta eseguibile 97,09% native e 99,65% BE, Generate 95,83%, Resource 100%. Qualità e sicurezza PASS sul pacchetto native e7d226ad8b7366cb1e32e0312461940ac278e4e1ff8d0209a5a37aaa7ce97968 e consumer f3c52f40d82f62c23d7527fe2728f077c547f0951033cafbf48baabd1b58a738, con snapshot ricontrollate. Inventari canonici e limitazioni scan restano documentati, senza certificazione OS/immagine.

Riavvio del worker nativo e riconciliazione dei consumer BE tramite callback gate chiuso/verificato e riaperto soltanto dopo convergenza. Processi sorgente corrente, SDK v1.6.0, health 200 e sedici servizi; nessuna nuova inferenza, mutazione storica, schema, chiave o Pi. Il developer autorizza separatamente commit e push delle modifiche implementative FE/BE/Teams sui branch correnti dopo il controllo segreti. Prove finali sotto /tmp/envai-new-fallback-billing-20261120/, piano esecutivo BE collegato preserva tutte le baseline e i finding risolti.
