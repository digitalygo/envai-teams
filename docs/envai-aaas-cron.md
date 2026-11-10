# Cron di chat e risvegli programmati

> documento cron, v1.1, allineato al protocollo ATP v3 canonico
> complementare a `envai-aaas-orchestrazione.md` e a `agent-team-protocol.md`

Le chat Envai partono da un messaggio utente su `POST /api/v1/atp/v3/chats/{chat_id}/messages` con l'header `X-Envai-Contract-Version: 3`, il percorso canonico del protocollo ATP v3. I percorsi `/v1/*` legacy sono rifiutati con `404` senza alias e le mutazioni non versionate su `/api/v1/chats/{chat_id}/*` falliscono con `426`. Il cron di chat aggiunge un secondo modo di aprire un turno: una schedulazione durevole, finita e opzionale per agente, creata dal tool nativo `cron` e consegnata dal control plane Laravel al gateway Go. Lo stream non passa mai da php.

Il control plane possiede migration, CRUD, ledger delle occorrenze e snapshot di prompt e impostazioni. Il gateway Go espone il tool nativo, l'endpoint interno di consegna e l'evento `chat.cron.wakeup`. Il gateway non riceve grant SQL nuovi: la sua lettura di `workspaces`, `chats`, `teams`, `agent_definitions` e delle righe di progetto e API key necessarie all'autorizzazione resta quella già esistente con ruolo limitato. La proprietà e l'attribuzione seguono il modello di tenancy per progetto (`company -> projects`): ogni schedulazione e ogni occorrenza appartengono al progetto del workspace e registrano in modo immutabile `(project_id, api_key_id)` della chiave di progetto che ha avviato il turno di origine, senza alcuna proprietà legata all'utente (`usr_`).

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

Il tool è di kind `server`, nome `cron`, e viene esposto a un agente solo quando la sua `agent_definition.tools_enabled` contiene un oggetto `{ "name": "cron" }`. Il nome è riservato: non è un `project_tool` (né un vecchio `user_tool`), non compare nel registro dei client tool (`POST /api/v1/tools` lo rifiuta) e una registrazione legacy con lo stesso nome viene filtrata in esposizione e dispatch.

Argomenti accettati, da `apps/execution-plane/internal/orchestrator/cron.go`:

| `action` | Campi ammessi |
| --- | --- |
| `create` | `action`, `prompt`, `target_mode`, `interval_minutes`, `daily_at`, `timezone`, `start_at`, `repeat_count`, `until` |
| `list` | `action` |
| `cancel` | `action`, `cron_id` |

`additionalProperties` è `false`. In `create` il prompt è obbligatorio e non blank; `daily_at` richiede `timezone` valido e `interval_minutes` non lo ammette; `cron_id` in `cancel` deve rispettare `^cron_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$`. In `list` non ci sono filtri: vengono restituite le schedulazioni non cancellate della chat di origine.

`project_id`, `api_key_id`, `claim_token`, `fence`, `workspace_id`, `origin_chat_id`, `agent_id`, `turn_id` e `call_id` non sono argomenti del modello: il runtime li deriva dall'esecuzione autenticata e dallo scope del turno in corso e li invia a `POST /internal/v1/crons/tool`. Oltre alla firma HMAC di servizio, il control plane verifica che `project_id` e `api_key_id` corrispondano a una chiave di progetto attiva, che `(turn_id, claim_token, fence)` provino il turno `running` nel journal (`execution_turn_journal`) con lease valida e `ai_usage_scopes` aperto, e che l'agente appartenga al team della chat nel progetto e abbia il tool abilitato; in caso contrario risponde `403 cron_scope_denied` (o `authorization_revoked` se la chiave o lo scope non sono più attivi prima della chiamata).

