# Cron di chat e risvegli programmati

> documento cron, v1.1, allineato al protocollo ATP v3 canonico
> complementare a `envai-aaas-orchestrazione.md` e a `agent-team-protocol.md`

Le chat Envai partono da un messaggio utente su `POST /api/v1/atp/v3/chats/{chat_id}/messages` con l'header `X-Envai-Contract-Version: 3`, il percorso canonico del protocollo ATP v3. I percorsi `/v1/*` legacy sono rifiutati con `404` senza alias e le mutazioni non versionate su `/api/v1/chats/{chat_id}/*` falliscono con `426`. Il cron di chat aggiunge un secondo modo di aprire un turno: una schedulazione durevole, finita e opzionale per agente, creata dal tool nativo `cron` e consegnata dal control plane Laravel al gateway Go. Lo stream non passa mai da php.

Il control plane possiede migration, CRUD, ledger delle occorrenze e snapshot di prompt e impostazioni. Il gateway Go espone il tool nativo, l'endpoint interno di consegna e l'evento `chat.cron.wakeup`. Il gateway non riceve grant SQL nuovi: la sua lettura di `workspaces`, `chats`, `teams` e `agent_definitions` resta quella già esistente con ruolo limitato.

## 1. Modello della schedulazione

Una schedulazione (`chat_crons`) porta sempre una ricorrenza e almeno un limite di terminazione:

- `interval_minutes`: intervallo a passo fisso in minuti, intero `>= 1`, in UTC.
- `daily_at` + `timezone`: ora locale `HH:MM` in un timezone IANA, con transizioni DST gestite sul muro locale.
- `start_at` opzionale: primo slot, ISO 8601 con offset, non antecedente alla creazione.
- `repeat_count` (intero `>= 1`) e/o `until` (ISO 8601 futuro). Serve almeno uno dei due; se entrambi sono presenti vince il limite raggiunto prima.
- `prompt`: testo non vuoto, massimo 16000 caratteri, consegnato a ogni occorrenza.
- `target_mode`: `same_chat` o `new_chat`, default `same_chat`.

`interval_minutes` e `daily_at` si escludono a vicenda. Le schedulazioni sono finite: l'orizzonte è `created_at + CHAT_CRON_MAX_DURATION_DAYS` (intero positivo, default 30) e `max_until` è ancorato alla creazione. Un update non può rinnovare l'orizzonte. `until` ferma le nuove date; non revoca le consegne già pendenti, che possono drenare oltre `until` e oltre l'orizzonte con lo stesso budget di retry.

`repeat_count` conta i risvegli distinti materializzati, comprese le consegne fallite; non conta i tick dello scheduler, i retry di consegna o i successi del provider. Il timing è fixed-rate dall'origine, i tick al minuto e le code implicano che la consegna non sia in tempo reale. Il valore `cron` non viene mai interpretato come codice OS: non esistono cron infiniti, espressioni cron unix raw o esecuzione di comandi.

## 2. Tool nativo cron

Il tool è di kind `server`, nome `cron`, e viene esposto a un agente solo quando la sua `agent_definition.tools_enabled` contiene un oggetto `{ "name": "cron" }`. Il nome è riservato: non è un `user_tool`, non compare nel registro client (`POST /api/v1/tools` lo rifiuta) e una registrazione legacy con lo stesso nome viene filtrata in esposizione e dispatch.

Argomenti accettati, da `apps/execution-plane/internal/orchestrator/cron.go`:

| `action` | Campi ammessi |
| --- | --- |
| `create` | `action`, `prompt`, `target_mode`, `interval_minutes`, `daily_at`, `timezone`, `start_at`, `repeat_count`, `until` |
| `list` | `action` |
| `cancel` | `action`, `cron_id` |

`additionalProperties` è `false`. In `create` il prompt è obbligatorio e non blank; `daily_at` richiede `timezone` valido e `interval_minutes` non lo ammette; `cron_id` in `cancel` deve rispettare `^cron_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$`. In `list` non ci sono filtri: vengono restituite le schedulazioni non cancellate della chat di origine.

`user_id`, `workspace_id`, `origin_chat_id`, `agent_id`, `turn_id` e `call_id` non sono argomenti del modello: il runtime li deriva dall'esecuzione autenticata. Il control plane ricontrolla che l'agente appartenga al team della chat e che il tool sia abilitato; in caso contrario risponde `403 cron_scope_denied`.

