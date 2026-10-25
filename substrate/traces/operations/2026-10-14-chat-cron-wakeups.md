---
status: completed
created_at: 2026-10-14
updated_at: 2026-10-25
files_edited:
  - apps/control-plane/database/migrations/2026_10_13_000001_create_chat_crons_tables.php
  - apps/control-plane/app/Models/ChatCron.php
  - apps/control-plane/app/Models/ChatCronOccurrence.php
  - apps/control-plane/app/Models/ChatCronGuard.php
  - apps/control-plane/app/Actions/v1/ChatCron/ToolChatCronAction.php
  - apps/control-plane/app/Actions/v1/ChatCron/IndexChatCronAction.php
  - apps/control-plane/app/Actions/v1/ChatCron/GetChatCronAction.php
  - apps/control-plane/app/Actions/v1/ChatCron/UpdateChatCronAction.php
  - apps/control-plane/app/Actions/v1/ChatCron/DeleteChatCronAction.php
  - apps/control-plane/app/Actions/v1/ChatCronOccurrence/ResolveChatCronOccurrenceAction.php
  - apps/control-plane/app/Actions/v1/ChatCronOccurrence/AdmitChatCronOccurrenceAction.php
  - apps/control-plane/app/Console/Commands/ScanDueChatCrons.php
  - apps/control-plane/app/Jobs/ChatCron/DeliverChatCronOccurrence.php
  - apps/control-plane/app/Jobs/PruneChatContexts.php
  - apps/control-plane/config/envai.php
  - apps/control-plane/routes/internal.php
  - apps/execution-plane/internal/cron/client.go
  - apps/execution-plane/internal/cron/signature.go
  - apps/execution-plane/internal/orchestrator/cron.go
  - apps/execution-plane/internal/orchestrator/delivery.go
  - apps/execution-plane/internal/chat/delivery.go
  - apps/execution-plane/internal/chat/chat.go
  - apps/execution-plane/internal/chat/manager.go
  - apps/execution-plane/internal/chat/journal.go
  - apps/execution-plane/internal/chat/persist.go
  - apps/execution-plane/internal/chat/restore.go
  - apps/execution-plane/internal/orchestrator/runtime.go
  - apps/execution-plane/internal/orchestrator/lifecycle.go
  - apps/execution-plane/internal/orchestrator/child.go
  - apps/execution-plane/internal/completions/attachment_input_test.go
  - apps/control-plane/bootstrap/app.php
  - apps/control-plane/routes/api.php
  - apps/control-plane/routes/console.php
  - apps/execution-plane/internal/gateway/cron.go
  - packages/contracts/events.json
  - packages/contracts/openapi.yaml
  - packages/contracts/cron-service-signature.json
  - compose.yaml
  - infra/edge/Caddyfile
  - debug-ui/index.html
  - debug-ui/cron-events.test.mjs
  - docs/envai-aaas-cron.md
rationale:
  - Permettere agli agenti abilitati di programmare risvegli finiti, nella chat corrente o in nuove chat del medesimo workspace.
  - Consegnare nel turno corrente senza rinvio e preservare contesto, isolamento e ricevute idempotenti.
  - Affidare scheduler, schema e ledger a Laravel senza ampliare i grant SQL Go.
  - Rendere i messaggi automatici filtrabili mantenendo invariati lifecycle, stream e accounting.
  - Integrare alpha prima della successiva integrazione company/project, preservando journal durevole, contesto ricco e contratti ATP v3.
supporting_docs:
  - substrate/traces/plans/2026-10-25-merge-alpha-into-chat-cron.md
  - substrate/traces/plans/2026-10-13-chat-cron-wakeups.md
  - substrate/traces/research/2026-10-13-chat-cron-requirements-revision.md
  - docs/envai-aaas-cron.md
  - docs/agent-team-protocol.md
  - apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md
  - apps/control-plane/substrate/expectations/orchestration/EXP-one-chat-one-history-many-turns.md
  - ENVAS-34
  - ENVAS-35
  - ENVAS-36
  - ENVAS-37
  - ENVAS-38
  - ENVAS-39
  - ENVAS-40
review_manifest_sha256: 72d92112fd4d9e7228a25ac4301b0082792ea28af8e1bc14bafb9e4e35e8c298
alpha_integration_review_manifest_sha256: 78316d225f0b236937df266934f7422fe30245b04396d9f04d561cf6116948d5
---

# Cron di chat e invio dei messaggi programmati

