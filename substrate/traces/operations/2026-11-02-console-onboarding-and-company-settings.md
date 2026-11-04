---
status: completed
created_at: 2026-11-02
updated_at: 2026-11-04
files_edited:
  - AGENTS.md
  - docs/contributing/console.md
  - apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - apps/control-plane/config/envai.php
  - apps/control-plane/tests/Unit/Config/EnvaiInvitationConfigTest.php
  - apps/console/src/app/register/page.tsx
  - apps/console/src/app/invitations/accept/page.tsx
  - apps/console/src/app/settings/company/page.tsx
  - apps/console/src/components/ui/password-input.tsx
  - apps/console/src/components/login/login-form.tsx
  - apps/console/src/components/login/login-view.tsx
  - apps/console/src/components/register/register-form.tsx
  - apps/console/src/components/register/register-view.tsx
  - apps/console/src/components/register/registration-validation.ts
  - apps/console/src/components/auth/invitation-accept-view.tsx
  - apps/console/src/components/auth/invitation-register-form.tsx
  - apps/console/src/components/shell/shell-user-menu.tsx
  - apps/console/src/components/shell/shell-user-card.tsx
  - apps/console/src/components/shell/shell-sidebar.tsx
  - apps/console/src/components/shell/shell-nav.ts
  - apps/console/src/components/settings/company-settings/company-settings-view.tsx
  - apps/console/src/components/settings/company-settings/company-invitations-manager.tsx
  - apps/console/src/components/settings/company-settings/company-invitations-list.tsx
  - apps/console/src/components/settings/company-settings/company-invitation-create-dialog.tsx
  - apps/console/src/components/settings/settings-breadcrumb.tsx
  - apps/console/src/components/billing/billing-view.tsx
  - apps/console/src/lib/auth/hooks.ts
  - apps/console/src/lib/auth/schemas.ts
  - apps/console/src/lib/auth/service.ts
  - apps/console/src/lib/auth/invitation.ts
  - apps/console/src/lib/company-invitations/schemas.ts
  - apps/console/src/lib/company-invitations/service.ts
  - apps/console/src/lib/company-invitations/form-state.ts
  - apps/console/messages/it/registration.json
  - apps/console/messages/it/login.json
  - apps/console/messages/it/settings.json
  - apps/console/messages/it/shell.json
  - apps/console/messages/it/billing.json
  - apps/console/src/i18n/messages.ts
  - apps/console/tests/route-wrappers.test.tsx
  - apps/control-plane/app/Actions/v1/Auth/RegisterAuthAction.php
  - apps/control-plane/app/Actions/v1/Auth/VerifyEmailAuthAction.php
  - apps/control-plane/app/Providers/AppServiceProvider.php
  - apps/control-plane/routes/api.php
  - apps/control-plane/resources/views/emails/auth/verify-email.blade.php
  - apps/control-plane/resources/views/emails/auth/verify-email-text.blade.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Auth/RegisterAuthActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Auth/VerifyEmailAuthActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Auth/SendEmailVerificationNotificationAuthActionTest.php
  - apps/control-plane/tests/Feature/Http/Actions/v1/Auth/ResetPasswordAuthActionTest.php
  - apps/control-plane/tests/Unit/Contracts/OpenApiContractTest.php
  - apps/console/src/app/verify-email/page.tsx
  - apps/console/src/components/auth/verify-email-view.tsx
  - apps/console/src/lib/auth/email-verification.ts
  - apps/console/messages/it/verify-email.json
  - apps/console/tests/email-verification-fixtures.ts
  - apps/console/tests/email-verification.test.ts
  - apps/console/tests/verify-email-view.test.tsx
  - apps/console/tests/auth-service.test.ts
  - apps/console/tests/register-view.test.tsx
  - apps/console/tests/login-view.test.tsx
  - apps/console/e2e/auth-onboarding-support.ts
  - apps/console/e2e/registration.spec.ts
  - apps/console/e2e/verify-email.spec.ts
  - packages/contracts/openapi.yaml
  - docs/openapi.yaml
  - docs/reference/authentication.md
  - docs/reference/api.md
  - docs/concepts/tenancy.md
  - docs/getting-started/hosted.md
  - docs/getting-started/installation.md
  - docs/self-hosting/deployment.md
  - docs/self-hosting/tenancy-cutover-runbook.md
  - docs/self-hosting/troubleshooting.md
  - /var/home/cristian/.cache/envai-teams-local/runtime.mk
  - /var/home/cristian/.agents/skills/local-runtime-refresh/SKILL.md