Risultato del tool: `list` restituisce una collezione di risorse cron, `create` e `cancel` una singola risorsa. Un `create` ripetuto con la stessa terna `(origin_chat_id, turn_id, call_id)` è idempotente: se il payload coincide ritorna la schedulazione esistente, altrimenti `409 cron_call_conflict`. Un errore locale produce `invalid_args`, `permission_denied` o `configuration_error`; un errore remoto conserva il codice del control plane (`cron_scope_denied`, `cron_not_found`, `cron_not_active`, `cron_schedule_invalid`, `cron_service_unavailable`) oppure `cron_service_error`.

Il tool funziona a frontend disconnesso, come gli altri tool server. I client tool restano invariati: richiedono un client che risponda entro il timeout, altrimenti scadono.

## 3. Permessi derivati

L'esposizione è per definizione agente, non globale: un agente senza `cron` in `tools_enabled` non vede il tool e non può dispatcharlo. La chiave `permissions["cron"]` è un deny esplicito: se vale `false`, il tool resta negato anche con `tools_enabled` valorizzato; se è assente, il solo `tools_enabled` abilita.

Per i subagent vale la derivazione standard (`DeriveSubagentPermission` in Go): il set del figlio è l'intersezione tra il set del parent e quello del figlio, con i deny obbligatori esistenti. Un cron abilitato nel figlio ma assente nel parent non viene concesso, e un deny esplicito su una delle due parti vince. In assenza di permessi espliciti il subagent `explore` mantiene il set readonly e riceve `cron` solo se la sua definizione lo abilita. Un subagent non riceve mai grant SQL dal tool.

## 4. Consegna e turni

Ogni occorrenza accettata è un messaggio distinto: più cron distinti nella stessa chat non si accorpano. Se le scadenze coincidono, con `same_chat` il primo risveglio apre il turno e gli altri entrano nello stesso turno; con `new_chat` ogni occorrenza ha la sua chat e può girare in parallelo.

- `same_chat`: la consegna va nella chat di origine. Se il turno è attivo l'occorrenza viene accettata subito, l'evento `chat.cron.wakeup` entra nel turno in corso e il prompt è consumato dall'orchestratore alla successiva iterazione sicura del loop. Se il turno non è attivo si apre un nuovo turno con il prompt come input.
- `new_chat`: ogni occorrenza crea una chat nuova nello stesso workspace, con il team ereditato esplicitamente dalla chat di origine e history vuota. La destinazione è creata una sola volta per occorrenza ed è stabile: non è un fork, non copia la history e non eredita il titolo. Se una consegna ripetuta della stessa occorrenza arriva dopo che la destinazione esiste, viene riusata.

Il percorso pubblico dei messaggi resta invariato. Un messaggio umano durante un turno attivo risponde ancora `409 turn_in_progress`; il risveglio cron è l'unico ingresso alternativo e non è indirizzabile tramite `POST /api/v1/atp/v3/chats/{chat_id}/messages`, né tramite altri endpoint pubblici e non esiste un endpoint pubblico di creazione. Un `DELETE` sulla schedulazione mette una fence alle occorrenze non ancora ammesse, ma non cancella un turno già ammesso: per quello resta l'API cancel esistente.

## 5. Eventi

Il risveglio è osservabile con l'evento `chat.cron.wakeup`, emesso una volta per occorrenza accettata. L'envelope ha `agent: null`, `seq` positivo, `chat_id` e `turn_id` reali della destinazione e `data` con esattamente questi campi:

- `cron_id`, `occurrence_id`: identificatori della schedulazione e dell'occorrenza.
- `scheduled_at`, `delivered_at`: istanti ISO 8601 UTC, rispettivamente scadenza e consegna.
- `prompt`: testo consegnato, non vuoto.
- `target_mode`: `same_chat` o `new_chat`.
- `dispatch_mode`: `turn_started` se il risveglio ha aperto un nuovo turno, `turn_injected` se è entrato in un turno attivo.

Esempio di risveglio che apre un turno:

```json
{
  "v": 3,
  "id": "evt_01j5abcdefghjkmnpqrstvwxy1",
  "seq": 43,
  "ts": "2026-10-14T09:30:01Z",
  "chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
  "agent": null,
  "type": "chat.cron.wakeup",
  "data": {
    "cron_id": "cron_01j5abcdefghjkmnpqrstvwxyz",
    "occurrence_id": "occ_01j5abcdefghjkmnpqrstvwxyz",
    "scheduled_at": "2026-10-14T09:30:00Z",
    "delivered_at": "2026-10-14T09:30:01Z",
    "prompt": "Riassumi le novità della wiki di oggi.",
    "target_mode": "same_chat",
    "dispatch_mode": "turn_started"
  }
}
```

Il turno nuovo emette `turn.started` con il prompt cron come `input` e con `source: "cron"`:

```json
{
  "turn_id": "cmpl_01j5abcdefghjkmnpqrstvwxyz",
  "input": "Riassumi le novità della wiki di oggi.",
  "source": "cron"
}
```

`source` è opzionale e ammette `user` o `cron`: presente solo quando un risveglio apre il turno, assente significa messaggio umano. L'API pubblica dei messaggi non può impostarlo. Un risveglio iniettato non emette un secondo `turn.started`: il turno attivo conserva il proprio `input` e il proprio `source`. `turn.completed`, `turn.cancelled` e `turn.failed` seguono le regole normali, con usage e costo del turno; le risposte dell'orchestratore restano risposte normali sullo stream.

`chat.cron.wakeup` e il campo `source` sono superficie additiva e opzionale del contratto ATP v3: un client che non li conosce li ignora. L'`input` e il `source` di un turno già attivo non vengono mai riscritti dal risveglio iniettato. Il costo provider di un turno cron segue la regola ATP v3: se è sconosciuto resta `null` con `usage_cost` pendente, senza `billing` e senza default a `0`.

Per la UI il filtro riguarda solo il messaggio automatico: un `turn.started` con `source: cron` non deve produrre una bolla utente umana e `chat.cron.wakeup` è la riga filtrabile dell'automatismo. Gli eventi `agent.*` e `turn.*` di lifecycle non cambiano forma.

## 6. API manuali

Il control plane espone la gestione manuale, workspace-scoped e riservata al proprietario. L'attore è l'utente autenticato con sessione web o bearer api key; workspace e proprietà sono scope della richiesta e i corpi non possono impostarli.

| Metodo | Path | Effetto |
| --- | --- | --- |
| GET | `/api/v1/workspaces/{workspace_id}/crons` | lista delle schedulazioni non cancellate |
| GET | `/api/v1/workspaces/{workspace_id}/crons/{cron_id}` | dettaglio di una schedulazione |
| PATCH | `/api/v1/workspaces/{workspace_id}/crons/{cron_id}` | aggiorna prompt e pianificazione futura |
| DELETE | `/api/v1/workspaces/{workspace_id}/crons/{cron_id}` | cancella la schedulazione, risponde `204` |

La lista accetta i filtri opzionali `origin_chat_id` e `status` (`active` o `completed`), è ordinata per `created_at` e `id` e nasconde le schedulazioni cancellate. La lettura di dettaglio, l'update e la delete di una schedulazione cancellata rispondono `404`, come un id di un altro workspace o di un altro utente.

Esempio di lista:

```bash
curl "https://api.example.test/api/v1/workspaces/wsp_01j5abcdefghjkmnpqrstvwxyz/crons?origin_chat_id=cht_01j5abcdefghjkmnpqrstvwxyz&status=active" \
  -H "Authorization: Bearer <api-key>"
```

```json
{
  "data": [
    {
      "id": "cron_01j5abcdefghjkmnpqrstvwxyz",
      "workspace_id": "wsp_01j5abcdefghjkmnpqrstvwxyz",
      "origin_chat_id": "cht_01j5abcdefghjkmnpqrstvwxyz",
      "team_id": "team_01j5abcdefghjkmnpqrstvwxyz",
      "target_mode": "same_chat",
      "prompt": "Riassumi le novità della wiki di oggi.",
      "interval_minutes": 1440,
      "daily_at": null,
      "timezone": null,
      "start_at": null,
      "repeat_count": 7,
      "until": null,
      "status": "active",
      "scheduled_count": 2,
      "delivery_count": 1,
      "next_due_at": "2026-10-15T09:30:00+00:00",
      "max_until": "2026-11-12T09:30:00+00:00",
      "created_at": "2026-10-13T09:30:00+00:00",
      "updated_at": "2026-10-14T09:30:02+00:00"
    }
  ]
}
```

