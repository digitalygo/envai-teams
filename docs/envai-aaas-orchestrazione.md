# Envai AaaS — orchestrazione orchestratore → subagent

> documento orchestrazione — v1.1 — 25 agosto 2026 — modello chat-only (run rimosso)
> pattern Go ispirato a opencode `task` + team alla agno, per monorepo php+go

## 1. Obiettivo

Definire come l'orchestratore chiama i subagent in Envai AaaS senza sottoprocessi OS, con supporto foreground (bloccante) e background (asincrono con re-iniezione sintetica), stream paralleli per `chat_id`, permessi ristretti e cancellazione propagata.

Stack: Go gateway + container team Go + fake filesystem api + Sprite per sessione di subagent. Niente php nello streaming.

## 2. Concetti

- **team**: definizione salvata su Postgres `{orchestratore, members: [researcher, coder, explore...]}`. Ogni member ha `name`, `system_prompt`, `model` opzionale, `permission` e `mode` (`primary` o `subagent`).
- **chat**: l'unica entità di esecuzione (conversazione). Ogni chat ha `chat_id` (e `workspace_id`). Un turno si apre quando il gateway accetta un messaggio e termina solo con l'evento terminale dell'orchestratore. La catena di delega si ricostruisce da `agent.parent_id` (null per l'orchestratore, valorizzato per il subagent) e serve a calcolare `depth`.
- **delegate_task**: unico tool visto dall'orchestratore. Non è un tool esterno, è intercettato dal gateway.

```
orchestratore (LLM) --tool_call delegate_task--> gateway Go --goroutine--> subagent (LLM)
```

Per il chiamante esterno resta un unico stream SSE per `chat_id`, multiplexato con l'envelope `{v, id, seq, ts, chat_id, turn_id, agent: {instance_id, name, role, parent_id}, type, data}` (vedi agent-team-protocol §4).

## 3. Tool delegate_task

Unico tool esposto all'orchestratore:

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

Istruzioni nel prompt dell'orchestratore (vedi direttive):

- se nessun subagent è adatto, usa i tuoi tool diretti
- una volta delegato non duplicare il lavoro, aspetta il risultato o continua su altro
- il risultato del subagent non è visibile all'utente, devi sintetizzarlo tu
- specifica sempre nel prompt cosa il subagent deve ritornarti

## 4. Foreground (default) — tool sincrono che aspetta

È il caso normale. Sembra un tool lento, ma blocca l'orchestratore fino a che il subagent non finisce.

```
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

```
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

```
child_permission = derive(parent.permission, subagent.permission)
  + deny todowrite se subagent non ha todowrite
  + deny task se subagent non ha task
  + deny primary_tools se configurati
```

Esempio:

- `explore`: readonly — solo grep, glob, list, read, webfetch consentiti. Anche se il parent poteva scrivere, il figlio non può.
- `general`: ricerca complessa, deny todowrite.
- `build`: primario, può tutto.

Così non puoi escalare privilegi delegando.

## 7. Profondità

Contatore `depth` calcolato risalendo la catena `parent_id`:

```
depth = numero di parent fino alla radice
se depth >= subagent_depth (default 1) -> fail:
  "Subagent depth limit reached (1). Increase subagent_depth to allow nested subagents."
```

Default 1 significa: orchestratore -> subagent, non subagent -> subagent. Alza a 2 solo se ti serve catena a due livelli.

## 8. Modello

Se il subagent ha `model` configurato usa quello, altrimenti eredita quello del messaggio parent, altrimenti fallback a default per ruolo (progetto §6.4):

```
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

- `turn.started`, `turn.completed`, `turn.cancelled`, `turn.failed`, `turn.steered`, `ping`
- `agent.started`, `agent.plan`, `agent.text.delta`, `agent.text.done`, `agent.reasoning.delta`, `agent.reasoning.done`, `agent.delegated`, `agent.done`, `agent.failed`
- `agent.tool.start`, `agent.tool.delta`, `agent.tool.complete`, `agent.tool.request`, `agent.tool.result` con discriminatore `kind ∈ {server, client, knowledge, code}`
- `agent.escalate`, `agent.escalation.result`, `approval.request`, `approval.response`, `approval.expire`
- `agent.artifact`, `agent.context.compacting`, `agent.context.compacted`

`turn.completed` e `agent.done` portano `usage` e `cost_usd`. La delega non è un tipo a sé: l'orchestratore emette `agent.delegated` e il child `agent.started`, collegati da `parent_id`.

Il client distingue orchestratore e subagent dal campo `agent` (per `role`), non da stream separati.

## 12. Fake filesystem e Sprite

- subagent legge e scrive wiki, skills e MEMORY.md solo via fake filesystem api (http interna), mai via sql diretta
- se deve eseguire codice, il gateway materializza i file nello Sprite della sessione del subagent, esegue, raccoglie stdout/stderr e li re-inietta come tool result
- lo Sprite è creato alla prima `exec` della sessione e riusato per tutte le `exec` successive: i file scritti in una `exec` restano visibili nelle successive. La persistenza non vale tra subagent diversi né oltre la sessione: per gli artefatti durevoli il subagent usa il fake filesystem api

## 13. Sequenza Go (senza sottoprocessi)

```
gateway (Go, per chat_id)
  ├── parentLoop (orchestratore)
  │     ├── riceve messages + jwt validato via JWKS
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

## 15. Tool generate_image

Oltre a `delegate_task`, il gateway espone `generate_image` come tool `server` con completamento asincrono:

```text
submit all'api immagini del control plane ──▶ sospensione del ramo ──▶ webhook terminale ──▶ ripresa con i percorsi /artifact
```

La chiamata sottomette la generazione a `POST /api/v1/images/generations`, autenticata con la api key del chiamante, con una `webhook_url` costruita su `IMAGE_WEBHOOK_PUBLIC_BASE_URL`, poi il ramo dell'agente si sospende senza bloccare lo stream. Il risveglio avviene quando il control plane consegna il webhook a `POST /api/v1/webhooks/image-generations/{token}`, endpoint non autenticato con capability token a uso singolo. Alla scadenza del timeout il gateway esegue un ultimo status check autenticato con `GET /api/v1/images/generations/{record}` e chiude la tool call. Il risultato porta l'id della generazione e i percorsi `/artifact` delle immagini salvate, una per evento `agent.artifact`.

Permessi: il permesso booleano `generate_image` dell'orchestratore è il tetto, i subagent lo ereditano con la derivazione ristretta di §6 (intersezione parent ∩ child, chiave `generate_image`).

---

*Pattern: definizione Team alla agno, runtime figlia alla opencode, esecuzione Go con goroutine.*
