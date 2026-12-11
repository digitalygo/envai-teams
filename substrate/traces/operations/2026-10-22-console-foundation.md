---
status: completed
created_at: 2026-10-22
updated_at: 2026-10-22
files_edited:
  - apps/console/package.json
  - apps/console/bun.lock
  - apps/console/next.config.ts
  - apps/console/src/lib/auth/service.ts
  - apps/console/src/lib/auth/hooks.ts
  - apps/console/src/components/login/login-form.tsx
  - apps/console/src/components/dashboard/dashboard-gate.tsx
  - apps/console/src/app/globals.css
  - apps/console/tests/auth-session-transitions.test.tsx
  - apps/console/e2e/login.spec.ts
  - Dockerfile.console
  - compose.yaml
  - Makefile
  - scripts/verification/test-console-make.sh
  - infra/edge/Caddyfile
  - infra/edge/edge-integration-test.sh
  - .github/workflows/console-ci.yml
  - .github/workflows/release.yml
  - .github/scripts/tests/test_workflow_hardening.py
  - docs/contributing/console.md
rationale:
  - Offrire una console open source nel monorepo senza duplicare autenticazione o logica server.
  - Dimostrare login e dashboard con le sessioni Laravel reali.
  - Rendere build e verifica riproducibili anche senza dipendenze locali preinstallate.
supporting_docs:
  - ../plans/2026-10-21-console-foundation.md
  - ../../../docs/contributing/console.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
---

# Console account Next.js

## Summary of changes

Creata `apps/console` con login, dashboard dell'utente autenticato e logout. Il browser usa le API di sessione Laravel esistenti; Next.js esporta soltanto file statici, serviti sotto `/console/` da un container distinto. Nessun endpoint, schema o sistema di autenticazione aggiunto.

La [guida console](../../../docs/contributing/console.md) descrive i comandi root Makefile, il flusso same-origin, i limiti della preview dev e la compilazione dell'immagine. Il [piano](../plans/2026-10-21-console-foundation.md) conserva checkpoint, correzioni, package di review e prove dettagliate.

## Technical reasoning

- La sessione e il CSRF rimangono di Laravel. Il client non usa bearer, NextAuth, database, cookie costruiti manualmente o storage persistente delle credenziali.
- `/auth/me` è la fonte della dashboard; cache precedente, errori 401 e cambio account non devono mostrare un'identità obsoleta. Il browser rivalida dopo mount e focus, e cancella le query nelle transizioni auth.
- Edge inoltra soltanto il prefisso console e mantiene invariati API, admin e streaming. Le risposte auth sono no-store e i log rimuovono entrambi gli header CSRF, senza alterare ciò che arriva a Laravel.
- Il tooling ha cache Bun separata dai sorgenti e 4 GB di memoria; il server statico resta non privilegiato, read-only e limitato a 256 MB. Nessun runtime Node in produzione.
- La CI console si aggiunge ai gate esistenti senza cambiare il motore release o pubblicare automaticamente una nuova immagine.

## Impact assessment

Scope limitato alla base account: niente signup, reset password, CRUD company/progetti o operazioni a consumo nella UI. Il flag super admin è mostrato come dato del profilo, non convertito in un ruolo company o usato come autorizzazione client.

Implementazione non committata su `feature/user-company-projects`, baseline `5ae12ad`. Nessun push, merge, deploy o nuovo run GitHub. Il login reale richiede il medesimo origin dell'edge; la porta autonoma di `console-dev` è una preview senza API.

Rimosse tutte le risorse temporanee registrate del task, comprese database smoke, immagini derivate e cache. Gli artefatti utente precedenti sono invariati; log, manifest e coverage rimangono in evidenza privata.

## Validation steps

- Leader: 110 unit test, 25 test browser, lint, formatcheck, typecheck, build e immagine completa di produzione PASS. Coverage linee 99,6%, funzioni 100%, rami 97,53%.
- Browser reale PHP/PostgreSQL/Caddy: credenziali errate, login corretto, identità reale, reload, logout e accesso protetto da guest verificati su desktop e mobile.
- Doppia prova da workspace, dipendenze e cache vuoti sulla configurazione Compose root, senza reset di dati applicativi. Install/build e suite edge completa PASS.
- Regression Make/harness, 249 test Python del motore CI e actionlint sulle nuove integrazioni PASS. Nessun test rimosso, saltato o indebolito.
- Quality frontend e integrazione PASS; security focalizzata sull'auth/cache/edge PASS. Overlay successivo dei default build verificato e accettato separatamente.
- Manifest finale di 73 file: `ae7d3c32ca187f1bcf17922cfda6db315977c9bed0f1ceed98fd6912c511c286`, immutato dopo cleanup. Evidenza privata: `/home/lorenzo/.cache/envai-console-foundation-20261021/verification/`.