Esempio di update:

```bash
curl -X PATCH "https://api.example.test/api/v1/workspaces/wsp_01j5abcdefghjkmnpqrstvwxyz/crons/cron_01j5abcdefghjkmnpqrstvwxyz" \
  -H "Authorization: Bearer <api-key>" \
  -H "Content-Type: application/json" \
  -d '{"prompt":"Riassumi le novità della settimana.","repeat_count":8}'
```

L'update è solo per schedulazioni `active`; altrimenti risponde `409 cron_not_active`. Gli attributi aggiornabili sono `target_mode`, `prompt`, `interval_minutes`, `daily_at`, `timezone`, `start_at`, `repeat_count` e `until`. `workspace_id`, `user_id`, `origin_chat_id`, `team_id`, `mode`, `status`, `scheduled_count`, `delivery_count`, `next_due_at`, `max_until`, `created_at`, `updated_at`, `turn_id` e `call_id` sono proibiti e un payload che li contiene risponde `422`. L'orizzonte `max_until` resta immutato e uno schedule che lo supera è rifiutato; `repeat_count` non può scendere sotto `scheduled_count`; `until` deve restare nel futuro. Le occorrenze già materializzate mantengono il loro snapshot immutabile di prompt e impostazioni e seguono la vecchia pianificazione; le sole occorrenze future adottano le nuove impostazioni. Se un update esaurisce lo schedule, la schedulazione passa a `completed` e il prompt viene azzerato. Le guardie dell'origine restano finché esistono consegne pendenti rilevanti.

Esempio di delete:

```bash
curl -X DELETE "https://api.example.test/api/v1/workspaces/wsp_01j5abcdefghjkmnpqrstvwxyz/crons/cron_01j5abcdefghjkmnpqrstvwxyz" \
  -H "Authorization: Bearer <api-key>"
```

La delete cancella la schedulazione, annulla le occorrenze `pending` e `dispatching` non ancora ammesse e azzera il prompt. Rilascia solo le guardie che non proteggono più consegne pendenti rilevanti. Le occorrenze non ancora ammesse non partono più. Le occorrenze già ammesse restano quelle del turno in corso e non vengono toccate.

## 7. Persistenza, guardie e retention

Lo schema è creato solo da migration Laravel; il gateway Go non esegue DDL e non riceve grant nuovi. Tre tabelle reggono il cron:

- `chat_crons`: schedulazione, prompt corrente, stato `active|completed|cancelled`, contatori e `next_due_at`. Un trigger DB rende immutabili `created_at`, `max_until`, `user_id`, `workspace_id`, `origin_chat_id` e `team_id`, e vieta la decrescita dei contatori. La unique `(origin_chat_id, turn_id, call_id)` rende idempotente il create per tool call.
- `chat_cron_occurrences`: ledger di consegna, uno per slot, con unique `(cron_id, scheduled_at)`, status `pending|dispatching|admitted|delivered|failed|cancelled`, lease e `retry_at`, `destination_chat_id`, `turn_id`, `dispatch_mode`, `last_error_code` e lo snapshot di prompt e impostazioni. Un trigger DB fissa cron, scadenza e snapshot; `destination_chat_id`, `turn_id` e `dispatch_mode` non cambiano una volta valorizzati; il prompt può essere azzerato solo su un'occorrenza terminale.
- `chat_cron_guards`: guardie di protezione per chat. La chat di origine è protetta finché la schedulazione è attiva o esiste un'occorrenza non terminale; una destinazione `new_chat` è protetta finché esiste un'occorrenza non terminale che la targetta. Le FK sono `RESTRICT`: la cancellazione di una chat protetta fallisce a livello DB, quindi la guardia protegge anche i cascade di chat, workspace, team e utente. Nessun endpoint di delete chat o workspace è aggiunto per il cron.

Il job `PruneChatContexts` esclude dalla retention i contesti con una guardia, con una schedulazione attiva come origine o con un'occorrenza non terminale come destinazione o origine. `PruneChatEvents` non è modificato: il trace eventi resta metadata only.

Il testo del prompt di un'occorrenza viene eliminato quando diventa `delivered`, `failed` o `cancelled`. Il ledger terminale e le impostazioni residue vengono eliminati dal cleanup bounded dello scanner dopo `terminal_retention_days` (default 30). Il prompt della schedulazione viene azzerato su `completed` e `cancelled`. In nessun caso il prompt finisce in `completions`, nel trace eventi o nei log: il trace conserva solo identificatori, orari, status e codici. `completions` resta metadata only senza contenuto.

