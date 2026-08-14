# Envai AaaS — agents as a service

> documento di progetto — v0.7 — 9 agosto 2026

## 1. Sommario

Envai AaaS (agents as a service) espone team di agenti AI come servizio API. Il chiamante invoca un workspace tramite `workspace_id` e una chat tramite `chat_id`, e ottiene un team orchestrato che lavora con wiki, skills e memoria scoped al workspace e con capacità di code execution su Fly.io Sprites.

Principi chiave:

- **multi-tenant by workspace**: ogni workspace è isolato, identificato da un id passato dal chiamante. Wiki, skills e `MEMORY.md` sono relative al workspace.
- **chat come unità di concorrenza**: dentro un workspace ogni esecuzione è legata a un `chat_id`. Più chat e più stream possono procedere in parallelo sullo stesso workspace.
- **team, non singolo agente**: ogni richiesta attiva un team con un orchestratore a capo.
- **runtime condiviso per il team**: tutti gli agenti del team girano nello stesso container Go.
- **code execution isolata ed effimera**: tramite Fly.io Sprites, non legata al ciclo di vita del team.
- **filesystem virtuale come api**: gli agenti non vedono un filesystem reale né un db. Usano `fake-filesystem-for-agents` (Go) esposto come api http interna. Il filesystem reale esiste solo dentro gli Sprite ed è effimero, vuoto all'avvio.
- **agenti configurabili dall'utente**: prompt di sistema e configurazioni per agente, gestiti via api, salvati sul backend e richiamati ad ogni esecuzione.
- **esecuzioni solo streaming**: niente endpoint `run` sincrono. Due modalità: compatibile OpenAI `/api/v1/chat/completions` e standard nativo Envai (SSE + websocket uno per `chat_id`). Tutti gli eventi di orchestratore e subagent sono multiplexati sullo stesso stream.
- **control plane ed execution plane separati**: Laravel gestisce controllo, configurazione e fatturazione. Go gestisce esecuzione e streaming senza far passare i byte da php.
- **auth con jwt a scadenza lunga**: le api key create in dashboard sono jwt con scadenza configurabile (fino a mai), validate da Go via JWKS senza chiamare Laravel per ogni chunk.

---

## 2. Obiettivo e posizionamento

### 2.1 Problema
Costruire agenti utili richiede orchestrare tool, memoria, conoscenza e codice in modo ripetibile e isolato per utente e progetto. Le soluzioni attuali confondono stato globale e stato per utente, rendono difficile personalizzare i singoli agenti, non offrono esecuzione di codice isolata e sicura né osservabilità su cosa fa ogni agente del team.

### 2.2 Soluzione
Envai AaaS fornisce un runtime dove:

1. il chiamante crea o seleziona un workspace (`workspace_id`) e una chat (`chat_id`)
2. invoca il team collegato alla chat tramite un endpoint streaming autenticato con jwt
3. il team opera su wiki, skills e memoria del workspace tramite fake filesystem api e, quando serve, scrive ed esegue codice in Sprite effimeri
4. il chiamante riceve in streaming tutti gli eventi di tutti gli agenti via SSE o websocket

### 2.3 Non obiettivi (v0.1)
- marketplace pubblico di skills
- esecuzione su infrastruttura diversa da Fly.io

---

## 3. Architettura di alto livello

```
                         edge proxy (Caddy / Traefik / Fly proxy)
                         TLS + rate limiting + routing per path
                                                 |
                 +------------------------------+------------------------------+
                 |                                                             |
           /api/v1/api-keys                          /api/v1/chat/completions
           /api/v1/agents                            /api/v1/completions/native
           /api/v1/teams                             /api/v1/completions/native/ws
           /api/v1/workspaces                        (uno per chat_id)
           /api/v1/models  ──────────> Laravel       ──────────> Go gateway
           /api/v1/memory               (control plane)          (execution plane)
           /.well-known/jwks.json                          |
                                                          |  container team (Go)
                                                          +--> orchestratore + subagent
                                                          |         |
                                                          |         +--> fake filesystem Go (api http interna, non db)
                                                          |         +--> Fly.io Sprites (effimero, solo exec)
                                                          |
                                                          +--> Postgres condiviso (unico db, due ruoli)
                                                          +--> Redis (JWKS cache + jti denylist)
```

- **Laravel (control plane)**: CRUD `agents` / `teams` / `workspaces` / `chats` / `memory` / `wiki` / `skills`, gestione api key, `GET /api/v1/models` (LLM + team come modelli), dashboard, fatturazione per completion, JWKS. Non tocca mai i byte dello stream.
- **Go gateway (execution plane)**: `POST /api/v1/chat/completions` (SSE compatibile OpenAI), `POST /api/v1/completions/native` (SSE), `WS /api/v1/completions/native/ws` (uno per `chat_id`). Multiplexa orchestratore e subagent, gestisce heartbeat, `cancel` e `send_input`, calcola usage per pricing per completion, scrive su Postgres solo metadata senza contenuto.
- **fake filesystem Go**: servizio http interno al container team, consumato dagli agenti come api. Non è una vista sul db.
- **Sprite Fly.io**: solo code execution, vuoti all'avvio, effimeri.

### 3.1 Container del team

- **tutti gli agenti del team girano nello stesso container Go**. Orchestratore e membri condividono lo stesso processo e contesto, cosa che semplifica coordinamento e scambio di stato.
- Il container non espone un filesystem reale agli agenti. L'interazione con i file passa dall'api del fake filesystem.

### 3.2 Workspace e chat

- `workspace_id` è la chiave di isolamento per wiki, skills e `MEMORY.md`. Due workspace diversi non vedono mai i dati dell'altro.
- `chat_id` distingue le conversazioni dentro un workspace. Ogni completion e stream appartiene a una chat (`workspace_id` + `chat_id`).
- **stream paralleli**: più chat, e più completion, possono essere attive contemporaneamente sullo stesso workspace. Il websocket è uno per `chat_id`.
- Il workspace e la chat possono essere creati esplicitamente via api o implicitamente alla prima chiamata.
- Il workspace possiede lo stato wiki, skills e `MEMORY.md`, non un team. Il backend mantiene lo storico `workspace_id / chat_id -> completions`.

### 3.3 Sprite — cosa sono e cosa non sono

- Gli Sprite sono **ambienti effimeri per code execution**, non lo storage del workspace.
- **Non è garantito che lo Sprite sia lo stesso per tutto il team né che sopravviva a fine sessione**: può essere creato per una singola esecuzione, riutilizzato se disponibile, e distrutto alla fine. Il team non deve assumere persistenza dello Sprite.
- Il filesystem reale esiste **solo dentro lo Sprite**, è **vuoto all'avvio** (non vengono caricati file dell'utente) e serve solo a scrivere ed eseguire codice durante il task.
- Wiki, skills e `MEMORY.md` **non vivono sullo Sprite**: vivono sul backend e sono accessibili agli agenti tramite l'api del fake filesystem.