## Update 2026-10-22: demo lasciata attiva per la prova dell'utente

### Demo avviata

Dopo la consegna, l'utente chiede esplicitamente di poter provare. Avviato e lasciato attivo un nuovo progetto locale isolato, `envai-console-demo-20261022`, con console, edge, Laravel e PostgreSQL. URL: [login della demo locale](http://localhost:8111/console/login/). Il `DemoFixtureSeeder` esistente ha creato l'account locale; nessuna password o chiave viene aggiunta a questa traccia.

### Isolamento e dati

Nuovo database `console_demo`, utente PostgreSQL e volume dedicati. Applicate soltanto migration Laravel incrementali dopo verifica dello schema vuoto, `DB_URL` assente e nessuna config cache; seed esplicito con `APP_ENV=local`. Nessun reset, SQL di seed, modifica del root `.env` o utilizzo del database applicativo. Solo l'edge espone `127.0.0.1:8111`; il database non espone porte host. Le definizioni e i segreti generati sono in una directory privata dedicata, rispettivamente con permessi 700 e 600.

La richiesta di prova autorizza a mantenere questi quattro servizi attivi: non si applica il cleanup automatico effettuato al termine dell'implementazione precedente. Il backend Go e i provider non sono avviati. Nessun nuovo file applicativo, commit, push o deploy di produzione.

### Verifica della demo

Il leader ha eseguito nuovamente `demo-verify` tramite root Make e wrapper privati: quattro servizi healthy, pagina e asset 200, CSRF 200, login errato 401, login valido e identità 200, logout 204, identità dopo logout 401. Verificati rotazione cookie e assenza di APP_KEY, password DB e password demo nei log. Browser reale su localhost: login, dashboard con nome/email reali e logout corretti.

Quality operativo `PASS` su otto definizioni private, hash `b571931b159e27369d2bb06d226c99e817897c0eae256598a5e878fbb076a8d3`. Nessun delta di codice applicativo: test di produzione e coverage aggiuntiva N/A; il manifest dei 73 file della console è invariato. Evidenza in `/home/lorenzo/.cache/envai-console-demo-20261022/logs/leader-demo-verify.log`.

### Arresto e ripresa

Dalla root del repository, questo comando ferma soltanto la demo e mantiene i suoi dati:

```bash
H=/home/lorenzo/.cache/envai-console-demo-20261022
make -f Makefile -f "$H/verification.mk" COMPOSE="$H/compose" DC="$H/compose-exec" demo-stop
```

Per riavviarla usare gli stessi parametri con `demo-start`, senza rieseguire migration o seed. `demo-initialize` rifiuta uno schema già popolato e non è il comando di riavvio.

## Update 2026-10-22: accesso tramite VPN

Su richiesta esplicita dell'utente, la demo è ora raggiungibile dal [login tramite NetBird](http://100.115.67.57:8111/console/login/). NetBird risulta connesso e l'indirizzo appartiene all'interfaccia `wt0`. Restano soltanto due bind: `127.0.0.1:8111` e `100.115.67.57:8111`, senza wildcard, IPv6 pubblico o mapping sull'indirizzo pubblico. Il precedente URL loopback rimane valido; non è più l'unico accesso alla demo.

Modificate solo le definizioni private della demo: bind edge, APP_URL e prove sui due origin. Riavviati soltanto edge e control plane; identità del container PostgreSQL, volume, account e container statico invariati. Nessuna migration, seed, modifica firewall/ACL NetBird o codice applicativo. Il leader ha rieseguito cookie/CSRF/login/logout su VPN e loopback, verificato dashboard reale nel browser e tentato senza successo la connessione alla porta 8111 tramite IPv4 pubblico. Non è stata eseguita una prova da un secondo peer VPN.

Quality e security focalizzate `PASS` sul package privato di otto definizioni `df002c943eb8700b271f26cac7139ef0dec0c95bb825dda3c596cd9b4902d11e`. Nessun delta applicativo: coverage di produzione aggiuntiva N/A; verifica operativa in `logs/leader-vpn-verify.log` sotto la directory privata della demo. La demo resta accesa per la prova richiesta. Gli altri peer autorizzati dalle policy NetBird esistenti possono raggiungerla; l'HTTP è per questa demo sul tunnel VPN, non una configurazione TLS di produzione.