## 8. Consegna, retry e limiti di affidabilità

Lo scanner Laravel `chat-crons:scan` gira ogni minuto con `onOneServer` e `withoutOverlapping(5)`: materializza gli slot dovuti, accoda le occorrenze `pending` e recupera lease scadute. Il job di consegna fa una chiamata HTTP breve al gateway e non esegue il modello nel worker.

- Tentativi per occorrenza: uno iniziale più tre retry (massimo quattro). I retry usano i ritardi `15`, `30`, `60` secondi per errore transitorio.
- Dopo quattro tentativi falliti la singola occorrenza è `failed` in modo definitivo e non viene recuperata. Gli scatti successivi indipendenti della stessa schedulazione restano validi.
- Un'occorrenza `pending` può consegnare dopo `until` o dopo l'orizzonte, con lo stesso budget di retry, finché la sua guardia la tiene protetta.
- La lease di consegna dura 120 secondi; una lease scaduta torna `pending` se il budget lo consente.
- L'ammissione è idempotente per occorrenza: la stessa occorrenza ritorna lo stesso `turn_id` e lo stesso `dispatch_mode` senza riaprire il turno. Non è exactly-once dell'esecuzione LLM: un crash dopo l'ammissione durevole e prima o durante la chiamata al provider può lasciare un'occorrenza ammessa non confermata. Entro `admission_grace_seconds` (default 300) l'occorrenza viene riconciliata; se resta non confermata diventa `failed admission_unconfirmed` con soli metadata, senza replay del provider.
- Lo snapshot `alpha` non promette replay SSE durevole: il buffer eventi è in memoria e dopo eviction o restart del gateway il replay riparte da zero senza epoch. Il ledger cron è durevole, il transcript completo no.
- Un turno aperto da un risveglio usa lo stesso journal durevole dei turni ordinari: PostgreSQL (`execution_turn_journal`) resta l'unica autorità del terminale e il Redis condiviso e volatile conserva solo lo spool di recupero, senza mai autorizzare un `turn.completed` da solo. Il cron non aggiunge né tabelle né grant per questo percorso.
- Un tentativo ripetuto del client HTTP sulla consegna non produce un secondo turno: il gateway riconcilia con resolve e admit sulla stessa occorrenza e risponde con la stessa ricevuta `accepted`.

## 9. Autenticazione service-to-service

Le chiamate interne in entrambe le direzioni usano un segreto dedicato `ENVAI_CRON_SERVICE_SECRET`, distinto dalle API key utente e dalla firma EdDSA dei client tool. Il segreto è raw ASCII, lungo almeno 32 byte; se manca o è più corto, entrambi i piani falliscono chiusi con `503` e non firmano né accettano richieste.

- Header: `X-Envai-Cron-Audience`, `X-Envai-Cron-Timestamp`, `X-Envai-Cron-Nonce` (32 hex), `X-Envai-Cron-Signature` (HMAC-SHA256, 64 hex).
- Payload canonico: `audience\ntimestamp\nnonce\nMETHOD\npath\nhex(sha256(body))`, con `path` senza query e senza fragment.
- Audience: `control-plane` per le chiamate Go verso gli endpoint interni Laravel, `execution-plane` per la consegna Laravel verso il gateway.
- Freschezza: timestamp entro 60 secondi di skew; nonce monouso con cache a scadenza 120 secondi. Go tiene la cache dei nonce in memoria con capacità bounded; Laravel la tiene in cache condivisa.
- Limite body: 128 KiB. Redirect disabilitati.

Esempio di generazione del segreto con un CSPRNG di sistema:

```bash
openssl rand -base64 48 | tr -d '\n'
```

L'output va salvato solo nel gestore di segreti del deployment e impostato su tutti i processi che firmano o verificano (control-plane, scheduler, queue-worker, gateway). Non va incollato nel repository, nei documenti, nei log o in chat. Il file `packages/contracts/cron-service-signature.json` contiene vettori di test con un segreto di fixture: serve ai test PHP e Go e non è un segreto di deployment.

Le route interne non fanno parte del contratto pubblico:

- Laravel: `POST /internal/v1/crons/tool`, `POST /internal/v1/crons/occurrences/{occurrence_id}/resolve`, `POST /internal/v1/crons/occurrences/{occurrence_id}/admit`.
- Go: `POST /internal/v1/crons/occurrences/{occurrence_id}/deliver`.

Non compaiono in `packages/contracts/openapi.yaml` né in `docs/openapi.yaml`. Il Caddyfile edge risponde `404` a `/internal` e `/internal/*` prima di qualunque fallback, quindi non sono raggiungibili dall'edge; restano raggiungibili solo sulla rete interna con la firma corretta.

## 10. Attivazione in deployment

Il cron è spento finché il deployment non lo abilita. Lo scanner non opera quando lo schema è interamente assente o il segreto non è configurato; uno schema parziale blocca scansione e pruning del contesto. Questa guida descrive i passi dell'operatore: l'implementazione del feature non genera chiavi, non attiva servizi e non esegue alcun deploy. Ordine dei passi:

1. Eseguire la migration Laravel (`make migrate`) che crea le tre tabelle e i trigger. Il gateway non migra nulla.
2. Generare il segreto di servizio con il comando della sezione 9 e impostarlo in `ENVAI_CRON_SERVICE_SECRET` sui quattro processi. Il valore deve essere identico su control plane e gateway.
3. Verificare che scheduler e queue worker siano attivi: lo scheduler esegue `chat-crons:scan` ogni minuto e il queue worker processa `DeliverChatCronOccurrence`. Senza queue worker le occorrenze restano `pending`.
4. Abilitare il tool per gli agenti che lo devono usare aggiungendo `{ "name": "cron" }` a `tools_enabled` della definizione. La sola migration non abilita nessun agente e non cambia i permessi esistenti.

`compose.yaml` versionato fornisce i default non segreti per control plane, scheduler e queue worker: `CHAT_CRON_MAX_DURATION_DAYS: "30"` e `CRON_GATEWAY_URL: "http://gateway:8081"`; per il gateway `CRON_CONTROL_PLANE_URL: "http://control-plane"`. I valori passano esplicitamente da `environment`, non dal `.env` di root, che resta riservato ai segreti. Per cambiare la durata massima dell'orizzonte si modifica il valore versionato del compose o l'ambiente del deployment, non il `.env` di root.

Non serve alcun grant SQL nuovo per il gateway. Le chiamate interne usano la rete interna, non il database; la lettura con ruolo limitato via pgbouncer resta quella già in uso.

## 11. Errori e stati ambiente

Il cron mappa gli errori in codici stabili e fallisce chiuso:

- `503 configuration_error` o `cron_service_unavailable`: segreto mancante, servizio non configurato o control plane irraggiungibile.
- `401 invalid_signature` / `invalid_cron_signature`: firma non valida o skew. Un nonce riusato riceve `409 replay_detected` dal gateway e `401 cron_replay_detected` da Laravel.
- `403 cron_scope_denied`: agente fuori team o tool non abilitato.
- `404 cron_not_found`, `occurrence_not_found`: id inesistente o fuori scope.
- `409 cron_not_active`, `cron_call_conflict`, `cron_schedule_invalid`, `occurrence_conflict`, `occurrence_not_deliverable`: conflitto di stato, payload non coerente con la tool call, schedule invalido, occorrenza non consegnabile.
- `422 validation_error`: input non valido, incluso un corpo di update con campi proibiti.
- `413 payload_too_large`: body oltre il limite.
- `invalid_args` e `permission_denied`: rifiuto locale del tool prima della chiamata HTTP.

Un'occorrenza `failed` non blocca la schedulazione: gli scatti successivi restano attivi finché `repeat_count` o `until` non esauriscono il calendario.

## 12. Limiti espliciti

- Nessun cron infinito, nessuna espressione cron unix raw, nessuna esecuzione di codice OS.
- Nessun exactly-once dell'esecuzione LLM e nessun replay SSE durevole dopo restart.
- Un solo gateway residente per chat: la consegna vive sullo stato chat process-local esistente, senza locking multi-replica.
- I client tool restano invariati e richiedono un client connesso; il cron non li modifica.
- Il `list` nativo non ha paginazione: collezioni con molti prompt lunghi possono superare il limite della risposta interna e ricevere un errore. Le API manuali restano disponibili per la gestione.
- Il trace eventi e `completions` restano metadata only: il prompt non entra mai nei metadata durevoli.
