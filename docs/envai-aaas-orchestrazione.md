# Envai AaaS — orchestrazione orchestratore → subagent

**Status:** Orchestration design background (Italian, v1.1) for `delegate_task`, `set_chat_title`, foreground and background subagent execution, depth limits, and derived permissions. Some examples in this document reflect earlier revisions and may not match every current wire detail. For current behavior and reader paths, see the [documentation index](index.md), [agents and teams](concepts/agents-and-teams.md), [chats and turns](concepts/chats-and-turns.md), [Agent Team Protocol](agent-team-protocol.md), and the [API reference](reference/api.md).

> documento orchestrazione — v1.1 — 25 agosto 2026 — modello chat-only (run rimosso)
> pattern Go ispirato a opencode `task` + team alla agno, per monorepo php+go

## 1. Obiettivo

Definire come l'orchestratore chiama i subagent in Envai AaaS senza sottoprocessi OS, con supporto foreground (bloccante) e background (asincrono con re-iniezione sintetica), stream paralleli per `chat_id`, permessi ristretti e cancellazione propagata.

Stack: Go gateway + container team Go + fake filesystem api + Sprite per sessione di subagent. Niente php nello streaming.

## 2. Concetti

- **team**: definizione salvata su Postgres `{orchestratore, members: [researcher, coder, explore...]}`. Ogni member ha `name`, `system_prompt`, `model` opzionale, `permission` e `mode` (`primary` o `subagent`).
- **chat**: l'unica entità di esecuzione (conversazione). Ogni chat ha `chat_id` (e `workspace_id`) e un `title` nullable (max 255), impostabile facoltativamente alla creazione o tramite aggiornamento API autorizzato e restituito da create/get/list. Un titolo non vuoto già presente evita la generazione automatica del titolo. Un turno si apre quando il gateway accetta un messaggio e termina solo con l'evento terminale dell'orchestratore. La catena di delega si ricostruisce da `agent.parent_id` (null per l'orchestratore, valorizzato per il subagent) e serve a calcolare `depth`.
- **delegate_task**: tool di delega visto dall'orchestratore. Non è un tool esterno, è intercettato dal gateway.
- **set_chat_title**: tool built-in `server` sempre disponibile all'orchestratore, non configurabile in `external_tools_enabled` e mai visibile ai subagent. Rinomina la chat con un `title` senza argomenti di routing.

```text
orchestratore (LLM) --tool_call delegate_task--> gateway Go --goroutine--> subagent (LLM)
```

Per il chiamante esterno resta un unico stream SSE per `chat_id`, multiplexato con l'envelope `{v, id, seq, ts, chat_id, turn_id, agent: {instance_id, name, role, parent_id}, type, data}` (vedi agent-team-protocol §4).

## 3. Tool dell'orchestratore

Tool di delega esposto all'orchestratore:

```json
{
  "name": "delegate_task",
  "description": "Delega un task a un subagent specializzato. Usa subagent diversi per compiti diversi, non duplicare lavoro.",
  "parameters": {
    "type": "object",
    "required": ["description", "prompt", "subagent_type"],
    "properties": {
      "description": { "type": "string", "description": "Titolo breve 3-5 parole" },
      "prompt": { "type": "string", "description": "Task dettagliato per il subagent, cosa deve fare e cosa deve ritornarti nell'unico messaggio finale" },
      "subagent_type": { "type": "string", "description": "Tipo di agente (es. explore, general, coder)" },
      "task_id": { "type": "string", "description": "Se vuoi riprendere lo stesso subagent, passa il task_id precedente. Altrimenti ometti." },
      "background": { "type": "boolean", "description": "Se true lancia in background e ritorna subito. Sarai notificato quando finisce." }
    }
  }
}
```

Variante parallela esplicita (opzionale, altrimenti N tool call nello stesso turno bastano):

```json
{ "name": "delegate_tasks", "parameters": { "tasks": [{ "description", "prompt", "subagent_type" }] } }
```

### Tool set_chat_title

Tool built-in `server` esposto all'orchestratore insieme a `delegate_task`, sempre disponibile e mai letto da `external_tools_enabled`. Schema degli argomenti:

```json
{
  "name": "set_chat_title",
  "parameters": {
    "type": "object",
    "required": ["title"],
    "additionalProperties": false,
    "properties": {
      "title": { "type": "string", "minLength": 1, "maxLength": 255 }
    }
  }
}
```

Il gateway normalizza il valore collassando lo whitespace Unicode a singoli spazi e applicando il trim, poi rifiuta titoli vuoti, con caratteri di controllo, UTF-8 non valido o oltre 255 rune. Un titolo identico a quello persistito è un no-op senza evento. Nessun argomento di routing è accettato: `workspace_id`, `chat_id` e `user_id` restano scope dell'esecuzione.

### Tool cron

Tool built-in `server` per i risvegli programmati, visibile solo agli agenti che lo abilitano. Schema degli argomenti: `action` (`create`, `list`, `cancel`), `prompt`, `target_mode` (`same_chat` o `new_chat`), `interval_minutes` oppure `daily_at` + `timezone`, `start_at`, `repeat_count`, `until`, `cron_id`. In `create` servono prompt non vuoto e almeno una tra `repeat_count` e `until`; `interval_minutes` e `daily_at` si escludono. L'esposizione richiede `{ "name": "cron" }` in `tools_enabled` dell'agente e la chiave `permissions.cron` non può valere `false`; per i subagent vale l'intersezione con i permessi del parent. Il nome `cron` è riservato: non è un user tool e non passa dal registro client. `user_id`, `workspace_id`, `origin_chat_id`, `agent_id`, `turn_id` e `call_id` vengono dal runtime e mai dagli argomenti del modello. Dettagli, API manuali, evento e attivazione in `envai-aaas-cron.md`.

Istruzioni nel prompt dell'orchestratore (vedi direttive):

- se nessun subagent è adatto, usa i tuoi tool diretti
- una volta delegato non duplicare il lavoro, aspetta il risultato o continua su altro
- il risultato del subagent non è visibile all'utente, devi sintetizzarlo tu
- specifica sempre nel prompt cosa il subagent deve ritornarti

## 4. Foreground (default) — tool sincrono che aspetta

È il caso normale. Sembra un tool lento, ma blocca l'orchestratore fino a che il subagent non finisce.

```text
1. orchestratore LLM emette: delegate_task(subagent_type="explore", prompt="cerca ...")
2. gateway crea il child (istanza agente) {instance_id: ag_child, parent_id: ag_parent, chat_id, workspace_id, agent: explore}
   calcola depth risalendo parent_id, verifica depth < limit (default 1)
   verifica permessi (vedi §6), risolve modello (vedi §8)
3. gateway lancia subagent in goroutine, registra child per cancel propagation
4. subagent fa il suo giro completo: LLM + suoi tool (fake filesystem api, Sprite se serve)
5. gateway resta in wait sul child (channel / errgroup)
6. quando finisce wrappa:
   <task id="ag_child" state="completed">
   <task_result>output finale del subagent</task_result>
   </task>
   e lo ritorna come tool_result all'orchestratore
7. al giro dopo l'orchestratore vede tool_call -> tool_result in context e sintetizza
```

Per l'LLM è una normale tool call. Nessun inject fuori dal loop.

Se il parent viene cancellato (`context.Cancel()` da abort SSE o `cancel` su websocket), il gateway cancella anche il child.

## 5. Background (background: true) — tool asincrono con inject sintetico

Qui il tool **chiude subito**. Il risveglio avviene fuori dal ciclo tool.

```text
1. orchestratore: delegate_task(..., background=true)
2. gateway crea child come sopra, lo lancia in goroutine, ma ritorna SUBITO:
   <task id="ag_child" state="running">
   Background task started. You will be notified automatically when it finishes.
   Do NOT poll or duplicate work.
   </task>
   // tool chiuso, orchestratore continua su altro
3. in parallelo resta viva una goroutine che fa wait sul child:
   go func() {
     result := <-child.Done()
     parentQueue <- Message{
       role: "system",
       synthetic: true,
       text: `<task id="ag_child" state="completed">
              <summary>Background task completed: ${description}</summary>
              <task_result>${result}</task_result>
              </task>`,
     }
   }()
4. quel messaggio sintetico viene accodato nella coda del parent (per chat_id)
   e mette in coda un nuovo turno LLM per l'orchestratore
5. al giro dopo il parent si risveglia e vede "Background task completed: ..." nella sua history
```