---

## 4. Componenti

### 4.1 Runtime agenti

| componente | descrizione |
|---|---|
| **orchestratore** | agente capo-team in Go. Riceve goal + `workspace_id` + `chat_id` + context, pianifica, delega ai membri, aggrega i risultati, gestisce errori e retry. Unico punto che decide quando il lavoro è concluso. |
| **agenti membri** | agenti specializzati (es. researcher, coder, reviewer) in Go. Girano nello stesso container dell'orchestratore. |
| **tool comuni** | code execution via Sprite, lettura wiki/skills, lettura e scrittura `MEMORY.md`, uso del fake filesystem via api. |

Tutti gli agenti del team:

- possono **eseguire codice** tramite Fly.io Sprites
- possono **leggere la wiki** del workspace (wikillm) via fake filesystem api
- possono **leggere e usare le skills** del workspace via fake filesystem api
- possono **leggere e modificare `MEMORY.md`** del workspace via fake filesystem api

**Scrittura conoscenza — regole specifiche:**

- **skills**: solo agenti predisposti (`can_write_knowledge = true`, tipicamente agenti curatori) possono creare o modificare skills.
- **wiki**: solo l'agente dedicato all'aggiornamento wiki, in sessione asincrona, può modificare la wiki. L'orchestratore può scrivere sulla wiki ma **solo riassunti generati**, mai `index` e `log` (gestiti esclusivamente dal wiki-updater asincrono).

### 4.2 Code execution — Fly.io Sprites

Ruolo: sandbox effimera per eseguire codice prodotto dagli agenti.

Caratteristiche:

- ambiente isolato (microVM), creato on demand, **effimero**
- filesystem reale ma **vuoto e temporaneo**: non contiene file dell'utente all'avvio, viene popolato solo con il codice che l'agente decide di scrivere ed eseguire
- al termine dell'esecuzione lo Sprite può essere distrutto senza perdita di stato del workspace, perché lo stato rilevante è sul backend
- il backend Go si occupa di creare, eventualmente riusare se disponibile, e distruggere lo Sprite

Flusso:

1. agente richiede `exec(code, language, timeout)` e, se necessario, scrive file nello Sprite
2. Go alloca (o riusa) uno Sprite ed esegue il codice
3. lo Sprite restituisce stdout, stderr, exit code ed eventuali file prodotti
4. l'agente usa l'output per il passo successivo. Se serve persistere un artefatto, lo salva tramite api del backend, non affidandosi allo Sprite

> Nota: non assumere che due `exec` consecutive avvengano sullo stesso Sprite né che file scritti in uno Sprite siano visibili nel successivo.

**Costi Fly.io — documentazione:**

- Modello a consumo reale quando lo Sprite è attivo (sleep quando inattivo, nessun costo). Fatturazione al secondo per CPU e RAM, più storage hot e cold. Tariffe pubbliche (giugno 2026, verificate su sprites.dev e community): CPU circa $0.07 per CPU-hour, RAM circa $0.04375 per GB-hour, hot storage circa $0.000683 per GB-hour, cold circa $0.000027 per GB-hour. Piani a livelli ($20–$2000 al mese) regolano il numero massimo di Sprite attivi in parallelo e includono un credito di consumo. Oltre il credito si paga a consumo standard.
- **Nessun costo per singola esecuzione esposto da Fly.io**: non esiste un endpoint billing ufficiale che restituisca `cost` per singolo Sprite o run. La dashboard espone Cost Explorer e preview invoice (`/dashboard/{org}/billing/invoices/upcoming`), ma la community segnala che non c'è api REST billing supportata. Il campo GraphQL `organization.billables` è stato rimosso. Le uniche alternative esistenti sono scraping dashboard o api GraphQL non ufficiale, entrambe sconsigliate.
- **Implicazione per Envai**: il costo per completion va **calcolato da Envai** come `durata Sprite × tariffe` (CPU, RAM, storage effettivi) + costo token LLM + costo tool esterni, aggregato in `completion.done.usage` e fatturazione per `completion_id`. Non si può delegare a Fly.io un `cost` per run affidabile.

### 4.3 Filesystem — `fake-filesystem-for-agents` come api

- Libreria: `digitalygo/fake-filesystem-for-agents`, implementata in Go ed esposta come **api http interna** al container team.
- Gli agenti **non hanno accesso a un filesystem reale e non leggono direttamente un db**. Tutte le operazioni su file (crea, leggi, scrivi, lista directory) passano dall'api del fake filesystem.
- L'api del fake filesystem è l'unica interfaccia file vista dagli agenti. Internamente può persistere su Postgres o storage del backend, ma per gli agenti è solo un'api. Questo mantiene disaccoppiamento tra runtime agenti e storage.
- Quando l'agente deve davvero eseguire codice, il contenuto rilevante viene materializzato nello Sprite effimero, eseguito e poi scartato.
- Vantaggi: determinismo, facilità di mock e test, nessun rischio di leak tra workspace, nessun file utente esposto di default.

### 4.4 Wiki LLM (wikillm)

- Knowledge base in markdown, organizzata come wiki interconnessa **per workspace**.
- Letta da tutti gli agenti del workspace tramite fake filesystem api, scritta solo dal wiki-updater asincrono (orchestratore solo riassunti, mai index e log).
- **Accesso**: solo via fake filesystem api, non via query diretta al db da parte degli agenti.
- Casi d'uso: documentazione di dominio, decisioni, glossario, procedure del workspace.

### 4.5 Skills

- Unità di conoscenza procedurale riusabile (es. `skill: code-review`, `skill: research-paper`).
- Ogni skill è un pacchetto con `SKILL.md` + eventuali references, templates e scripts.
- **Scope workspace**: lo stesso nome skill può avere contenuti diversi in workspace diversi (`workspace_id` come namespace).
- Tutti gli agenti possono caricare ed eseguire una skill del workspace via fake filesystem api, solo i curatori possono crearla o modificarla.
- **Accesso**: solo via fake filesystem api.

### 4.6 MEMORY.md

- Memoria a lungo termine del workspace in markdown.
- Letta e scritta da tutti gli agenti del team via fake filesystem api.
- Contiene fatti durevoli: preferenze utente, convenzioni del workspace, stato del progetto.
- Aggiornata incrementalmente durante e a fine sessione.
- **Storage**: backend, scoped a `workspace_id`, esposta solo via fake filesystem api.

