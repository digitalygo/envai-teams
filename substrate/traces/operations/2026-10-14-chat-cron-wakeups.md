---
status: completed
created_at: 2026-10-14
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
supporting_docs:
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