## Riepilogo delle modifiche

Implementato il tool nativo `cron`, con `create`, `list` e `cancel`, per gli agenti abilitati tramite `tools_enabled` e i rispettivi permessi. Il cron sceglie `same_chat` o `new_chat`: nella chat corrente accetta subito il messaggio nel turno attivo oppure apre un turno; in modalità nuova chat crea una sola destinazione per occorrenza nel workspace e con il team esplicito dell'origine, senza copiare la history.

Sono presenti scheduler Laravel, ledger delle consegne, API manuali di lista/dettaglio/update/delete, guardie DB per contesto e cancellazione, limite `CHAT_CRON_MAX_DURATION_DAYS` con default 30 e il nuovo evento ATP `chat.cron.wakeup`. La debug UI distingue i messaggi automatici e li filtra senza perdere eventi, cursor o risposte normali.

Il [piano di esecuzione](../plans/2026-10-13-chat-cron-wakeups.md) conserva baseline, variazione approvata e prove dettagliate. I percorsi nel frontmatter indicano le superfici principali; il manifest completo della revisione comprende 146 file, inclusi test, request, servizi e documentazione.

## Motivazione tecnica

Il control plane possiede migration e tre tabelle: `chat_crons`, `chat_cron_occurrences` e `chat_cron_guards`. I prompt di configurazione e gli snapshot immutabili sono un'eccezione di contenuto esplicitamente documentata; prompt e argomenti non entrano in trace, completions o log. I processi comunicano tramite HTTP interno firmato HMAC con segreto dedicato, audience, method, path, body, timestamp e nonce, senza conservare bearer utente e senza nuovi grant Go.

Il termine `until` e l'orizzonte massimo fermano nuove date, non le consegne già pendenti. Ogni occorrenza ha un tentativo iniziale più tre retry, poi fallisce definitivamente; gli scatti successivi del cron sono indipendenti. PATCH mantiene l'ancora temporale e i contatori, cambia solo gli scatti futuri e non riscrive i pending; DELETE impedisce nuove ammissioni senza cancellare il turno già in corso.

L'inbox Go è tipizzata, bounded e coordinata con la finalizzazione. Una chiamata al modello già in volo non viene riscritta: gli input accettati sono consumati alla successiva iterazione nello stesso turno. La compaction preserva il tail di messaggi arrivati mentre il compact era in volo. I subagent possono usare il tool solo se abilitati e concessi dall'intersezione dei permessi parent/child.

Sono stati riusati scaffolding action-first, factory e guardie Laravel, Makefile, provider fake, lifecycle Go, schema ATP e harness Node. Non è stata aggiunta alcuna dipendenza. L'inbox concorrente è stata confrontata in due worktree isolati; il candidato backend-b è stato verificato e integrato con il solo commit locale di race `384970a`. Worktree e branch temporanei sono stati rimossi dopo il merge.

## Impatto

Il delta è additivo per ATP v2: 30 eventi dichiarati, 19 emessi, feature cron e `source` opzionale su `turn.started`. Un'iniezione non produce un secondo start e conserva il turno corrente. I messaggi umani durante un turno attivo mantengono il loro 409. Le route interne sono escluse dal routing edge e richiedono autenticazione anche se chiamate direttamente.

Codice sul topic branch `feature/chat-cron-scheduling-20261013`, nessun push o deploy. La migration applicativa risulta ancora Pending; nessuna migration su `laravel` o produzione, chiave di servizio generata o agente abilitato automaticamente. Lo scanner resta no-op prima della migration o della configurazione della chiave; uno schema parziale blocca scanner e pruning.

Per attivare, seguire la [guida cron](../../../docs/envai-aaas-cron.md): migration Laravel, `ENVAI_CRON_SERVICE_SECRET` condiviso dai processi, scheduler/worker operativi e tool abilitato sugli agenti. Le impostazioni non segrete, compresa la durata in giorni, vivono nella configurazione versionata o nell'ambiente del deployment; il dotenv resta riservato ai segreti.

Restano espliciti i limiti: un gateway residente, replay SSE in RAM e nessuna garanzia exactly-once del modello dopo un crash. Un'ammissione non confermata si chiude con metadata senza replay del provider. Il list nativo non è paginato e una collezione molto grande può eccedere il response cap; le API manuali restano disponibili. Nessun budget monetario per chat è stato introdotto.

## Verifica

Il leader ha ispezionato sorgenti, diff e artefatti e ha eseguito indipendentemente i check:

- `make test`: 27 package Go, 2748 test Laravel con 9681 assertion e 13 skip preesistenti, 121 test UI senza skip.
- Full Go `-race -count=1`, vet e build: PASS. golangci-lint 2.13.2, stessa versione CI: zero issue.
- Pint su tutti gli 84 file PHP del delta: PASS. Compose config quiet: PASS.
- Coverage delta: Go 988/1084 statement, 91,14%; PHP core/API 1542/1629 righe, 94,66%, tutte le nuove action/request/resource sopra il 90%; migration 98/98; UI 53/53 righe, 100%. Documentazione/configurazione/schemi: N/A perché non eseguibili, con verifiche strutturali e applicative. Eseguite tutte le cinque nuove assertion edge.
- `make test-edge` tramite adapter temporaneo Podman: 93 assertion PASS, incluse le route interne a 404. Isolamento bridge, nonroot, read-only, capabilities, tmpfs e healthcheck preservati; mapping statico dei medesimi hostname per l'assenza locale di aardvark-dns, senza coinvolgere i servizi Docker preesistenti.
- 37 esempi documentali di eventi validati contro JSON Schema completo con `date-time` format assertions, zero errori.
- Browser Chrome reale con soli eventi fake: due righe automatiche distinte, nessuna bolla umana cron, risposta attiva preservata, duplicate rifiutate e prompt ostile reso come testo. Filtro 2 -> 0 -> 2 senza cambiare stato/cursor. Tab chiuse e server UI temporaneo fermato.
- Quality judgment `quality-gate-a`: PASS. Security `security-review-specialist-a`, strict read-only: PASS, nessun blocker. Package finale `/tmp/envai-cron-review-final-r1`, manifest SHA-256 `72d92112fd4d9e7228a25ac4301b0082792ea28af8e1bc14bafb9e4e35e8c298`, hash verificati senza drift.

I test Laravel usano container one-off con `--rm --no-deps` e database di test; Go usa l'adapter Make temporaneo sul toolchain host 1.27.1. Nessuna chiamata a provider reali o costo esterno. Il warning del cache vendor Pest non scrivibile è non bloccante e non ha impedito i report clover. Non ci sono nuovi skip o test indeboliti.

I report sono in `/tmp/envai-cron-final-*.log`, con coverage e package congelati richiamati nel piano. Le tre ricerche preesistenti mantengono gli hash iniziali; telemetria e file utente estranei sono preservati. Nessun server, container, rete, volume o immagine di test resta attivo.

## Aggiornamento 2026-10-25: alpha integrata prima del porting company/project

### Riepilogo e confini

Le sezioni precedenti restano evidenza della consegna originale del 14 ottobre, basata su ATP v2. Su richiesta esplicita dell'utente è stata pubblicata la valutazione della PR sulla branch feature/user-company-projects, commit 2bc9ae66ae77860d8cb9dec4c7fb1cd8c139602b. Il successivo lavoro è stato svolto su feature/chat-cron-scheduling in un worktree dedicato, senza cambiare il checkout montato dalla demo.

Il merge locale di alpha è 62a959fc065676082ad5900b1f1e1158ea414bf6: primo parent a2076c991f6acd0c4e86455da048db5b330eafb7, secondo parent 0627a43ce4502b23ce4b00afb12ef8f6ec742a2c. Alpha è ora un antenato della branch cron. I 21 conflitti sono risolti. Il [piano di integrazione alpha](../plans/2026-10-25-merge-alpha-into-chat-cron.md) conserva decisioni, failure, correzioni e prove indipendenti.

Questa è soltanto la prima integrazione richiesta. Il merge di feature/user-company-projects, il modello company/project e le decisioni sulla chiave pagante dei job futuri restano separati. Entrambi i parent di questa fase usano ancora l'identità legacy per utente: il risultato non è dichiarato pronto per un rilascio company/project. La branch cron non è stata pubblicata in questa fase.

### Motivazione tecnica e impatto

Il percorso comune di avvio gestisce messaggi ordinari, input preparati e risvegli cron senza rigenerare l'identificatore ammesso dell'occorrenza. Tutti conservano admission e snapshot durevoli, claim, preparazione e recupero del terminale PostgreSQL. La coda sintetica mantiene un turno attivo, 409 per messaggi pubblici durante il lavoro, eventi cron distinti e chiusura delle attese anche nel recovery.

