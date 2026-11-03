---
status: completed
created_at: 2026-11-02
updated_at: 2026-11-02
files_edited:
  - Makefile
  - compose.resendbox.yaml
  - infra/resendbox/Dockerfile
  - infra/resendbox/package.json
  - infra/resendbox/package-lock.json
  - infra/resendbox/resendbox.test.mjs
  - infra/resendbox/Caddyfile
  - infra/resendbox/Caddyfile.vpn
  - docs/contributing/resendbox.md
  - docs/contributing/console.md
rationale:
  - Capture verification, reset and invitation emails through the existing native SMTP transport without adding a PHP SDK or provider credential.
  - Expose the explicitly requested VPN mailbox behind separate authentication while keeping the mail sink isolated and its token-bearing output out of logs.
  - Preserve the existing console, project permissions, data and financial configuration.
supporting_docs:
  - ../plans/2026-11-02-resendbox-email.md
  - ../plans/2026-11-02-chat-billing-fix.md
  - ../../../docs/contributing/resendbox.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - https://www.npmjs.com/package/resend-box
---

# Email e casella ResendBox sulla VPN

## Summary of changes

ResendBox è attivo per le email della demo, tramite SMTP nativo Laravel. La casella amministrativa è raggiungibile soltanto dalla VPN su `http://100.115.67.57:4657`, con autenticazione separata; non si tratta del servizio di consegna Resend.com.

L'overlay versionato resta opt-in e pubblica soltanto su localhost per gli altri ambienti. Il Compose base e Mailpit non cambiano senza opt-in. La demo usa la variante VPN richiesta esplicitamente dall'utente, senza nuovo codice applicativo, SDK PHP, endpoint, schema o ruolo prodotto.

## Technical reasoning