rationale:
  - Expose the existing registration and invitation flows without new principals, company rights, default resources or paid work.
  - Move account and company settings into the footer user menu and give the existing financial page a separate primary navigation entry.
  - Keep invitation secrets in ephemeral memory and make the default invitation email link reach the static console page.
  - Leave public signup unauthenticated and support guest email confirmation with branded English mail and a timed return to login.
  - Refresh the running local console after verified changes, as subsequently requested by the user, without restarting unrelated services.
supporting_docs:
  - ../plans/2026-11-01-console-onboarding-and-company-settings.md
  - ../plans/2026-11-04-registration-email-confirmation.md
  - ../../../docs/contributing/console.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
---

# Registrazione e impostazioni aziendali della console

## Summary of changes

La demo espone il toggle password nel login, la registrazione pubblica e l'accettazione degli inviti. Account, Impostazioni aziendali ed Esci sono nel menu sul nome utente in basso; la navigazione principale distingue Fatturazione. Le impostazioni aziendali gestiscono elenco paginato, creazione, reinvio e revoca degli inviti con i diritti amministrativi già esistenti.

Il nuovo onboarding riusa le API Laravel: registrazione pubblica crea un profilo e un'azienda amministrata, mentre registrazione o accettazione da invito non creano un'altra azienda. Nessun nuovo endpoint, schema, ruolo, progetto, risorsa o chiave automatici. Il solo adeguamento backend è il fallback del link invito a `/console/invitations/accept`, preservando gli override configurati.

## Technical reasoning

La console resta un export statico. I form parlano con API same-origin, cookie e CSRF; non introducono Server Actions o bearer. Il toggle password è un pulsante accessibile, inizialmente nascosto, con stato e nome annunciati. Il menu utente supporta tastiera, Escape, uscita con Tab e ritorno del focus; link e logout mantengono le protezioni delle bozze e delle mutations pendenti.

L'invito arriva nel frammento, è letto in un ref e rimosso dall'indirizzo. Non viene inserito in query string, storage persistente, chiavi cache, variables delle mutations, log o testo del DOM. L'accesso inline mantiene il token solo durante la transizione intenzionale e richiede una nuova lettura di Me prima di mostrare l'accettazione esplicita. Stato, email, scadenza e azienda dell'invito restano decisi dal backend, senza fallback alla registrazione pubblica.

I dati degli inviti sono company-scoped e separati per persona, azienda e pagina; la gestione funziona anche senza progetti. Errori, ruoli non ammessi, cambi di scope e risposte tardive non mostrano dati della vecchia azienda né riutilizzano un draft. Le risposte vengono validate, i segreti non sono esposti e le actions restano limitate agli inviti pending validi. Credito, prenotazioni, consenso, imposte e regole finanziarie non cambiano.

## Impact assessment

- Baseline `527fbfd763f8a22bc9c3f0492f123eeaab2f19d7`, branch `feature/user-company-projects` confermata dall'utente. Il package di review comprende 66 file di codice, test, messaggi e autorità; la lista sopra evidenzia i file principali. Il manifest completo è conservato privatamente in `/home/lorenzo/.cache/envai-console-onboarding-20261101/review/manifest.json`.
- Nuovi percorsi `/console/register/`, `/console/invitations/accept/` e `/console/settings/company/`. Fatturazione mantiene `/console/settings/company/billing/` e il bookmark `/console/billing/`.
- Solo la console della demo è stata sostituita; i nove altri servizi mantengono identità, immagini, porte e mount nel confronto di promozione. Il blocco console del profilo canonico è stato aggiornato con backup privato, valori risolti e conservazione byte per byte del contenuto esterno. Nessun reset, seed, modifica dei dati applicativi o riavvio degli altri servizi.
- Un runbook host non richiesto è stato creato durante la delega operativa. Il leader lo ha respinto e ne ha fatto rimuovere esclusivamente il nuovo file, dopo averne verificato hash e assenza di modifiche utente. Nessun artefatto estraneo è rimasto.
- Nessun commit, push o nuova CI remota in questo task. Telemetria e binario locali preesistenti rimangono esclusi e intatti.

## Validation steps