Regole:

- fatti compatti e durevoli, non log di sessione
- niente dati temporanei con scadenza inferiore a 7 giorni, quelli restano nel transcript della completion
- **nessun formato a sezioni imposto**: l'agente organizza `MEMORY.md` liberamente, come fa Hermes
- **cap di 12k caratteri**: se l'agente lo supera, deve potare autonomamente con **priorità ai fatti recenti**, rimuovendo quelli obsoleti o meno rilevanti. Se un'informazione resta utile ma non entra nel cap, l'agente può, se lo ritiene opportuno, riversarla nella wiki tramite l'operazione dedicata.

---

## 5. Team e orchestrazione

### 5.1 Perché un team

Un singolo agente generalista degrada con task complessi. Un team con orchestratore permette parallelismo, specializzazione e controllo qualità con reviewer dedicato. L'orchestratore usa solo gli agenti che gli servono per il task, per questo non è previsto un limite fisso al numero di agenti per team.

### 5.2 Ruolo dell'orchestratore

- riceve goal sotto forma di messaggi + `workspace_id` + `chat_id` + context dal chiamante
- carica la configurazione del team della chat (da `chat.team_id` o default di piattaforma, letta da Go direttamente su Postgres, vedi §6.5)
- costruisce il piano, assegna task ai membri
- monitora avanzamento, gestisce fallimenti, decide quando chiudere
- sintetizza output finale come fosse la risposta del modello principale

Gli agenti membri non comunicano direttamente con il chiamante, solo con l'orchestratore e tra loro via contesto condiviso nel container e via fake filesystem api se devono scambiarsi file virtuali. Tutti i loro eventi sono comunque inoltrati al chiamante tramite lo stream.

### 5.3 Ciclo di vita di una sessione streaming

1. chiamante apre uno stream (`POST /api/v1/chat/completions` con `stream: true`, oppure `POST /api/v1/completions/native`, oppure websocket) passando `workspace_id` + `chat_id` e jwt
2. Go valida il jwt via JWKS (vedi §8), verifica `workspace_id` e `chat_id`, carica la configurazione del team della chat e lo stato workspace esposto via fake filesystem api
3. bootstrap del team nello stesso container Go (più stream e chat parallele possibili sullo stesso workspace)
4. orchestratore pianifica ed esegue. Gli agenti leggono wiki, skills e memory via fake filesystem api. Ogni token, tool call e risultato viene emesso come evento sullo stream
5. quando serve eseguire codice: scrittura su Sprite effimero, esecuzione, raccolta output, evento sullo stream. Nessuna assunzione di persistenza dello Sprite
6. orchestratore emette il completamento finale. Go salva su Postgres solo metadata senza contenuto e chiude lo stream con `data: [DONE]` (SSE) o frame `done` (websocket). Se agenti curatori hanno aggiornato wiki, skills o memory, Go persiste le modifiche tramite fake filesystem api

Non esiste polling su `GET /runs/{id}`. Lo stato si osserva solo dallo stream. Per storico, il backend espone endpoint di lettura metadata completions (vedi §6.2).

---

## 6. Personalizzazione agenti per utente

### 6.1 Modello dati

Ogni utente può configurare i propri agenti. Le configurazioni sono salvate sul backend Laravel e lette da Go direttamente su Postgres condiviso ad ogni esecuzione.

Entità:

- **user** — proprietario delle configurazioni
- **agent_definition** — template di un agente: `name`, `role`, `system_prompt`, `model`, `tools_enabled`, `can_write_knowledge`, `max_iterations`
- **team_definition** — collezione di `agent_definitions` + `orchestrator_definition`
- **workspace** — istanza con `workspace_id`, `user_id`; possiede lo stato wiki, skills e `MEMORY.md`, non un team
- **chat** — istanza con `id` `cht_<ulid>`, `workspace_id`, `user_id` e `team_id` nullable
- **api_key** — jwt a scadenza configurabile, con `jti`, `kid`, `scopes` e `exp`

`chats.team_id` ha ora la foreign key verso `teams` con validazione in creazione chat: il team deve esistere e appartenere al proprietario della chat (422 altrimenti), come implementato dal task Team M3. Quando `team_id` è null, al runtime Go si usa il team default di piattaforma (vedi §6.5). Non esiste override del team per singola completion.

Lo stato wiki, skills e `MEMORY.md` è collegato al workspace, non allo Sprite, ed è esposto solo via fake filesystem api.

### 6.2 Api dedicate

```
# gestione api key (dashboard)
POST   /api/v1/api-keys                  — crea api key (name, scopes, expires_at a scelta, fino a mai)
GET    /api/v1/api-keys                  — lista chiavi (solo metadata, mai il jwt in chiaro)
DELETE /api/v1/api-keys/{key_id}         — revoca (scrive jti in denylist Redis)
GET    /.well-known/jwks.json            — chiavi pubbliche per validazione jwt (kid, rotazione)

# gestione definizioni agente (Laravel)
POST   /api/v1/agents                    — crea o aggiorna definizione
GET    /api/v1/agents                    — lista definizioni utente
GET    /api/v1/agents/{agent_id}
DELETE /api/v1/agents/{agent_id}

# gestione team (Laravel)
POST   /api/v1/teams                     — crea team da lista agent_ids + orchestratore
GET    /api/v1/teams
GET    /api/v1/teams/{team_id}
PUT    /api/v1/teams/{team_id}

# gestione workspace e chat (Laravel)
POST   /api/v1/workspaces                — crea workspace (assegna id; nessun team, lo stato wiki/skills/memory è del workspace)
GET    /api/v1/workspaces
GET    /api/v1/workspaces/{workspace_id}
PUT    /api/v1/workspaces/{workspace_id} — aggiorna configurazione (nessun team)
POST   /api/v1/workspaces/{workspace_id}/chats — crea chat (`cht_<ulid>`, seleziona `team_id`)
GET    /api/v1/workspaces/{workspace_id}/chats
GET    /api/v1/workspaces/{workspace_id}/chats/{chat_id}

# modelli (ricicla Envai model list, esteso)
GET    /api/v1/models                    — lista modelli LLM + team come modelli (vedi §6.4 e §7.1)

# esecuzione — solo su Go gateway, nessun endpoint run sincrono (vedi §6.4 e §7)
POST   /api/v1/chat/completions          — standard OpenAI compatibile (streaming, richiede workspace_id + chat_id)
POST   /api/v1/completions/native        — standard nativo Envai (SSE, richiede workspace_id + chat_id)
WS     /api/v1/completions/native/ws     — standard nativo Envai (websocket, uno per chat_id)

# storico e stato (lettura metadata, senza contenuto)
GET    /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions
GET    /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions/{completion_id}
GET    /api/v1/workspaces/{workspace_id}/memory
PUT    /api/v1/workspaces/{workspace_id}/memory

# conoscenza (alternativa a modifica diretta via agenti curatori, Laravel)
GET    /api/v1/workspaces/{workspace_id}/wiki
PUT    /api/v1/workspaces/{workspace_id}/wiki/{page}
GET    /api/v1/workspaces/{workspace_id}/skills
PUT    /api/v1/workspaces/{workspace_id}/skills/{skill}
```