Clonazione, serializzazione, fork, restore e compaction conservano insieme riferimenti ai file nativi e tool call. Gli aggiornamenti del contesto sono legati al turno di origine e non possono sovrascrivere un turno successivo. Restano i prompt pendenti durante la compaction e il contesto di lavoro completo, senza perdere gli eventi o duplicare la risposta finale.

ATP v3 e i costi sconosciuti null di alpha convivono con chat.cron.wakeup e source opzionale. Le API pubbliche non possono impostare source cron; le chiamate native non autorizzate dei figli restano permission_denied, senza fallback client o server. Routing PHP, scheduler dichiarati, configurazione allegati/wiki e cron sono uniti; l'edge continua a bloccare /internal prima del fallback. I 47 file migration sono identici a uno dei parent, senza nuova DDL manuale o grant Go. Il contratto storico events-v2.json rimane identico ad alpha e le copie OpenAPI sono byte-identiche.

Nessuna migration, seed, riavvio, rebuild, attivazione scheduler, operazione su chiavi o richiesta a pagamento ha interessato la demo. Il checkout originale è ancora feature/user-company-projects, con la telemetria e il binario locale esclusi dai commit. Gli otto container richiesti restano healthy con le stesse identità. Il worktree cron è conservato come checkout di lavoro per la seconda integrazione, non come risorsa temporanea di test.

### Verifiche indipendenti e limiti

- Go completo con race detector, coverage, vet e build: PASS sullo snapshot finale. Cinque suite PostgreSQL reali, serializzate dopo Pest: 160 PASS, zero skip e failure. Coverage del delta in ingresso rispetto al parent cron: 4278/4687 statement, 91,27%, unione dei profili per massimo hit del blocco canonico.
- PHP completo su PostgreSQL testing isolato: 3241 PASS, 13 skip condizionali preesistenti e una failure temporale in MediaObjectReclaimerTest fuori delta. Test e implementazione media hanno blob identici in entrambi i parent e nel merge; la suite media invariata passa al rerun isolato, 13 test e 47 assertion. Nessuna correzione o attenuazione di quel test è stata introdotta e il full run non è descritto come interamente verde.
- Dopo il solo riordino import PHP: 99 test contratto/endpoint cron PASS, 762 assertion, Pint su 846 file PASS. Coverage primaria PHP: 4129/4490 righe eseguibili, 91,96%; tutti i 42 file endpoint interessati sono almeno al 91,67%. Le migration sono comprese nel denominatore.
- Debug UI: 170 test PASS; client scenario: 23 PASS. Il contratto HTTP reale gateway/proxy Node passa con race detector nei tre scenari sintetici unknown, known-zero e cancel. V8 convertito mediante il toolchain AST/Istanbul già in cache: 407/422 righe JS eseguibili aggiunte o modificate, 96,45%; script della UI e client di esempio al 100%. Il launcher non eseguito resta nel denominatore.
- Helper CI Python: 270 test PASS; nuovo provisioning media 251/266 righe, 94,36%, solo mock e nessuna installazione pacchetti host. Edge canonico: 99 assertion PASS. JSON, riferimenti schema, mirror OpenAPI, Markdown, link relativi e diff check: PASS. Il binario golangci-lint non è disponibile localmente e non viene dichiarata una nuova esecuzione; resta evidenza storica, distinta dai check di questa integrazione.
- Quality-gate-b PASS e security-review-specialist-b PASS, entrambi strict read-only e response-only, sul tree 654672f16cc1be82f6312d9e921b9b5c341e3bb8 e sul manifest di 514 file non-trace 78316d225f0b236937df266934f7422fe30245b04396d9f04d561cf6116948d5. Un refuso del tree nel primo report security è stato corretto con nuova verifica di oggetto, foglie dell'indice e hash; nessun sorgente è cambiato.

Tutti i fallimenti intermedi e le correzioni sono nel piano: bootstrap del test harness, formati reali del comando migration status, regressioni di permessi/fixture e due fixture SQL importate prive di timestamp e stato ready validi. Nessun test è stato eliminato o saltato per rendere verde il delta. Le evidenze e gli snapshot pubblici congelati restano in `/home/lorenzo/.cache/envai-cron-alpha-merge-20261025/`; container, rete, volume database e archivio sorgenti temporanei sono rimossi. La demo utente resta attiva. L'unica CI rossa sulla branch sorgente è il precedente problema di formattazione di tre spec Console, fuori dal delta documentale pubblicato.