Risultato del tool: `list` restituisce una collezione di risorse cron, `create` e `cancel` una singola risorsa. Un `create` ripetuto con la stessa terna `(origin_chat_id, turn_id, call_id)` è idempotente: se il payload coincide ritorna la schedulazione esistente, altrimenti `409 cron_call_conflict`. Un errore locale produce `invalid_args`, `permission_denied` o `configuration_error`; un errore remoto conserva il codice del control plane (`cron_scope_denied`, `cron_not_found`, `cron_not_active`, `cron_schedule_invalid`, `cron_service_unavailable`) oppure `cron_service_error`.

Il tool funziona a frontend disconnesso, come gli altri tool server. I client tool restano invariati: richiedono un client che risponda entro il timeout, altrimenti scadono.

## 3. Permessi derivati

L'esposizione è per definizione agente, non globale: un agente senza `cron` in `tools_enabled` non vede il tool e non può dispatcharlo. La chiave `permissions["cron"]` è un deny esplicito: se vale `false`, il tool resta negato anche con `tools_enabled` valorizzato; se è assente, il solo `tools_enabled` abilita.

Per i subagent vale la derivazione standard (`DeriveSubagentPermission` in Go): il set del figlio è l'intersezione tra il set del parent e quello del figlio, con i deny obbligatori esistenti. Un cron abilitato nel figlio ma assente nel parent non viene concesso, e un deny esplicito su una delle due parti vince. In assenza di permessi espliciti il subagent `explore` mantiene il set readonly e riceve `cron` solo se la sua definizione lo abilita. Un subagent non riceve mai grant SQL dal tool.

## 4. Consegna e turni

Ogni occorrenza accettata è un messaggio distinto: più cron distinti nella stessa chat non si accorpano. Se le scadenze coincidono, con `same_chat` il primo risveglio apre il turno e gli altri entrano nello stesso turno; con `new_chat` ogni occorrenza ha la sua chat e può girare in parallelo.

- `same_chat`: la consegna va nella chat di origine. Se il turno è attivo l'occorrenza viene accettata subito, l'evento `chat.cron.wakeup` entra nel turno in corso e il prompt è consumato dall'orchestratore alla successiva iterazione sicura del loop. Se il turno non è attivo si apre un nuovo turno con il prompt come input.
- `new_chat`: ogni occorrenza crea una chat nuova nello stesso workspace e progetto, con il team ereditato esplicitamente dalla chat di origine e history vuota. La destinazione è creata una sola volta per occorrenza ed è stabile: non è un fork, non copia la history e non eredita il titolo. Se una consegna ripetuta della stessa occorrenza arriva dopo che la destinazione esiste, viene riusata.

Attribuzione della chiave e autorizzazione per turno:

- Ogni schedulazione e ogni occorrenza conservano in modo immutabile `(project_id, api_key_id)` della chiave di progetto A che ha creato il cron.
- Quando un risveglio apre un nuovo turno su chat inattiva (`dispatch_mode: "turn_started"`, sia in `same_chat` sia in `new_chat`), la chiave di origine A deve essere ancora attiva al momento dell'ammissione e diventa il pagatore immutabile del nuovo turno (`execution_api_key_id = api_key_id`).
- Quando un risveglio `same_chat` viene iniettato in un turno già attivo (`dispatch_mode: "turn_injected"`) aperto da una chiave B dello stesso progetto, il turno attivo mantiene invariati il proprio pagatore B (`execution_api_key_id = B`), il proprio `input` e il proprio `source`, mentre la chiave A del cron viene registrata separatamente come attore dell'azione di wakeup (`ActorAPIKeyID`). Al momento della nuova ammissione dell'occorrenza sia la chiave di origine A sia la chiave del turno attivo B devono essere attive e autorizzate nel progetto.
- La rimozione o cancellazione dell'utente umano che aveva creato la chiave di progetto non revoca la chiave e non cancella le schedulazioni cron. Se invece la chiave di origine A viene revocata (o il progetto o la company vengono cancellati), le nuove consegne e le nuove ammissioni vengono rifiutate (`origin_scope_denied`), mentre il lavoro già ammesso può soltanto riconciliare i propri metadata senza mai schedulare o ripetere chiamate al provider.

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