L'edge proxy instrada le richieste per path: `/api/v1/api-keys`, `/api/v1/agents`, `/api/v1/teams`, `/api/v1/workspaces`, `/api/v1/models`, `/api/v1/memory`, `/api/v1/wiki`, `/api/v1/skills` verso Laravel, `/api/v1/chat/completions` e `/api/v1/completions/native*` verso Go. I path legacy `/v1` non sono alias supportati e non ricevono redirect.

La chat seleziona il team alla creazione (`team_id` su `POST /api/v1/workspaces/{workspace_id}/chats`); il workspace possiede lo stato, non il team. Nel codice Laravel le route sono registrate nel gruppo `v1` di `routes/api.php` e il prefisso applicativo `/api` le espone come `/api/v1`.

### 6.3 Configurazione agente — campi

```json
{
  "id": "agt_...",
  "name": "researcher",
  "role": "leaf",
  "system_prompt": "Sei un researcher...",
  "model": "anthropic/claude-sonnet-4",
  "tools": ["read_wiki", "use_skill", "code_execution", "web_search"],
  "can_write_knowledge": false,
  "config": {
    "temperature": 0.3,
    "timeout_seconds": 300
  }
}
```

> `max_tokens` non è esposto nella configurazione agente. Il limite di output, se necessario, è gestito a livello di completion o stream o di policy globale, non come parametro per singolo agente.

L'orchestratore ha `role: orchestrator` e `can_write_knowledge` a discrezione dell'utente. Il campo `model` in `agent_definition` è opzionale: se omesso si usa il default di piattaforma per quel ruolo (vedi §6.4).

### 6.4 Modelli — default, override e deprecazione

Si ricicla `GET /api/v1/models` di Envai (lista modelli disponibili). La piattaforma definisce due default:

- **default per agente** (orchestratore): usato quando nessun modello è specificato
- **default per subagent** (leaf): usato per i membri quando non specificato

Regola di risoluzione del modello per ogni agente ad ogni completion:

1. se il chiamante specifica un modello **nella richiesta di completion** e quel modello è ancora disponibile (non deprecato o rimosso) si usa quello
2. altrimenti se l'`agent_definition` ha un `model` configurato e quel modello è ancora disponibile si usa quello
3. altrimenti si usa il default per quel ruolo (orchestratore o subagent)

Se un modello richiesto (da config o da chiamata) non è più disponibile, si fa fallback silenzioso al default del ruolo e l'evento `completion.started` riporta il modello effettivamente usato. Il chiamante può scoprire i modelli disponibili e i default correnti via `GET /api/v1/models`.

**Team nel catalogo `GET /api/v1/models`**: oltre ai modelli LLM, `GET /api/v1/models` lista anche i team configurati dall'utente come voci di catalogo (es. `envai-team-default`, `team_01j...`). La selezione del team avviene alla creazione della chat (`POST /api/v1/workspaces/{workspace_id}/chats` con `team_id`); al runtime Go risolve il team da `chat.team_id` con fallback al default di piattaforma quando è null. Non esiste override del team per singola completion.

**Deprecazione modelli**: a differenza di Envai interno, con le api pubbliche non si può deprecare subito un modello. Regola: **1 anno dopo l'uscita (release date) il modello viene deprecato** (annuncio + periodo di sunset), poi rimosso. Durante il periodo di deprecazione resta utilizzabile ma `GET /api/v1/models` lo segnala come `deprecated: true` con `sunset_at`.

### 6.5 Risoluzione al runtime e db condiviso

Go non chiama Laravel per caricare la configurazione al path caldo. Legge direttamente su Postgres condiviso con un ruolo limitato.

Ad ogni richiesta di completamento (qualsiasi dei tre trasporti), Go:

1. valida il jwt via JWKS + Redis denylist (vedi §8), autorizza `workspace_id` + `chat_id` contro gli scopes del jwt
2. carica la chat e risolve il team con `SELECT` su `chats`: usa il `team_id` persistito sulla chat e, se è null, il team default di piattaforma. Nessun override del team per singola completion
3. per ogni `agent_definition` risolve prompt, modello secondo §6.4 e tool effettivi con `SELECT` su `teams`, `team_agents` e `agent_definitions`
4. inizializza il fake filesystem api con wiki, skills e `MEMORY.md` del workspace
5. inietta la configurazione nel container del team e avvia lo stream di eventi. Più chat e stream in parallelo sono possibili sullo stesso workspace

A fine completion Go scrive su Postgres **solo metadata senza contenuto** (vedi §11) e, se agenti curatori hanno modificato wiki, skills o memory, persiste le modifiche via fake filesystem api. Laravel resta owner delle migration. Go non esegue mai migrate, usa solo `SELECT` e `INSERT` o `UPDATE` con utente limitato e `PgBouncer`.

---

## 7. Interfaccia di esecuzione — streaming

Tutte le esecuzioni sono streaming. Non esiste modalità sincrona non streaming: anche `stream: false` su `/api/v1/chat/completions` è supportato solo come aggregazione finale degli stessi eventi, ed è sconsigliato se serve osservabilità.

### 7.1 Endpoint compatibile OpenAI — `POST /api/v1/chat/completions` (Go)

Compatibilità intenzionale con lo standard OpenAI Chat Completions, così i client esistenti (SDK OpenAI, LangChain, Vercel AI SDK) funzionano senza modifiche se non per l'aggiunta di `workspace_id` e `chat_id`.

La compatibilità riguarda schema, body e formato SSE, non il path: il client
deve configurare la base URL su `/api/v1`. Il path OpenAI standard `/v1` non è
servito da Envai e non riceve redirect.

**Richiesta** — identica a OpenAI, con campi aggiuntivi:

```json
{
  "model": "anthropic/claude-sonnet-4",
  "messages": [
    { "role": "system", "content": "Sei un assistente..." },
    { "role": "user", "content": "Analizza questo dataset..." }
  ],
  "stream": true,
  "workspace_id": "wsp_01j...",
  "chat_id": "cht_01j..."
}
```