Non devi fare polling. Il parent ha già chiuso il tool ma viene risvegliato da un messaggio di sistema fuori dal loop tool.

Se richiami `delegate_task` con lo stesso `task_id` mentre il child è ancora `running`, il gateway non crea un nuovo child ma appende contesto a quello esistente e ritorna `Background task updated`.

## 6. Permessi — derivati e ristretti

Il subagent non eredita i permessi del parent alla cieca. Sono sempre ristretti:

```text
child_permission = derive(parent.permission, subagent.permission)
  + deny todowrite se subagent non ha todowrite
  + deny task se subagent non ha task
  + deny primary_tools se configurati
  + cron solo se abilitato in entrambi (tools_enabled + deny esplicito)
```

Esempio:

- `explore`: readonly — solo grep, glob, list, read, webfetch consentiti. Anche se il parent poteva scrivere, il figlio non può.
- `general`: ricerca complessa, deny todowrite.
- `build`: primario, può tutto.

Così non puoi escalare privilegi delegando.

## 7. Profondità

Contatore `depth` calcolato risalendo la catena `parent_id`:

```text
depth = numero di parent fino alla radice
se depth >= subagent_depth (default 1) -> fail:
  "Subagent depth limit reached (1). Increase subagent_depth to allow nested subagents."
```

Default 1 significa: orchestratore -> subagent, non subagent -> subagent. Alza a 2 solo se ti serve catena a due livelli.

## 8. Modello

Se il subagent ha `model` configurato usa quello, altrimenti eredita quello del messaggio parent, altrimenti fallback a default per ruolo (progetto §6.4):

```text
child.model = subagent.model ?? parent.model ?? default_per_ruolo
```

Deprecazione modelli: 1 anno dalla release, non immediata (progetto §6.4).

## 9. Concorrenza

Se l'orchestratore emette N `delegate_task` nello stesso turno LLM, il gateway le lancia **in parallelo** con `errgroup.WithContext` (equivalente a `Promise.allSettled` di openrouter).

```go
g, ctx := errgroup.WithContext(parentCtx)
for _, call := range toolCalls {
  g.Go(func() error { return runChild(ctx, call) })
}
results := g.Wait() // raccoglie tutti, anche se uno fallisce non blocca gli altri
```

Ogni child è una goroutine (2-4KB), non un processo OS. Ne lanci 20-50 in parallelo senza overhead. Lo Sprite è solo per code execution, non per il subagent.

## 10. Cancellazione

`context.Context` propaga:

- client manda `{type:"cancel"}` su websocket o abort SSE
- gateway fa `cancel()` sul context del parent
- tutti i child registrati per quel `chat_id` ricevono `ctx.Done()` e vengono cancellati
- se un child era in background, viene cancellato e non fa inject

Registrazione: `chat_id -> []instance_id` in memoria (o Redis se gateway multi-istanza).

## 11. Streaming eventi

Un unico stream per `chat_id`, multiplexato. Ogni evento usa l'envelope `{v, id, seq, ts, chat_id, turn_id, agent: {instance_id, name, role, parent_id}, type, data}` definito nell'agent-team-protocol §4.

Il protocollo (agent-team-protocol §7) usa un namespace neutro. Gli eventi del team sono:

- `turn.started`, `turn.completed`, `turn.cancelled`, `turn.failed`, `turn.steered`, `chat.title.updated`, `chat.cron.wakeup`, `ping`
- `agent.started`, `agent.plan`, `agent.text.delta`, `agent.text.done`, `agent.reasoning.delta`, `agent.reasoning.done`, `agent.delegated`, `agent.done`, `agent.failed`
- `agent.tool.start`, `agent.tool.delta`, `agent.tool.complete`, `agent.tool.request`, `agent.tool.result` con discriminatore `kind ∈ {server, client, knowledge, code}`
- `agent.escalate`, `agent.escalation.result`, `approval.request`, `approval.response`, `approval.expire`
- `agent.artifact`, `agent.context.compacting`, `agent.context.compacted`

`turn.completed` e `agent.done` portano `usage` e `cost_usd`. La delega non è un tipo a sé: l'orchestratore emette `agent.delegated` e il child `agent.started`, collegati da `parent_id`.