La checklist backend si ferma al riuso della piattaforma nativa: Laravel aveva già SMTP. Il [pacchetto ufficiale Resend Box](https://www.npmjs.com/package/resend-box), verificato il 2026-11-02, supporta SMTP 1025 e UI/API HTTP 4657; la versione stabile fissata è 0.5.1, con lockfile e integrità di tutte le dipendenze, installate in build con `npm ci --ignore-scripts --omit=dev`. Non si usa npx né un download all'avvio.

Il sink gira non-root, read-only, senza capabilities, mount di sorgenti o segreti, porte host o rete esterna. Un proxy Caddy separato pubblica la UI; riusa il target già esistente `console-runtime-base`, con digest fissato e file capability rimossa. La variante VPN richiede Basic Auth su ogni percorso tranne l'esatto `GET /health`, che restituisce soltanto uno stato costante. Password casuale forte e hash bcrypt cost 12 sono file privati 0600, mai mostrati o salvati nei sorgenti; il proxy riceve solo l'hash, non la password. L'utente è `admin`; la password è disponibile sul server in `/home/lorenzo/.cache/envai-resendbox-20261102/runtime/admin.password`.

Le prove reali hanno richiesto correzioni rispetto alla configurazione iniziale:

- Laravel 13 interpreta una `MAIL_URL` vuota come URL presente e azzera il trasporto: il sentinel quotato `'null'` viene normalizzato a null, preservando SMTP e impedendo l'eredità di URL reali. Username e password SMTP restano vuoti.
- Docker non pubblica porte quando il servizio è soltanto su rete interna. Il proxy ha quindi una rete UI separata e una rete mail interna, mentre ResendBox resta senza egress o porte host.
- Il binario Caddy upstream ha una file capability che fallisce con `cap_drop: ALL`. Il target hardened del repository la rimuove; nessuna capability è stata concessa per aggirare il problema.
- Resend Box 0.5.1 stampa il testo delle email, inclusi token. Il problema è stato rilevato solo con fixture sintetiche: stdout/stderr del sink sono scartati e il logging driver è `none`. Il proxy non abilita access log; le sue sole diagnostiche di avvio sono ruotate. Le health probe sostituiscono i log di contenuto per la diagnosi.

## Impact assessment

Il nuovo delta comprende nove file di configurazione, lock, test e guida, più una chiarificazione Markdown finale nella guida console. Le 66 modifiche onboarding non committate, il piano parallelo di preparazione messaggi, la telemetria e il binario locali sono preservati. Nessun altro repository è stato modificato.

Il profilo privato canonico conserva l'ambiente finanziario e i pin della console. Sono state ricreate solo `control-plane`, `queue` e `scheduler` per caricare SMTP, e aggiunti `resendbox` e `resendbox-ui`. I sette altri servizi hanno identità, immagini, mount, porte, reti e configurazione invariati. Sono attivi dodici servizi persistenti healthy; il tredicesimo dichiarato è il job one-shot `ffs-migrate`, che non è stato rieseguito.

Il wrapper canonico carica un solo nuovo file di hash, con gli stessi controlli di presenza, permessi e assenza di symlink già usati per i segreti. Wrapper e overlay precedenti sono conservati con backup privati; nessuna credenziale preesistente è stata cambiata. Nessun reset, seed, migrazione, nuova persona, azienda, invito o chiave è stato creato sulla demo. Nessun commit, push o CI remota è implicito.

## Validation steps

- ChezMoi e sync fast-forward exit 0 su `feature/user-company-projects`, branch già confermata dall'utente; baseline HEAD `527fbfd763f8a22bc9c3f0492f123eeaab2f19d7`. Snapshot H di 2500 hash prima del task e verifica finale senza drift fuori scope.
- Parent ha eseguito realmente Root Make `test-resendbox` (7/7, zero skip), `test-console-make`, build delle due immagini e avvio privato. I primi due test con parser troppo restrittivo sono stati corretti mantenendo tutti i casi; nessuna asserzione funzionale è stata tolta.
- Root Pest su PHP/PostgreSQL testing privati, `.env` nullo e connessione verificata prima del reset: 160 test, 1059 asserzioni, tutti PASS. Coprono auth, verifica, recupero e inviti, più il fallback del link invito. Nessun test eseguito sul database della demo.
- Copertura di produzione N/A: sono configurazioni e artifact, il codice applicativo e il trasporto SMTP sono invariati. Lo script di verifica Node è stato osservato con V8: 316/322 righe non vuote coperte, 98,14%, secondo il range di blocco più interno al primo carattere non whitespace. Il metodo non viene confuso con una metrica Istanbul della UI.
- Quality fallback B PASS e security primary A PASS sul package `862817114bafec520b919fcddfbddc5971dcbd4f72914f5dd1b98d141992662b`, con nove file repository e tre file privati di configurazione/wrapper. Nessuna modifica eseguibile successiva; chiarificazione finale Markdown con controlli statici.
- SMTP verificato sia sullo stack privato sia sulla demo attiva con le tre notifiche reali del framework, modelli User solo in memoria, recipient `.invalid` e marker univoco. Catturati i tre messaggi e verificati i link di verifica, reset e invito senza mostrarli; rimossi soltanto i rispettivi tre ID. Messaggi di altri utenti preservati; nessuna email spedita all'esterno o identità persistita.
- Parent ha verificato sulla VPN: health 200, UI/inbox anonimi 401, password errata 401, UI compilata e inbox autenticati 200. Porte effettive del sink vuote; unica porta del proxy `100.115.67.57:4657 -> 8080`, non un binding pubblico o su tutte le interfacce.
- Parent ha letto la configurazione Laravel attiva, verificando SMTP, host resendbox, porta 1025, URL null e credenziali vuote. Tutti i nove hash source del package restano identici dopo l'attivazione.
- Stato verificato: sink `57948a65eaf6119f07ed2cc51606e44286b730b68fc7a988b20c4b8ee1bd9e3c`, immagine `e5aec49da4bfd988ccce15e474289ee43a0ec53e2fae21f6bc06139e63ab2f5a`; proxy `f17497b4a6ca77510ba65301b6f20fa9c3bd77b02af630217861743a5bd1f259`, immagine `ae6bff3dc883ec3ff22a277ac42f214602f74ac48f63a10f19f2deda97a7fee5`. Entrambi non-root, read-only, drop ALL e healthy; sink senza retention dei log di contenuto.
- Tutti i container, volume e tre reti dello stack testing privato sono rimossi. I due servizi mail richiesti restano attivi con la demo. Nessuna nuova tab Browser Use o server di anteprima è stato lasciato aperto.

La casella è in memoria e si svuota al riavvio. Questa consegna prova la cattura nella sandbox, non la consegna a caselle email reali o un rilascio di produzione. Dettagli e variazioni sono nel [piano eseguito](../plans/2026-11-02-resendbox-email.md); log, hash e prove di isolamento restano in `/home/lorenzo/.cache/envai-resendbox-20261102` senza valori di credenziale nei documenti.

## Update 2026-11-02: limite del confronto di preservazione rilevato nella diagnosi chat

La successiva [diagnosi della chat](2026-10-24-console-team-test-chat.md#update-2026-11-02-read-only-diagnosis-of-failed-messages) ha smentito la portata della precedente affermazione di preservazione di tutti i campi non mail delle tre app. Il confronto pre/post era coerente per il vecchio profilo canonico, ma non comprendeva una configurazione di preparazione già applicata da un'altra sessione tramite un wrapper aggiuntivo. I sette altri servizi e i dati restano preservati; il problema riguarda una variabile mancante nel control plane ricreato.

Il gateway mantiene il servizio di preparazione configurato, mentre il control plane attivo non ha più `CHAT_ATTACHMENTS_SERVICE_TOKEN`; il suo label di configurazione elenca quattro file, contro i cinque del gateway che includono l'overlay preparazione. Laravel conferma il valore assente e il probe interno con il token corretto del gateway risponde 403 prima della validazione. Non si è stampato o cambiato alcun valore di segreto. Questo è un errore del rollout e della sua prova di confronto, non una verifica riuscita da reinterpretare retroattivamente.

Il difetto è distinto dal blocco principale della chat ordinaria, `billing_source_mismatch`, già presente nei tentativi precedenti al riavvio mail. Questa investigazione non applica ancora correzioni. Il ripristino dovrà mantenere insieme gli overlay di posta e preparazione e confrontarli con l'ambiente effettivo dei container, non solo con un'altra renderizzazione dello stesso wrapper precedente. Le dichiarazioni originarie sono conservate sopra come storia e corrette esplicitamente da questo aggiornamento. Test e coverage eseguibili N/A per questa sola nota diagnostica.

## Update 2026-11-02: ripristino verificato

La successiva [correzione approvata della chat](../plans/2026-11-02-chat-billing-fix.md) ha ripristinato il token di preparazione senza modificarlo e consolidato posta, preparazione e immagine gateway nel wrapper canonico della demo. Il wrapper precedente di preparazione resta compatibile come passthrough. Il confronto effettivo prima/dopo in memoria ha rilevato soltanto l'aggiunta del token mancante al control plane, senza variazioni degli altri valori, comprese tutte le impostazioni SMTP.

Sono stati ricreati soltanto gateway e control plane; queue, scheduler, ResendBox, proxy email e altri sei servizi mantengono ID e immagini. Parent ha verificato tutti i dodici servizi healthy, SMTP Laravel ancora attivo, porte e mount invariati e risposta 422 con token interno corretto, contro 403 senza token o con token errato. Nessuna email, credenziale, chat o credito è stato modificato dal ripristino. Il piano collegato contiene prove e gate PASS; questa nota documenta la correzione senza riscrivere la precedente regressione.