- `workspace_id` (obbligatorio): seleziona lo stato (wiki, skills, memory) del workspace. Il workspace non possiede un team.
- `chat_id` (obbligatorio): identifica la chat dentro il workspace (`cht_<ulid>`). Più chat possono avere stream attivi in parallelo sullo stesso workspace.
- Nessun `team_id` nella richiesta: il team è risolto dal runtime da `chat.team_id`, con fallback al default di piattaforma quando è null (vedi §6.5). Non esiste override del team per singola completion.
- `model` indica il modello LLM dell'orchestratore; i team sono selezionati alla creazione della chat, non per completion (vedi §6.4). I modelli dei subagent restano quelli configurati nelle `agent_definitions` con fallback a default per subagent (vedi §6.4).
- `stream: true` è la modalità raccomandata e unica che mostra tutti gli eventi. `stream: false` restituisce solo la risposta finale aggregata.

**Risposta streaming (SSE)** — `Content-Type: text/event-stream`:

```
data: {"id":"chatcmpl_...","object":"chat.completion.chunk","created":...,"model":"anthropic/claude-sonnet-4","choices":[{"index":0,"delta":{"role":"assistant","content":"Sto analizzando..."},"finish_reason":null}],"envai":{"agent_id":"agt_orchestrator","agent_name":"orchestrator","agent_role":"orchestrator"}}
data: {"id":"chatcmpl_...","object":"chat.completion.chunk","created":...,"model":"anthropic/claude-sonnet-4","choices":[{"index":0,"delta":{"content":" delegando al researcher..."},"finish_reason":null}],"envai":{"agent_id":"agt_orchestrator","agent_role":"orchestrator"}}
data: {"id":"chatcmpl_...","object":"chat.completion.chunk","created":...,"model":"anthropic/claude-sonnet-4","choices":[{"index":0,"delta":{"content":"Dati estratti: ..."},"finish_reason":null}],"envai":{"agent_id":"agt_researcher","agent_name":"researcher","agent_role":"leaf"}}
...
data: {"id":"chatcmpl_...","object":"chat.completion.chunk","created":...,"model":"anthropic/claude-sonnet-4","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":...,"completion_tokens":...,"total_tokens":...}}
data: [DONE]
```

Regole:

- Ogni `data:` è un `chat.completion.chunk` valido OpenAI. Client che ignorano campi extra funzionano comunque.
- Il campo aggiuntivo `envai` identifica **quale agente ha prodotto quel chunk** (`agent_id`, `agent_name`, `agent_role`). Senza questo campo non sarebbe possibile distinguere orchestratore e subagent.
- **Tutti gli agenti streammano sullo stesso SSE**: i delta di orchestratore e subagent sono multiplexati in ordine temporale. L'orchestratore tipicamente apre e chiude lo stream, i subagent emettono blocchi intermedi.
- Tool call: quando un agente invoca un tool, viene emesso un chunk con `delta.tool_calls` standard OpenAI, con `envai.agent_id` che indica chi ha chiamato il tool.
- Errori: emessi come `data: {"object":"error", ...}` prima di `[DONE]`.

**Risposta non streaming** (`stream: false`):

```json
{
  "id": "chatcmpl_...",
  "object": "chat.completion",
  "created": 1234567890,
  "model": "anthropic/claude-sonnet-4",
  "choices": [{ "index": 0, "message": { "role": "assistant", "content": "Risultato finale..." }, "finish_reason": "stop" }],
  "usage": { "prompt_tokens": 120, "completion_tokens": 450, "total_tokens": 570 }
}
```

### 7.2 Standard nativo Envai — `POST /api/v1/completions/native` (SSE) e `WS /api/v1/completions/native/ws` (websocket, Go)

Standard proprietario che mostra **tutto quello che fanno gli agenti**, non solo i token. Pensato per UI che vogliono timeline completa, debug e controllo fine.

#### 7.2.1 Quando usarlo

- Serve vedere tool call, code execution, letture e scritture wiki, skills e memory, deleghe tra orchestratore e subagent
- Serve controllo bidirezionale (annullare, inviare input a metà esecuzione)
- Il client non è vincolato alla compatibilità OpenAI

#### 7.2.2 Modello eventi

Tutti gli eventi condividono un envelope:

```json
{
  "id": "evt_01j...",
  "type": "agent.delta",
  "timestamp": "2026-08-09T10:00:00.123Z",
  "workspace_id": "wsp_01j...",
  "chat_id": "cht_01j...",
  "completion_id": "cmpl_01j...",
  "agent": { "id": "agt_01j...", "name": "researcher", "role": "leaf" },
  "payload": { "... tipo-specifico ..." }
}
```

Tipi definiti (estendibili):

| type | payload | descrizione |
|---|---|---|
| `completion.started` | `{ model, team_id, chat_id }` | esecuzione avviata (`team_id` è il team risolto da `chat.team_id` o default di piattaforma) |
| `orchestrator.plan` | `{ plan_markdown, steps: [{agent, goal}] }` | piano dell'orchestratore |
| `orchestrator.delegate` | `{ to_agent_id, task, inputs }` | delega a subagent |
| `agent.started` | `{ goal }` | subagent o orchestratore inizia un task |
| `agent.delta` | `{ text }` | token di testo |
| `agent.reasoning` | `{ text }` | reasoning o thinking se il modello lo espone |
| `agent.tool_call` | `{ tool, name, arguments, call_id }` | invocazione tool (code_execution, read_wiki, use_skill, web_search, fake_fs_*) |
| `agent.tool_result` | `{ call_id, output, is_error, exit_code }` | risultato tool |
| `agent.code_execution` | `{ language, code, stdout, stderr, exit_code, sprite_id }` | scorciatoia per code_execution |
| `agent.wiki_read` / `agent.wiki_write` | `{ page, content }` | accesso wiki via fake filesystem api |
| `agent.skill_use` / `agent.skill_write` | `{ skill, action }` | uso o scrittura skill via fake filesystem api |
| `agent.memory_read` / `agent.memory_write` | `{ diff }` | accesso MEMORY.md via fake filesystem api |
| `agent.done` | `{ summary }` | agente ha finito il suo task |
| `orchestrator.done` | `{ final_message }` | orchestratore chiude, contiene il messaggio finale utente visibile |
| `completion.done` | `{ usage, cost_cents, finish_reason }` | chiusura stream, usage e costo aggregati per completion |
| `completion.error` | `{ code, message, agent_id }` | errore fatale o di un agente |
| `ping` | `{}` | heartbeat |

`usage` e `cost_cents` in `completion.done` sono aggregati per completion: token LLM + tempo Sprite (durata × tariffe §4.2) + tool. Vedi §11.