Il control plane espone la gestione manuale sotto `/api/v1/workspaces/{workspace_id}/crons`, nel contesto del progetto a cui appartiene il workspace. L'attore è una chiave API di progetto attiva del progetto oppure una sessione umana verificata già autorizzata sul progetto secondo i diritti esistenti (`user` assegnato al progetto, `admin` della company o `super_admin` globale); le sessioni umane gestiscono le risorse CRUD ma non avviano mai esecuzioni a pagamento, non prendono in prestito chiavi e non ricevono nuovi diritti API o UI. Workspace e progetto sono scope della richiesta e i corpi non possono impostarli.

| Metodo | Path | Effetto |
| --- | --- | --- |
| GET | `/api/v1/workspaces/{workspace_id}/crons` | lista delle schedulazioni non cancellate |
| GET | `/api/v1/workspaces/{workspace_id}/crons/{cron_id}` | dettaglio di una schedulazione |
| PATCH | `/api/v1/workspaces/{workspace_id}/crons/{cron_id}` | aggiorna prompt e pianificazione futura |
| DELETE | `/api/v1/workspaces/{workspace_id}/crons/{cron_id}` | cancella la schedulazione, risponde `204` |

La lista accetta i filtri opzionali `origin_chat_id` e `status` (`active` o `completed`), rifiuta parametri di ownership nel query/body (`workspace_id`, `project_id`, `api_key_id`, `user_id`), è ordinata per `created_at` e `id` e nasconde le schedulazioni cancellate. La lettura di dettaglio, l'update e la delete di una schedulazione cancellata rispondono `404`, come un id di un altro workspace o di un altro progetto.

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

L'update è solo per schedulazioni `active`; altrimenti risponde `409 cron_not_active`. Gli attributi aggiornabili sono `target_mode`, `prompt`, `interval_minutes`, `daily_at`, `timezone`, `start_at`, `repeat_count` e `until`. `workspace_id`, `project_id`, `api_key_id`, `execution_api_key_id`, `user_id`, `origin_chat_id`, `team_id`, `mode`, `status`, `scheduled_count`, `delivery_count`, `next_due_at`, `max_until`, `created_at`, `updated_at`, `turn_id` e `call_id` sono proibiti e un payload che li contiene risponde `422`. L'orizzonte `max_until` resta immutato e uno schedule che lo supera è rifiutato; `repeat_count` non può scendere sotto `scheduled_count`; `until` deve restare nel futuro. Le occorrenze già materializzate mantengono il loro snapshot immutabile di prompt, impostazioni e provenance `(project_id, api_key_id)` e seguono la vecchia pianificazione; le sole occorrenze future adottano le nuove impostazioni. Se un update esaurisce lo schedule, la schedulazione passa a `completed` e il prompt viene azzerato. Le guardie dell'origine restano finché la schedulazione è attiva o esiste un'occorrenza non terminale o un turno effettivamente ammesso associato ancora non terminale.

Esempio di delete:

```bash
curl -X DELETE "https://api.example.test/api/v1/workspaces/wsp_01j5abcdefghjkmnpqrstvwxyz/crons/cron_01j5abcdefghjkmnpqrstvwxyz" \
  -H "Authorization: Bearer <api-key>"
```

La delete cancella la schedulazione, annulla le occorrenze `pending` e `dispatching` non ancora ammesse e azzera il prompt. Rilascia solo le guardie che non proteggono più consegne pendenti rilevanti né un turno effettivamente ammesso associato ancora non terminale. Le occorrenze non ancora ammesse non partono più. Le occorrenze già ammesse restano quelle del turno in corso e non vengono toccate.

## 7. Persistenza, guardie e retention

