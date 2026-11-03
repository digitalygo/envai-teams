---
status: completed
created_at: 2026-11-02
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
rationale:
  - Expose the existing registration and invitation flows without new principals, company rights, default resources or paid work.
  - Move account and company settings into the footer user menu and give the existing financial page a separate primary navigation entry.
  - Keep invitation secrets in ephemeral memory and make the default invitation email link reach the static console page.
supporting_docs:
  - ../plans/2026-11-01-console-onboarding-and-company-settings.md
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