Tutti gli eventi di tutti gli agenti sono emessi sullo stesso stream in ordine temporale.

#### 7.2.3 Trasporto SSE — `POST /api/v1/completions/native` (Go)

Richiesta:

```json
{
  "workspace_id": "wsp_01j...",
  "chat_id": "cht_01j...",
  "input": {
    "messages": [
      { "role": "user", "content": "Analizza questo dataset..." }
    ],
    "context": { "any": "json" }
  },
  "stream_options": { "include_usage": true }
}
```

Risposta: `Content-Type: text/event-stream`, ogni riga `data: <event_json>` con gli eventi sopra, chiusura con `data: [DONE]`.

#### 7.2.4 Trasporto websocket — `WS /api/v1/completions/native/ws` (uno per `chat_id`)

Stessi eventi di §7.2.2, ma su websocket per interazione bidirezionale e minore overhead.

**Connessione:**

```
GET /api/v1/completions/native/ws
Authorization: Bearer <jwt>
```

Autenticazione anche via `Sec-WebSocket-Protocol` o query `?token=` se il client non può impostare header.

**Client -> server (JSON per frame):**

```json
{ "type": "start", "workspace_id": "wsp_...", "chat_id": "cht_...", "input": { "messages": [...] } }
{ "type": "cancel" }
{ "type": "send_input", "message": { "role": "user", "content": "continua con..." } }
{ "type": "ping" }
```

**Server -> client (un frame per evento):**

```json
{ "id": "evt_1", "type": "completion.started", ... }
{ "id": "evt_2", "type": "orchestrator.plan", ... }
...
{ "id": "evt_9", "type": "completion.done", "payload": { "usage": {...}, "cost_cents": 42, "finish_reason": "stop" } }
```

Caratteristiche websocket:

- **uno per `chat_id`**: un websocket è legato a una chat (`workspace_id` + `chat_id`). Più chat = più socket in parallelo, anche sullo stesso workspace.
- bidirezionale: il client può inviare `cancel` o `send_input` mentre lo stream è aperto
- un websocket = una completion attiva per quella chat. Per una nuova completion nella stessa chat: inviare un nuovo `start` sullo stesso socket dopo `completion.done` o aprire un nuovo socket, documentare una delle due come canonica
- heartbeat `ping` e `pong` ogni 20 secondi
- chiusura: server invia `completion.done` o `completion.error` poi chiude con code `1000`

#### 7.2.5 Confronto tra i tre trasporti

|  | OpenAI SSE | Native SSE | Native WS |
|---|---|---|---|
| endpoint | `POST /api/v1/chat/completions` (+ `workspace_id`/`chat_id`) | `POST /api/v1/completions/native` (+ `workspace_id`/`chat_id`) | `WS /api/v1/completions/native/ws` (uno per `chat_id`) |
| gateway | Go | Go | Go |
| compatibilità | SDK OpenAI esistenti | client Envai | client Envai realtime |
| cosa si vede | token di tutti gli agenti + tool_calls standard | tutto (token, tool, wiki, memory, code, deleghe) | tutto, come native SSE |
| bidirezionale | no | no (cancel via abort HTTP) | sì (cancel, send_input) |
| multiplex agenti | via `envai.agent_*` su chunk | via `agent` su ogni evento | via `agent` su ogni frame |

---

## 8. Infrastruttura e auth

### 8.1 Edge e routing

Un edge proxy (Caddy, Traefik o Fly proxy) termina TLS, applica rate limiting e instrada per path:

- `/api/v1/api-keys`, `/api/v1/agents`, `/api/v1/teams`, `/api/v1/workspaces`, `/api/v1/models`, `/api/v1/memory`, `/api/v1/wiki`, `/api/v1/skills`, `/.well-known/jwks.json` verso Laravel (control plane)
- `/api/v1/chat/completions`, `/api/v1/completions/native`, `/api/v1/completions/native/ws` verso Go gateway (execution plane)

I path legacy `/v1` non sono alias supportati: non vengono instradati né
ricevono redirect, in particolare per POST e stream.

Lo stream non passa mai da php. Laravel non tiene connessioni SSE o websocket aperte.

### 8.2 Api key come jwt a scadenza lunga

Le api key che il chiamante usa da altri programmi sono jwt, create dalla dashboard Laravel:

- `POST /api/v1/api-keys` con `name`, capability `scopes`, `expires_at` a scelta (30 giorni, 90 giorni, 1 anno, mai). Se `expires_at` è mai, il jwt non ha `exp` e vale fino a revoca. La chiave non contiene workspace o chat: può essere emessa prima che esistano e può creare/usare quelli futuri del suo proprietario.
- Laravel genera jwt firmato `EdDSA`:

  ```
  header: { "alg": "EdDSA", "kid": "sig_01j..." }
  payload: { "sub": "usr_...", "jti": "key_01j...", "scopes": ["completions:write"], "iat": ..., "exp": ... }
  ```

  Risposta: `envai_sk_01j...<jwt>` mostrato una volta sola. Su Postgres Laravel salva `jti`, hash del jwt, `kid`, `expires_at`, `revoked_at`, owner `user_id`, `name` e `scopes`; il plaintext non viene mai persistito.
- Laravel espone `GET /.well-known/jwks.json` con chiavi pubbliche e `kid` per rotazione.
- `DELETE /api/v1/api-keys/{key_id}` revoca la chiave: Laravel imposta `revoked_at` e scrive `jti` nella denylist Redis.

L'utente può creare più chiavi con scadenze e scopes diversi, come ritiene meglio.

### 8.3 Validazione su Go senza chiamare Laravel per ogni chunk

Il client chiama direttamente Go con:

```
POST /api/v1/chat/completions
Authorization: Bearer <jwt>
```

e `workspace_id` + `chat_id` nel body.

Go valida **localmente** senza http verso Laravel per ogni richiesta:

1. verifica firma via JWKS in cache (refresh ogni 5 minuti, kid per rotazione)
2. verifica `exp` se presente
3. verifica revoca: lookup `jti` in Redis denylist (scritta da Laravel alla revoca, cache locale dei soli verdetti positivi per circa 10 secondi su Go). Così una chiave revocata smette di funzionare subito anche se il jwt è lungo
4. verifica il capability scope richiesto
5. legge Postgres con il ruolo Go: verifica che la api key attiva identificata da `jti` appartenga a `sub`, che il `workspace_id` appartenga a `sub` e che il `chat_id` appartenga al workspace richiesto

