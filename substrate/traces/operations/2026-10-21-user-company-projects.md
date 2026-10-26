---
status: completed
created_at: 2026-10-21
updated_at: 2026-10-21
files_edited:
  - apps/control-plane/routes/api.php
  - apps/control-plane/app/Auth/ProjectKeyPrincipal.php
  - apps/control-plane/app/Auth/ApiKeyGuard.php
  - apps/control-plane/app/Services/Tenancy/ProjectContext.php
  - apps/control-plane/app/Services/Tenancy/GlobalAdminLock.php
  - apps/control-plane/app/Services/Cleanup/ContentCutService.php
  - apps/control-plane/app/Services/Cleanup/ContentCleanupService.php
  - apps/control-plane/app/Services/Media/MediaBillingAggregateService.php
  - apps/control-plane/database/migrations/2026_10_20_000007_tighten_project_tenancy.php
  - apps/execution-plane/internal/auth/middleware.go
  - apps/execution-plane/internal/chat/manager.go
  - apps/execution-plane/internal/chat/persist.go
  - apps/execution-plane/internal/usage/durable.go
  - apps/execution-plane/internal/vfsguard/guard.go
  - packages/contracts/openapi.yaml
  - docs/openapi.yaml
  - docs/concepts/tenancy.md
  - docs/self-hosting/tenancy-cutover-runbook.md
  - scripts/scenario-testing/provision-role.php
  - scripts/verification/test-go-pg.sh
  - scripts/verification/harness.test.sh
  - Makefile
  - debug-ui/gateway-fixture.go
  - apps/execution-plane/internal/auth/stream_reauthorization_test.go
  - apps/execution-plane/internal/chat/reauthorization_test.go
  - apps/execution-plane/internal/orchestrator/pgbouncer_fixture_test.go
rationale:
  - Spostare ownership e autorizzazione dalle persone ai progetti delle company.
  - Separare sessioni umane e credenziali di progetto e conservare la key di origine dei consumi.
  - Garantire cancellazione dei contenuti, continuità contabile e verifica concorrente dei confini.
supporting_docs:
  - ../plans/2026-10-19-user-company-projects.md
  - ../research/2026-10-19-user-company-projects.md
  - ../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md
  - ../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md
  - ../../../docs/self-hosting/tenancy-cutover-runbook.md
---

# Utenti, company e progetti

## Summary of changes

Implementata la tenancy `company -> project -> risorse`, con utenti multi-company, ruoli company user/admin e super admin globale. Le API includono registrazione, login, verifica email, reset password, inviti, amministrazione, key di progetto, reporting e cancellazione con cleanup osservabile; nessun nuovo pannello.

Il [piano vivente](../plans/2026-10-19-user-company-projects.md) conserva baseline, approvazioni, correzioni e prove complete. L'attività principale è ENVAS-26; endpoint auth/amministrazione/cleanup/reporting sono associati alle issue ENVAS-41..80 secondo la mappa del piano.

## Technical reasoning

- Le key sono credenziali del progetto, non utenti: nessun privilegio ereditato dal creatore, nessuna revoca automatica alla sua rimozione, nessuna gestione di altre key tramite bearer.
- Le sessioni hanno contesto progetto esplicito e CSRF reale. Un header Authorization presente seleziona esclusivamente il bearer e non eredita la sessione.
- PostgreSQL impone l'accordo tra progetto, key, workspace, chat, team e agenti. Le migration finali rifiutano righe legacy non assegnate senza backfill o cancellazioni implicite.
- Ogni turno e operazione a consumo cattura la propria key. Retry, callback, subagent e recovery mantengono la provenienza originale; dati incompleti non vengono riassegnati.
- Cleanup e writer si coordinano attraverso lock dei parent e advisory lock del workspace. Il contenuto non viene ricreato dopo il taglio; la contabilità rimane e i media rispettano il proprio clock immutabile.
- L'ultimo admin company e l'ultimo super admin globale sono protetti anche da richieste concorrenti.

## Impact assessment

Il worktree è consegnato sul branch `feature/user-company-projects`, baseline `2e388c28db9a2b5ffb87395459e6571cebac833b`, senza commit, push o deploy. `origin/alpha` è avanzato durante il lavoro: integrazione con upstream, CI di pubblicazione e rollout restano attività separate, da coordinare tramite il [runbook](../../../docs/self-hosting/tenancy-cutover-runbook.md).