- Parent ha eseguito i sei target console root con dipendenze read-only e il runner che monta gli E2E reali: lint, Prettier, typecheck, 1597 test unitari in 87 file, build statico e 154 test Playwright passano. Restano due warning ESLint preesistenti, fuori delta. Nessun test eliminato, saltato o indebolito.
- Copertura delta: 639/682 righe eseguibili, 93,70%, ricavate dalla mappa Istanbul e dalle righe aggiunte/modificate. Ogni file UI modificato con logica eseguibile supera 80%; servizi, schema e hook auth e inviti sono coperti al 100%. Le tre nuove funzioni di pagina sono esercitate dai test di route e coperte al 100%. Configurazione, messaggi e documentazione: copertura N/A.
- Root Make Pest su PostgreSQL testing privato: 160 test, 1059 asserzioni, nessun warning finale. Coprono registrazione, inviti, verifica, reset password, sessione/CSRF e il nuovo fallback/override del link con frammento. Pint passa i due file PHP del delta. Nessun SMTP reale o database della demo è stato usato dai test.
- Le prime prove hanno esposto lifecycle e fixture incomplete, effetti React non ammessi, un confine Server/Client errato, aspettative E2E del vecchio titolo e una collisione tra placeholder e identità sintetica. Sono state corrette con deleghe ristrette; le prove fallite v1-v4 restano conservate. Un cache generato nel workspace è stato spostato fuori dai sorgenti; tmpfs di sessione e cache risultati Pest sono state corrette solo nel runner privato, senza cambiare dipendenze o test.
- Helper di anteprima eseguito dal parent tramite Make: nuova logica onboarding coperta al 95,72%, entrypoint all'86,67%. Il lifecycle e i sette helper di pubblicazione sono copie byte-identiche di codice già verificato, non nuova logica. Nessun vecchio archivio di prove è stato sovrascritto.
- Quality fallback B PASS sul manifest `95f361d187bd0b4787b1c3e74514a432b5c144161efb78100eca94675ef9517a`; il primario DeepSeek è escluso per outage già provato nella sessione. Security primary A PASS sulla superficie coerente auth/config/inviti. Nessuna modifica eseguibile dopo quei verdict; chiarimenti di chiusura Markdown verificati staticamente.
- Browser Use effettivo su fixture privata: desktop 1440px e mobile 320px, password visibile su azione esplicita, cinque campi di registrazione, menu aperto con Enter e chiuso con Escape/focus restituito, impostazioni senza progetti e Fatturazione senza credito riservato. Sette PNG salvati, quattro immagini significative lette dal leader; nessun overflow orizzontale. I contatori diagnostici indicano zero richieste esterne, pagamenti, SMTP, registrazioni o membership reali.
- La promozione ha usato Root Make, servizio console esplicito e dipendenze vuote. Il freeze iniziale ha rifiutato correttamente il nuovo test delle route: la differenza era solo quel file, il vecchio freeze è stato conservato e la sorgente ricongelata. Fonte completa `70e4cba971f9e2f18a978b2a17de75ca8dc54e400343dfb33c40953858583f27`, export `06b5a2a8d3acba60f8e0963971cfdcf9cf04f252ce78f2d96a54e4673b8e1432`, immagine attiva `08895b955a4be55f37139bba76ae53c2d4f8595805600006aad9a26eb53478e9`, container `037c31ee5c90aa20cdf644706684c83835785f74850d353adab167266ad7286c`, utente 65534:65534, rootfs read-only e health healthy.
- Parent ha confrontato HTTP 200 e bytes dell'HTML di login, registrazione, accettazione, impostazioni aziendali e fatturazione con l'export testato: identici. Il profilo canonico senza overlay aggiuntivo conserva il nuovo export e tag. I container backend montano già la configurazione corrente read-only, senza cache config/route e senza necessità di riavvio.
- Tutti i container, volume e rete testing del task, il server di anteprima e le due tab Browser Use aperte dal task sono stati rimossi o chiusi. I dieci servizi persistenti della demo sono healthy; export e immagini necessari a rebuild/rollback sono conservati.

## Limite operativo della posta

Il leader ha letto soltanto i metadati runtime: il link invito è `http://100.115.67.57:8111/console/invitations/accept`, ma il mailer della demo è `array`. La UI e le API sono verificate; la demo non consegna email. Prima di usare verifica account e inviti con destinatari reali va configurato un trasporto email effettivo. Nessuna registrazione, invito o consegna email reale è stata effettuata o dichiarata.