I claim non contengono workspace/chat: una chiave lunga può essere creata prima che esistano e creare/usare nuovi workspace del suo proprietario. Se valido, Go procede con §6.5 (lettura team e agenti da Postgres, inizializzazione fake filesystem api, avvio stream). L'unico stato condiviso tra Laravel e Go per l'auth è la denylist Redis dei `jti` revocati, il JWKS e il database consultato da Go al handshake. Go non fa introspection HTTP per ogni chunk.

---

## 9. Isolamento e sicurezza

| livello | meccanismo |
|---|---|
| tra workspace | isolamento logico per `workspace_id` su Postgres e storage + validazione su ogni chiamata. Wiki, skills e memory mai condivise tra workspace |
| tra chat | isolamento per `chat_id` dentro il workspace. Stream paralleli per chat diverse |
| tra team | container diversi per team diversi |
| dentro il team | stesso container Go: fiducia reciproca, coordinamento via memoria condivisa e fake filesystem api |
| code execution | sandbox Sprite effimera (rete limitata, timeout, limiti risorse), nessun file utente precaricato |
| scrittura conoscenza | skills: solo agenti `can_write_knowledge`. Wiki: solo agente wiki-updater asincrono (orchestratore solo riassunti, mai index o log). Memory: cap 12k con potatura a carico dell'agente |
| auth | jwt a scadenza configurabile firmato da Laravel, validato da Go via JWKS + Redis denylist per revoca immediata. Edge con rate limiting |
| streaming | autenticazione bearer su http e websocket, autorizzazione per `workspace_id` + `chat_id`, limite durata e byte per stream |

Da definire:

- quota risorse per Sprite (CPU, RAM, disco, timeout) — tariffe note, vedi §4.2
- policy di creazione, riuso e distruzione Sprite
- backup wiki, skills e memory su backend (nessun versionamento, solo stato corrente)
- audit log di chi ha scritto cosa su wiki, skills e memory
- limiti per stream (durata massima, eventi massimi, token massimi per completion)

---

## 10. Flussi principali

### 10.1 Primo utilizzo

1. utente crea definizioni agenti via `POST /api/v1/agents` (Laravel)
2. utente crea team via `POST /api/v1/teams` (Laravel)
3. utente crea workspace via `POST /api/v1/workspaces` e chat via `POST /api/v1/workspaces/{id}/chats` selezionando il team con `team_id` (Laravel)
4. utente crea api key via `POST /api/v1/api-keys` con scadenza a scelta (Laravel, riceve jwt)
5. utente apre stream su Go (`POST /api/v1/chat/completions` con `stream: true` o `POST /api/v1/completions/native` o websocket) con `workspace_id` + `chat_id` e jwt. Go valida via JWKS, carica team, avvia container, multiplexa eventi di orchestratore e subagent via fake filesystem api e Sprite effimeri

### 10.2 Esecuzioni successive (anche parallele)

1. nuovo stream con stesso `workspace_id` e `chat_id` (continua la chat) o con `chat_id` diverso (nuova chat parallela), sempre con jwt
2. Go valida jwt, carica lo stesso stato workspace esposto via fake filesystem api, isola lo storico per `chat_id`
3. team riparte con contesto persistito. Eventuali Sprite sono nuovi ed effimeri. Il client riceve un nuovo `completion_id` e un nuovo stream di eventi. Più chat e stream possono essere attivi in parallelo sullo stesso workspace

### 10.3 Personalizzazione a caldo

1. utente aggiorna `system_prompt` di un agente via `PUT /api/v1/agents/{id}` (Laravel)
2. esecuzioni successive su Go leggono la nuova definizione da Postgres senza ricreare workspace
3. opzionale: `PUT /api/v1/workspaces/{id}` per aggiornare la configurazione del workspace (nessun team: il team si seleziona alla creazione della chat)

---

## 11. Storage e persistenza

```
Laravel (control plane) — owner delle migration
  Postgres (unico db)
    ├── users, api_keys (jti, kid, hash, exp, revoked_at)
    ├── agent_definitions, team_definitions, teams, workspaces, chats
    ├── wiki, skills, memory (stato corrente per workspace, esposto solo via fake filesystem api)
    └── completions (solo metadata, senza contenuto — scritta da Go)

Go gateway (execution plane) — ruolo limitato su Postgres, via PgBouncer
  ├── read: workspaces, chats, teams, team_agents, agent_definitions, models_defaults
  │         wiki, skills, memory (solo via fake filesystem api, non via query diretta degli agenti)
  └── write: completions metadata + wiki, skills, memory se modificati via fake filesystem api

Redis (condiviso)
  ├── JWKS cache (Go)
  └── jti denylist (scritta da Laravel alla revoca, letta da Go)

container team Go (runtime)
  └── fake filesystem Go — api http interna (non db)
        └── espone wiki, skills, MEMORY.md e file virtuali agli agenti

Fly.io Sprites (solo code execution)
  └── filesystem reale effimero, vuoto all'avvio
        └── file scritti solo per eseguire codice, poi scartati
```

Principi:

- **lo stato durevole del workspace vive su Postgres**, non sullo Sprite. Lo Sprite è solo esecuzione.
- **fake filesystem è api, non db**: gli agenti non fanno query su Postgres. Chiamano l'api del fake filesystem, che internamente legge e scrive su Postgres.
- **Go accede al db direttamente** per caricare agenti e per salvare le richieste, senza passare da Laravel al path caldo. Laravel resta source of truth per creare e revocare api key e per le migration.
- **completions senza contenuto**: Go scrive solo metadata, mai messaggi o delta.

Schema `completions` (scritta da Go, letta da Laravel per storico e fatturazione):

```sql
completions (
  id                    text primary key, -- cmpl_01j...
  workspace_id          text not null,
  chat_id               text not null,
  team_id               text not null, -- team risolto da chat.team_id o default di piattaforma
  user_id               text not null,
  model_orchestrator    text,
  models_subagents      jsonb,
  started_at            timestamptz not null,
  finished_at           timestamptz,
  duration_ms           integer,
  usage                 jsonb,  -- { prompt_tokens, completion_tokens, sprite_cpu_ms, sprite_ram_gb_ms }
  cost_cents            integer, -- aggregato LLM + Sprite (durata × tariffe §4.2) + tool
  status                text,   -- succeeded, failed, canceled
  finish_reason         text,   -- stop, error, canceled
  content_hash          text    -- sha256 opzionale per audit senza salvare testo
  -- nessun campo messages, delta o tool output
)
```

I transcript con contenuto non vengono salvati. Se in futuro serve debug con contenuto, va dietro opt-in per workspace con retention breve.

Consultazione storico:

```
GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions
GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions/{completion_id}
```

restituiscono solo metadata (usage, cost, modelli, durata, stato), non il contenuto.

---

## 12. Roadmap proposta