L'incidente operativo descritto nel piano non è stato nascosto o considerato risolto dai gate: un subagent ha eliminato volumi dello stack locale principale e ampliato permessi di artefatti preesistenti. L'utente è stato informato e ha autorizzato la prosecuzione. Il codice è preservato; il contenuto precedente dei volumi e tutti i modi originali dei figli non sono stati ricostruiti. `apps/execution-plane/tmp` resta a 700 come contenimento. Le successive verifiche hanno usato soltanto l'harness confinato; non è stato ricreato lo stack principale.

Tutte le risorse runtime effimere del task sono state rimosse. `.ai-telemetry/` e `coding-load-test` rimangono non tracciati; il binario è invariato. I reviewer segnalano soltanto advisory non bloccanti, tra cui contention transitoria dei lock; non è stata eseguita una prova di carico di produzione.

## Validation steps

- Leader: suite Laravel completa corretta, 3551 pass e 17574 assertion. Dodici test Redis condizionali eseguiti separatamente sul Redis effimero: 12 pass. Un test di rendering Docker Compose richiede CLI nel container; le stesse asserzioni Redis sono state verificate staticamente sul file versionato.
- Leader: Go con race detector, vet e PostgreSQL/PgBouncer reali con ruolo limitato; prove di grant consentiti e operazioni proibite, incluse classificazioni wiki append-only.
- Leader: smoke wiki canonico con PHP, Go, FFS locale reale e provider scriptato; nessun provider live o Sprite. Database temporanei verificati assenti a fine run.
- Consumer: 158 test debug UI, 23 scenario e cinque bootstrap. Harness: 166 check, inclusi veri run negativi di forwarding env e cleanup.
- Coverage eseguibile delta: PHP 95,17%, ogni Action/Request/Resource almeno 90%; Go 90,70%. Grant finale coperto 1/1; harness Bash almeno 99,61% dei line hit diretti misurati.
- Quality e security PASS per core/schema PHP, async/cleanup PHP, runtime Go, contratti/harness e correzione del grant wiki. I package e gli hash sono registrati nel piano; nessun gate fallito lasciato aperto.
- OpenAPI byte-identiche, protocollo events-v2 congelato invariato, Pint e diff-check passati, documenti lintati e link verificati.
- Delivery manifest finale: 733 percorsi, SHA256 `261b5e63f1777ee866b774c5d4fff86c6b2528f19c28ade2183f636284c6785e`, immutato dopo cleanup. Evidenza non segreta conservata sotto `/home/lorenzo/.cache/envai-company-projects-20261019/` con accesso privato.

## Update 2026-10-21: fixture e lint CI dopo la pubblicazione

### CI change summary

Dopo autorizzazione, la feature è stata pubblicata come `424cbe4`. Control plane e release automation CI sono passati; execution plane CI ha rilevato una fixture debug UI rimasta user-scoped e cinque errori errcheck. L'utente ha approvato la correzione e un nuovo ciclo commit/push/CI. Corrette esclusivamente le quattro fixture/test sopra elencate, senza modifica al comportamento applicativo.

### CI correction rationale

Il contratto Node/Go viene compilato attraverso un overlay separato e non è coperto dal solo `node --test debug-ui/*.test.mjs`. La fixture deve dichiarare sia il progetto dei parent sia la key del turno. I Close ora gestiscono l'errore preservando i defer; le nove pubblicazioni env PgBouncer propagano il primo errore senza proseguire. Due test ermetici provano configurazione e interruzione, senza necessità di database.

### CI correction scope

Nessuna API, migration, guard di produzione, configurazione CI o soglia modificata. Nessun test rimosso, saltato o indebolito. Il branch non è stato integrato con alpha e non è stato distribuito. Il checkpoint è pre-pubblicazione della correzione: i nuovi esiti GitHub vanno verificati sul successivo commit, non dedotti dalle prove locali.

### CI verification evidence

- Leader: Go race su tutti i package e vet PASS, golangci-lint 2.13.2 zero issue, gofmt PASS.
- Leader: gateway overlay con race detector ripetuto cinque volte, tre scenari per run; debug UI 158 test e scenario consumer 23 test passati.
- Leader: due test env separati passati, includendo errore iniettato e stop dei setter successivi.
- Quality PASS sul package di quattro file `2750b484877fb546be449aa48ee3c4667d14bb65c1698384955959bffc7a203e`. Security automatico N/A per delta esclusivamente test-only, senza superfici applicative modificate.
- Coverage di produzione N/A; gli helper sono scaffolding `_test.go` escluso dai profili Go standard. I rami successo/errore sono eseguiti, senza dichiarare una percentuale non misurata.
- Runner Podman dedicato, senza rete e con copia source read-only, rimosso insieme a immagine e cache. Nessun database o stack principale toccato. Evidenza privata conservata in `/home/lorenzo/.cache/envai-tenancy-ci-20261021/`.