Il ledger completo resta nel [piano eseguito](../plans/2026-11-01-console-onboarding-and-company-settings.md); log, coverage, screenshot e proof di promozione sono nell'H privato dedicato. La chiusura documentale usa soli controlli statici, test eseguibili e copertura N/A.

## Aggiornamento 2026-11-04: registrazione e conferma email

### Sintesi

Su richiesta esplicita dell'utente, la registrazione pubblica non autentica più il nuovo account: la console porta al login con un avviso di controllare la posta. La verifica funziona senza una sessione autenticata e mostra la nuova pagina `/console/verify-email/`, con collegamento al login e navigazione automatica dopo dieci secondi dal successo.

L'email usa viste HTML e testo Envai Teams in inglese, con grafica zinc/arancio, pulsante di verifica, scadenza e link alternativo. Non usa il template email Laravel. Registrazione tramite invito, login esplicito e reinvio autenticato mantengono il comportamento precedente.

### Motivazione tecnica

Il flusso riusa la firma temporanea Laravel e l'endpoint esistente. Il link email contiene l'URL API firmato nel frammento `#verification_url=...`: la pagina lo acquisisce in memoria privata, lo rimuove dall'indirizzo, verifica origine e percorso e mostra il risultato reale dell'API. Il successo restituisce soltanto `{"data":{"email_verified":true}}`, senza identità, e non autentica né sostituisce un utente già collegato. Errori o link scaduti non attivano conferma o timer.

Le prove iniziali con firme sintetiche non avevano rilevato un controllo frontend a 40 caratteri invece dei 64 dell'HMAC-SHA256 Laravel. Il leader ha respinto quella parte, delegato la correzione sequenziale al fallback e rieseguito le verifiche con fixture crittografiche realistiche. Il dettaglio e i checkpoint restano nel [piano di registrazione e conferma](../plans/2026-11-04-registration-email-confirmation.md).

### Impatto

Nessun nuovo endpoint, migrazione, dipendenza, ruolo o operazione a pagamento. I contratti OpenAPI e le istruzioni correnti descrivono ora registrazione senza autenticazione automatica e verifica guest. Le modifiche locali preesistenti al Dockerfile e al record di avvio stack restano intatte. Nessun commit, push o promozione della console in esecuzione; l'immagine locale preesistente resta attiva. Rendering e prove locali non dimostrano consegna email esterna o rilascio in produzione.

### Verifiche

- Pest su database dedicato `testing`, dopo verifica di database, assenza `DB_URL` e configurazione non in cache: 115 test auth, 844 asserzioni; 18 test contratto, 1115 asserzioni. Cookie e CSRF reali provano che signup resta guest e che la verifica non sostituisce un'altra identità.
- Copertura PHP: registrazione 96,43%, verifica 100%, provider 97,67%. Pint esplicito passa tutti i nove file PHP modificati.
- Target root `console-lint`, `console-formatcheck`, `console-typecheck`, `console-test`, `console-build` e `console-e2e`: 1637 test in 89 file e 160 test browser passano. Copertura console 96,67% righe, 92,7% branch; nuovi file eseguibili al 96% e 97,72%, servizi e schema auth al 100%. Nessuna soglia abbassata e nessun test eliminato o saltato.
- `make test-edge` passa routing, runtime, hardening, redazione log, cache auth e streaming su risorse isolate poi rimosse. Il runner sceglie Docker perché manca `aardvark-dns` per la compatibilità di rete Podman.
- Quality judgment PASS sul package di 44 file `b81f06d1d1285db5a63827fae336c36b2cec5c06025f3a98100a693d328706a9`; revisione di sicurezza focalizzata, read-only e response-only, PASS. Restano soltanto advisory non bloccanti sul ref login ridondante, regex ULID frontend più permissiva sui target impossibili da firmare e testo che raccomanda la verifica prima dell'accesso.
- Il leader ha letto screenshot desktop, mobile 320px, token scuri forzati e avviso login. Browser Use ha verificato avviso, errore per link mancante e HTML email renderizzato con URL sintetico innocuo, senza overflow. Nessun account applicativo o invito creato per le prove grafiche; nessuna email inviata da tali prove.
- Mirror OpenAPI byte-identici; Markdown lint, link relativi, newline, 42 blocchi shell e `git diff --check` passano. Le sole chiusure Markdown hanno test eseguibili e copertura N/A.
- Server di anteprima, container temporaneo e tab Browser Use chiusi; stack preesistente non riavviato. Log, coverage e screenshot sono artefatti locali sotto `/tmp/` e nella directory coverage console, non evidenze di CI remota.

