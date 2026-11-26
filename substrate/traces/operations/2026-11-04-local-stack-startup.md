---
status: completed
created_at: 2026-11-04
updated_at: 2026-11-10
files_edited:
  - apps/control-plane/docker/8.5/Dockerfile
  - substrate/traces/operations/2026-11-04-local-stack-startup.md
  - /var/home/cristian/.cache/envai-teams-local/runtime.mk
  - /var/home/cristian/.cache/envai-teams-local/mailpit.compose.yaml
rationale:
  - Avviare lo stack locale richiesto sul branch approvato, senza interferire con gli altri progetti.
  - Sostituire il pin MongoDB non più disponibile con la versione pubblicata nello stesso repository.
  - Consegnare le email applicative al Mailpit locale invece del driver log, senza avviare ResendBox.
  - Conservare le impostazioni SMTP nel processo HTTP figlio di artisan serve, oltre che nei comandi CLI.
supporting_docs:
  - ../../../docs/getting-started/installation.md
  - ../../../docs/contributing/development.md
  - ../../../docs/contributing/resendbox.md
  - ../../../.github/CONTRIBUTING.md
  - ../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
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