Lo schema è creato solo da migration Laravel (`2026_10_25_000001_create_project_chat_crons_tables.php`, ordinata dopo le migration di project tenancy senza riscrivere la storia già applicata, senza colonne `user_id` e senza backfill o reset); il gateway Go non esegue DDL e non riceve grant nuovi. Tre tabelle reggono il cron:

- `chat_crons`: schedulazione, `project_id`, `api_key_id` di origine, `workspace_id`, `origin_chat_id`, `team_id`, prompt corrente, stato `active|completed|cancelled`, contatori e `next_due_at`. Un trigger DB rende immutabili `created_at`, `max_until`, `project_id`, `api_key_id`, `workspace_id`, `origin_chat_id` e `team_id`, e vieta la decrescita dei contatori. Le chiavi esterne compongono lo scope di progetto su `projects`, `api_keys (id, project_id)`, `workspaces (id, project_id)`, `chats (workspace_id, id, project_id)` e `teams (id, project_id)`. La unique `(origin_chat_id, turn_id, call_id)` rende idempotente il create per tool call.
- `chat_cron_occurrences`: ledger di consegna, uno per slot, con unique `(cron_id, scheduled_at)`, `project_id`, `api_key_id` di origine, `execution_api_key_id` (la chiave del turno effettivamente ammesso: uguale a `api_key_id` su `turn_started`, oppure la chiave del turno attivo su `turn_injected`), status `pending|dispatching|admitted|delivered|failed|cancelled`, lease e `retry_at`, `destination_chat_id`, `turn_id`, `dispatch_mode`, `last_error_code` e lo snapshot di prompt e impostazioni. Un trigger DB fissa cron, `project_id`, `api_key_id`, scadenza e snapshot; `execution_api_key_id`, `destination_chat_id`, `turn_id` e `dispatch_mode` non cambiano una volta valorizzati; il prompt può essere azzerato solo su un'occorrenza terminale (o durante il taglio di cancellazione quando nessuna guardia blocca più la chat).
- `chat_cron_guards`: guardie di protezione per chat. Il ledger di consegna (`delivered`, `failed`, `cancelled`, l'eliminazione del prompt, il budget di retry e `admission_grace_seconds` a 300 secondi) resta invariato, ma lo stato terminale della consegna non coincide con la fine dell'esecuzione reale del turno sul gateway Go. Sia il contesto di origine sia la nuova chat di destinazione `new_chat` restano protetti da cancellazione (`409 Conflict`) e dal pruning finché la schedulazione di origine è attiva, esiste un'occorrenza di consegna non terminale oppure l'esecuzione esatta del turno ammesso associato (`project_id`, `execution_api_key_id`, `workspace_id`, `chat_id` e `team_id`, `turn_id`) resta ancora non terminale (`running`). Una lease scaduta non costituisce mai una prova terminale durevole. Solo lo stato terminale canonico in `execution_turn_journal` (`completed`, `failed`, `cancelled`) per quella esatta esecuzione consente allo scanner bounded di rilasciare infine la guardia, anche se la riconciliazione finale di `ai_usage_scopes` è ancora aperta per quella chiave di esecuzione (e mai per la chiave di origine A su un turno iniettato, per un subscriber o per il creatore umano). Qualsiasi prova contraddittoria o non disponibile tra journal e usage mantiene la protezione in modo conservativo; se il journal manca ma esiste uno scope `ai_usage_scopes` aperto corrispondente all'esecuzione esatta, la chat resta protetta; se mancano entrambi dopo la finestra di grazia di ammissione per un'occorrenza non confermata, il record resta nei soli metadata terminali senza replay del provider e senza creare orfani infiniti. Le FK sono `RESTRICT` e il servizio di taglio (`ChatCronGuardService::assertDeletableChats`) blocca con `409 Conflict` prima di qualsiasi tombstone la cancellazione di una chat protetta e la cancellazione di un workspace, progetto o company antenato che contenga contesti protetti attivi.

Quando nessuna guardia attiva, occorrenza non terminale o esecuzione ammessa associata ancora non terminale blocca la cancellazione, la delete di chat, workspace, progetto o company taglia subito l'accesso, azzera i prompt residui di `chat_crons` e `chat_cron_occurrences` e rimuove i contenuti tramite `ContentCleanupIntent` entro la SLA configurabile di 60 secondi (`ENVAI_CLEANUP_DEADLINE_SECONDS`), verificando che nessun prompt sopravviva sotto un parent cancellato mentre i record terminali content-free e l'accounting restano intatti.

Il job `PruneChatContexts` esclude dalla retention i contesti con una guardia, con una schedulazione attiva come origine, con un'occorrenza non terminale come destinazione o origine, o con un turno effettivamente ammesso associato ancora non terminale. `PruneChatEvents` non è modificato: il trace eventi resta metadata only.

Il testo del prompt di un'occorrenza viene eliminato quando diventa `delivered`, `failed` o `cancelled`. Il ledger terminale e le impostazioni residue vengono eliminati dal cleanup bounded dello scanner dopo `terminal_retention_days` (default 30), senza mai scartare i riferimenti a un'esecuzione ammessa associata ancora non terminale finché il turno non raggiunge uno stato terminale canonico e la guardia non viene rilasciata dallo scanner bounded. Il prompt della schedulazione viene azzerato su `completed` e `cancelled`. In nessun caso il prompt finisce in `completions`, nel trace eventi o nei log: il trace conserva solo identificatori, orari, status e codici. `completions` resta metadata only senza contenuto.

## 8. Consegna, retry e limiti di affidabilità

Lo scanner Laravel `chat-crons:scan` gira ogni minuto con `onOneServer` e `withoutOverlapping(5)`: materializza gli slot dovuti, accoda le occorrenze `pending` e recupera lease scadute. Il job di consegna fa una chiamata HTTP breve al gateway e non esegue il modello nel worker.

- Tentativi per occorrenza: uno iniziale più tre retry (massimo quattro). I retry usano i ritardi `15`, `30`, `60` secondi per errore transitorio.
- Dopo quattro tentativi falliti la singola occorrenza è `failed` in modo definitivo e non viene recuperata. Gli scatti successivi indipendenti della stessa schedulazione restano validi.
- Un'occorrenza `pending` può consegnare dopo `until` o dopo l'orizzonte, con lo stesso budget di retry, finché la sua guardia la tiene protetta.
- La lease di consegna dura 120 secondi; una lease scaduta torna `pending` se il budget lo consente.
- L'ammissione è idempotente per occorrenza: la stessa occorrenza ritorna lo stesso `turn_id` e lo stesso `dispatch_mode` senza riaprire il turno. Non è exactly-once dell'esecuzione LLM: un crash dopo l'ammissione durevole e prima o durante la chiamata al provider può lasciare un'occorrenza ammessa non confermata. Entro `admission_grace_seconds` (default 300) l'occorrenza viene riconciliata; se resta non confermata diventa `failed admission_unconfirmed` con soli metadata, senza replay del provider.
- Lo snapshot `alpha` non promette replay SSE durevole: il buffer eventi è in memoria e dopo eviction o restart del gateway il replay riparte da zero senza epoch. Il ledger cron è durevole, il transcript completo no.
- Un turno aperto da un risveglio usa lo stesso journal durevole dei turni ordinari: PostgreSQL (`execution_turn_journal`) resta l'unica autorità del terminale e il Redis condiviso e volatile conserva solo lo spool di recupero, senza mai autorizzare un `turn.completed` da solo. Il cron non aggiunge né tabelle né grant per questo percorso.
- Un tentativo ripetuto del client HTTP sulla consegna non produce un secondo turno. La ricevuta `accepted` include sempre `occurrence_id`, `chat_id`, `turn_id` e `dispatch_mode`. Un record `admitted` riserva la consegna ma non dimostra da solo che il turno sia stato accettato: il gateway restituisce la ricevuta solo per `delivered` oppure quando conserva la prova locale del risveglio accettato per la stessa occorrenza, turno e modalità. Senza questa prova, anche dopo eviction o restart, risponde `503 admission_unconfirmed` senza avviare nuovo lavoro; il control plane conserva il percorso di riconciliazione e scadenza senza replay del provider.
- I controlli preliminari del nuovo turno, incluso il billing, precedono la prenotazione cron. Un rifiuto billing noto risponde `402` senza ammissione, journal o chiamate al provider; il job termina l'occorrenza come `delivery_rejected`. Un errore billing transitorio risponde `503` senza prenotazione. Un errore successivo alla prenotazione non viene convertito in successo sulla sola base del record `admitted`.

## 9. Autenticazione service-to-service

Le chiamate interne in entrambe le direzioni usano un segreto dedicato `ENVAI_CRON_SERVICE_SECRET`, distinto dalle API key di progetto e dalla firma EdDSA dei client tool. Il segreto è raw ASCII, lungo almeno 32 byte; se manca o è più corto, entrambi i piani falliscono chiusi con `503` e non firmano né accettano richieste. La firma HMAC autentica il canale tra servizi ma non è mai l'unica autorità di autorizzazione: ogni richiesta interna deve inoltre presentare la prova del lavoro di origine o della lease attiva e superare la verifica di scope e chiave sul database.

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

- Laravel:
  - `POST /internal/v1/crons/tool`: richiede `project_id`, `api_key_id`, `claim_token`, `fence`, `workspace_id`, `origin_chat_id`, `agent_id`, `turn_id`, `call_id` e `args`, verificati contro il turno `running` in `execution_turn_journal` (con `claim_token`, `fence` e lease non scaduta), lo scope `open` in `ai_usage_scopes` e la chiave di progetto attiva.
  - `POST /internal/v1/crons/occurrences/{occurrence_id}/resolve`: richiede `lease_token`, verifica che l'origine (`project_id`, `api_key_id`, `workspace_id`, `origin_chat_id`, `team_id`) sia attiva e prepara in modo idempotente la chat di destinazione in modalità `new_chat`.
  - `POST /internal/v1/crons/occurrences/{occurrence_id}/admit`: richiede `lease_token`, `turn_id`, `execution_api_key_id` e `dispatch_mode`, verifica l'occorrenza persistita in stato `dispatching` con lease valida, l'origine attiva (progetto, chiave A e parent) e lo scope della chat target, e controlla che `execution_api_key_id` sia attiva nello stesso progetto: su `turn_started` l'ammissione avviene prima che il gateway crei il nuovo turno in `execution_turn_journal` e `ai_usage_scopes`, imponendo `execution_api_key_id == api_key_id` senza richiedere un journal di esecuzione non ancora esistente; su `turn_injected` richiede inoltre la prova durevole del turno già `running` sulla chat target in `execution_turn_journal` (con lease non scaduta) e lo scope `open` corrispondente in `ai_usage_scopes` per la chiave attiva B.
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
- `403 cron_scope_denied`: agente fuori team, tool non abilitato, chiave o parent di progetto non attivi, oppure prova del turno (`claim_token`, `fence`, journal/scope) non valida.
- `404 cron_not_found`, `occurrence_not_found`: id inesistente o fuori scope del progetto/workspace.
- `409 cron_not_active`, `cron_call_conflict`, `cron_schedule_invalid`, `occurrence_conflict`, `occurrence_execution_key_conflict`, `occurrence_lease_invalid`, `occurrence_not_deliverable`, `occurrence_receipt_invalid`, `occurrence_terminal`: conflitto di stato, payload non coerente con la tool call, schedule invalido, chiave di esecuzione o ricevuta non coerente, occorrenza non consegnabile.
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