## Aggiornamento 2026-11-04: aggiornamento della console locale in esecuzione

### Decisione e modifica

L'utente ha successivamente chiesto di includere sempre l'aggiornamento dell'applicazione locale in esecuzione dopo le modifiche verificate. La preferenza è registrata nella skill locale `local-runtime-refresh`, senza autorizzare pubblicazioni remote o deploy in produzione. Questo aggiornamento supera il precedente limite operativo della sola build senza promozione locale.

Il profilo privato `/var/home/cristian/.cache/envai-teams-local/runtime.mk` conserva porte, overlay SMTP e permessi 0600 e aggiunge soltanto `console-apply`, limitato al servizio console con `--no-deps --no-build --pull never`. La build e l'applicazione usano il Makefile root e quel profilo:

```bash
make -f Makefile -f /var/home/cristian/.cache/envai-teams-local/runtime.mk console-image
make -f Makefile -f /var/home/cristian/.cache/envai-teams-local/runtime.mk console-apply
```

### Rollback e preservazione

Il primo preflight si è fermato prima della build: il container era ancora attivo, ma il vecchio ID immagine `417148f9...` non era più presente nello store Docker. La successiva verifica ha dimostrato che l'immagine canonica locale `df387c6d...` contiene gli stessi 170 file statici e lo stesso Caddyfile, con metadati, impostazioni effettive e protezioni runtime equivalenti. Il leader ha confrontato indipendentemente i manifest prima di accettarla come rollback. Il tag conservato è `envai-console:local-rollback-20261104T141148Z`: è equivalente per contenuti e comportamento, non una copia con il vecchio ID. Nessun import, export, commit o ricostruzione del filesystem del container.

È stato sostituito soltanto il container console, ora `be7b3719f943421ce10b2805cc04b5a1aa5d2331fd526f9c01c92879d6b09d1d`, con l'immagine `sha256:20003e8c016a1721de2e8c9662293d7c6c896f1dafc94d922ad4feb625831adb`. Gli altri nove container conservano gli ID e le immagini precedenti. Nessun riavvio di edge, PHP, datastore o Mailpit, nessuna modifica a database, `.env`, overlay SMTP o sorgenti applicativi. La console richiesta resta avviata e healthy.

### Verifiche indipendenti

- `config-check` e `make -n console-apply` passano; il dry-run Compose reale è limitato alla console. La seconda applicazione delegata è idempotente e conserva l'ID del nuovo container.
- Il leader ha interrogato attraverso l'edge login con avviso, registrazione, nuova pagina verifica e health: HTTP 200. La route verifica prima rispondeva 404.
- Quattro pagine HTML e sedici asset statici recuperati indipendentemente dall'edge hanno hash identici a quelli della nuova immagine. Il package sorgenti di 44 file resta `b81f06d1d1285db5a63827fae336c36b2cec5c06025f3a98100a693d328706a9`, quindi le precedenti prove di codice e sicurezza restano applicabili.
- Ispezione runtime diretta: UID/GID 65534:65534, rootfs read-only, tutte le capability rimosse, no-new-privileges e health healthy. Confronto indipendente degli altri nove container: identità e immagine invariate.
- Browser Use sulla console realmente in esecuzione mostra l'avviso di controllare la posta e il corretto errore per link mancante, senza overflow. Nessun account, invito, invio SMTP o turno AI creato per questa prova. Tab e container di probe chiusi; nessun server temporaneo lasciato attivo.
- Quality judgment focalizzato: PASS sul target privato e sulle prove runtime. Copertura e nuovi test applicativi N/A, perché non ci sono nuove linee applicative; il comportamento operativo è coperto da build, applicazione limitata, idempotenza e controlli di contenuto e isolamento. Nessun nuovo gate security sul solo follow-up, senza variazioni ad API, autenticazione, segreti o privilegi.

Le evidenze strutturate valide sono `final-report.json` e `content-match.json` in `/var/home/cristian/.cache/envai-teams-local/console-apply-20261104T141653Z/`; equivalenza rollback in `rollback-equivalence-20261104T141148Z/` nella stessa directory privata. File iniziali falliti e output diagnostici sono conservati come tentativi superati, non come prova di completamento. Il [ledger del piano](../plans/2026-11-04-registration-email-confirmation.md) distingue la prima chiusura, la nuova autorizzazione e la promozione verificata.