Il client distingue orchestratore e subagent dal campo `agent` (per `role`), non da stream separati.

### Risvegli programmati

`chat.cron.wakeup` ha `agent` null, `seq` positivo e i `chat_id` e `turn_id` reali della destinazione; il payload porta `cron_id`, `occurrence_id`, `scheduled_at`, `delivered_at`, `prompt`, `target_mode` e `dispatch_mode` (`turn_started` o `turn_injected`). Un risveglio iniettato in un turno attivo non emette un secondo `turn.started`; solo il turno aperto da un risveglio porta `source: cron` (assente significa messaggio umano, e l'API pubblica dei messaggi non può impostarlo). Le risposte dell'orchestratore restano normali. Vedi `envai-aaas-cron.md`.

### Titolo della chat

`chat.title.updated` porta esattamente `{title}`, `agent` null, `turn_id` del turno corrente e `seq` positivo, ed è emesso solo durante un turno e solo dopo che la scrittura è persistita. Al primo turno, se la chat non ha ancora un titolo, il gateway lo genera prima della prima risposta dell'assistente con una chiamata separata non-stream allo stesso modello dell'orchestratore e un prompt dedicato: 3-8 parole, stessa lingua del messaggio utente. Il timeout è 15 secondi; se la chiamata fallisce o il testo non supera la normalizzazione, il gateway usa un fallback deterministico ricavato dal messaggio utente normalizzato e troncato a 80 rune; se la derivazione resta vuota per un primo messaggio non blank (per esempio composto solo da caratteri di controllo), il gateway usa il default finale `Chat`. Usage e costo della chiamata di titolo si sommano al totale del turno. Un errore di lettura o scrittura dello store del titolo chiude il turno con `title_update_failed` prima della risposta normale; con il tool built-in l'errore resta un tool result strutturato e il turno prosegue.

Il titolo vive nella colonna `chats.title` (nullable, max 255) e sullo stream: non entra in `completions` e il trace eventi registra l'evento con payload vuoto, senza toccare i `title` di `agent.delegated`. `restore` non cambia il titolo e `fork` non copia il metadato nel destination, che può generarne uno proprio al primo turno.

## 12. Fake filesystem e Sprite

- subagent legge e scrive wiki, skills e MEMORY.md solo via fake filesystem api (http interna), mai via sql diretta
- se deve eseguire codice, il gateway materializza i file nello Sprite della sessione del subagent, esegue, raccoglie stdout/stderr e li re-inietta come tool result
- lo Sprite è creato alla prima `exec` della sessione e riusato per tutte le `exec` successive: i file scritti in una `exec` restano visibili nelle successive. La persistenza non vale tra subagent diversi né oltre la sessione: per gli artefatti durevoli il subagent usa il fake filesystem api

## 13. Sequenza Go (senza sottoprocessi)

```text
gateway (Go, per chat_id)
  ├── parentLoop (orchestratore)
  │     ├── riceve messages + jwt validato via JWKS
  │     ├── genera o riusa il titolo della chat (chat.title.updated)
  │     ├── chiama LLM orchestratore con tool delegate_task
  │     ├── intercetta tool_call, crea l'istanza child, valida depth/permessi/modello
  │     ├── foreground: wait su childDone
  │     └── background: ritorna running + goroutine wait -> parentQueue synthetic
  ├── childLoops (goroutine, una per delegate_task)
  │     ├── chiama LLM subagent con prompt ricevuto
  │     ├── subagent usa fake filesystem api e Sprite
  │     └── ritorna output -> parent come tool_result o synthetic
  └── parentQueue (channel per chat_id, ascoltato dal parentLoop)
```

Niente `exec.Command` o fork. Solo goroutine + `errgroup` + `context` + channel.

## 14. Cosa non fare in v1

- non implementare modalità `tasks` con TaskList condivisa e loop autonomo (agno) — parti da `coordinate` (leader decide)
- non aggiungere HITL approval gate — tienilo come estensione del tool executor
- non esporre `background` se non ti serve subito — foreground copre 90% dei casi

---

*Pattern: definizione Team alla agno, runtime figlia alla opencode, esecuzione Go con goroutine.*