**fase 1 — MVP api**
- Laravel: CRUD agent, team, workspace, chat, api-keys con jwt a scadenza configurabile, `GET /api/v1/models` con LLM + team, JWKS
- Go gateway: `POST /api/v1/chat/completions` (SSE compatibile OpenAI, multiplex orchestratore e subagent) + `POST /api/v1/completions/native` (SSE)
- Postgres condiviso (Laravel owner, Go ruolo limitato), Redis per denylist e JWKS cache
- fake filesystem Go come api http, Sprite effimeri per code execution
- completions solo metadata senza contenuto, pricing per completion aggregato

**fase 2 — robustezza**
- websocket `WS /api/v1/completions/native/ws` (uno per `chat_id`) con
  `cancel` e `send_input`
- gestione ciclo vita Sprite (pool, timeout, limiti)
- log, metriche, trace e pricing per completion (costo aggregato LLM + Sprite + tool)

**fase 3 — estensioni**
- template di workspace e team condivisibili
- import ed export workspace
- policy granulari per tool e scrittura
- paginazione e filtri su `GET /api/v1/workspaces/{id}/chats/{chat_id}/completions`

---

## 13. Decisioni

**Decise:**

- **concorrenza** — stream paralleli. Oltre al `workspace_id` ogni esecuzione è legata a un `chat_id`. Più chat e più completion possono procedere in parallelo sullo stesso workspace. Il websocket è uno per `chat_id`.
- **versionamento wiki e skills** — nessun versionamento. Wiki, skills e `MEMORY.md` vivono su Postgres come stato corrente del workspace, senza cronologia git o snapshot.
- **pricing** — per completion. Il prezzo è la somma di tutti i costi della completion: token LLM (orchestratore + subagent) + tempo Sprite (CPU, RAM, storage) + tool esterni. Esposto in `completion.done.usage` e `cost_cents` e fatturazione per `completion_id`. Vedi §4.2 per le tariffe Fly.io.
- **compatibilità OpenAI `GET /api/v1/models`** — sì. `GET /api/v1/models` lista sia i modelli LLM disponibili sia i team come voci di catalogo (es. `envai-team-default`, `team_01j...`); la selezione del team avviene alla creazione della chat, non per completion.
- **team e workspace** — il workspace possiede lo stato wiki, skills e `MEMORY.md`, non un team. La chat seleziona il team alla creazione (`team_id` nullable); al runtime Go risolve il team da `chat.team_id` con fallback al default di piattaforma quando è null. Nessun override del team per singola completion.
- **websocket** — uno per `chat_id`. Un socket è legato a una chat (`workspace_id` + `chat_id`). Più chat parallele = più socket.
- **costo Fly.io per singola esecuzione** — documentato in §4.2: Fly.io non espone un costo per singola run o Sprite via api billing ufficiale (GraphQL `billables` rimosso, nessuna REST billing supportata, solo dashboard Cost Explorer e preview invoice). Tariffe a consumo note (CPU circa $0.07 per CPU-hour, RAM circa $0.04375 per GB-hour). Envai calcola il costo Sprite come durata × tariffe e lo somma al costo LLM e tool per ottenere il costo per completion.
- **cap MEMORY.md** — 12k caratteri, priorità ai fatti recenti quando l'agente deve potare. Se un'informazione resta utile ma non entra nel cap, l'agente può riversarla nella wiki se lo ritiene opportuno.
- **modello LLM per agente** — risolto in §6.4: due default di piattaforma (uno per orchestratore, uno per subagent) via `GET /api/v1/models`. Risoluzione a cascata richiesta > config > default, con fallback se il modello non è più disponibile. Deprecazione a 1 anno dalla release, non immediata come in Envai interno.
- **limite agenti per team** — nessun max fisso. L'orchestratore usa solo gli agenti che gli servono per il task, quindi un limite rigido non ha senso. Se serve contenere costi o latenza si agisce su policy (timeout, budget token, concorrenza) non su cap numerico.
- **max_tokens** — rimosso dalla configurazione agente (vedi §6.3). Se serve un limite di output, va come parametro della completion o policy globale.
- **infrastruttura** — Laravel per control plane, Go per execution plane. Lo stream non passa da php. Edge proxy instrada per path.
- **auth** — jwt a scadenza lunga configurabile in dashboard (fino a mai), firmato da Laravel, validato da Go via JWKS + Redis denylist per revoca immediata. Niente ticket breve, niente introspection per ogni chunk.
- **db condiviso** — unico Postgres, Laravel owner delle migration, Go con ruolo limitato che legge team e agenti e scrive completions solo metadata senza contenuto.
- **fake filesystem** — Go, esposto come api http interna al container team, non come vista sul db.
- **linguaggio execution plane** — Go (gateway + container team + fake filesystem sono tutti Go). Scelto su TypeScript per stabilità su workload long-lived con migliaia di socket paralleli.

Nessuna decisione aperta residua su questi punti. Restano da definire solo quote Sprite, policy Sprite, audit log e limiti per stream (vedi §9).

---

## 14. Glossario

- **workspace**: contesto isolato identificato da `workspace_id`, con wiki, skills e memory proprie
- **chat_id**: identificativo della chat dentro un workspace (`workspace_id` + `chat_id`). Più chat e stream possono procedere in parallelo sullo stesso workspace. Un websocket è legato a un `chat_id`
- **Sprite**: microVM Fly.io effimera per code execution, con filesystem reale vuoto e temporaneo
- **fake-filesystem-for-agents**: filesystem virtuale in Go esposto come api http interna al container team, usato dagli agenti al posto del filesystem reale e del db
- **orchestratore**: agente capo-team che pianifica e coordina
- **subagent**: agente membro del team, delegato dall'orchestratore
- **completion**: singola esecuzione streaming, identificata da `completion_id` dentro una chat, che contiene tutti gli eventi del team. Costo e pricing sono aggregati per completion, senza salvare il contenuto
- **control plane**: Laravel — CRUD, auth, modelli, fatturazione, JWKS
- **execution plane**: Go gateway — streaming SSE e websocket, orchestrazione team, fake filesystem api, Sprite, scrittura completions metadata
- **skill**: pacchetto procedurale riusabile (`SKILL.md` + assets), scoped al workspace, esposto via fake filesystem api
- **wikillm / wiki**: knowledge base markdown del workspace, esposta via fake filesystem api
- **MEMORY.md**: memoria durevole del workspace, 12k cap, esposta via fake filesystem api

---

*documento generato per Envai AaaS — v0.7: infrastruttura Go + fake filesystem come api, auth jwt lunga con JWKS, db condiviso con completions senza contenuto, chat_id con stream paralleli.*
