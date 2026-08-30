# Envai AaaS — agents as a service

> documento di progetto — v0.8 — 25 agosto 2026

## 1. Sommario

Envai AaaS (agents as a service) espone team di agenti AI come servizio API. Il chiamante invoca un workspace tramite `workspace_id` e una chat tramite `chat_id`, e ottiene un team orchestrato che lavora con wiki, skills e memoria scoped al workspace e con capacità di code execution su Fly.io Sprites.

Principi chiave:

- **multi-tenant by workspace**: ogni workspace è isolato, identificato da un id passato dal chiamante. Wiki, skills e `MEMORY.md` sono relative al workspace.
- **chat come unità di concorrenza**: dentro un workspace ogni esecuzione è legata a un `chat_id`. Più chat e più stream possono procedere in parallelo sullo stesso workspace.
- **team, non singolo agente**: ogni richiesta attiva un team con un orchestratore a capo.
- **runtime condiviso per il team**: tutti gli agenti del team girano nello stesso container Go.
- **code execution isolata e scoped alla sessione**: tramite Fly.io Sprites, uno per sessione di subagent, non legata al ciclo di vita del team.
- **filesystem virtuale come api**: gli agenti non vedono un filesystem reale né un db. Usano `fake-filesystem-for-agents` (Go) esposto come api http interna. Il filesystem reale esiste solo dentro gli Sprite, è vuoto all'avvio della sessione di un subagent e vive per tutta la durata di quella sessione.
- **agenti configurabili dall'utente**: prompt di sistema e configurazioni per agente, gestiti via api, salvati sul backend e richiamati ad ogni esecuzione.
- **esecuzioni come turni su chat, solo streaming**: l'esecuzione è un turno dentro una chat, che accetta più messaggi nel tempo, non una singola completion. Non esiste endpoint completion né polling sincrono: la liveness è lo stream di eventi della chat. Un solo contratto streaming, l'Agent Team Protocol (ATP), via SSE con replay (`?after=<seq>`); nessuna compatibilità OpenAI né trasporto nativo separato. Tutti gli eventi di orchestratore e subagent sono multiplexati sullo stesso stream.
- **control plane ed execution plane separati**: Laravel gestisce controllo, configurazione e fatturazione. Go gestisce esecuzione e streaming senza far passare i byte da php.
- **auth con jwt a scadenza lunga**: le api key create in dashboard sono jwt con scadenza configurabile (fino a mai), validate da Go via JWKS senza chiamare Laravel per ogni chunk.

---

## 2. Obiettivo e posizionamento

### 2.1 Problema
Costruire agenti utili richiede orchestrare tool, memoria, conoscenza e codice in modo ripetibile e isolato per utente e progetto. Le soluzioni attuali confondono stato globale e stato per utente, rendono difficile personalizzare i singoli agenti, non offrono esecuzione di codice isolata e sicura né osservabilità su cosa fa ogni agente del team.

### 2.2 Soluzione
Envai AaaS fornisce un runtime dove:

1. il chiamante crea o seleziona un workspace (`workspace_id`) e una chat (`chat_id`)
2. invia un messaggio alla chat tramite un endpoint streaming autenticato con jwt
3. il team opera su wiki, skills e memoria del workspace tramite fake filesystem api e, quando serve, scrive ed esegue codice in Sprite dedicati alla sessione del subagent
4. il chiamante riceve in streaming tutti gli eventi di tutti gli agenti via SSE (ATP), con replay dalla sequenza che desidera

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
           /api/v1/api-keys                          /api/v1/chats/{chat_id}/messages
           /api/v1/agents                            /api/v1/chats/{chat_id}/events (SSE)
           /api/v1/teams                             /api/v1/chats/{chat_id}/cancel
           /api/v1/workspaces                        /api/v1/chats/{chat_id}/steer
           /api/v1/models  ──────────> Laravel       /api/v1/chats/{chat_id}/fork ────> Go gateway
           /api/v1/memory               (control plane)          (execution plane)
           /.well-known/jwks.json                          |
                                                          |  container team (Go)
                                                          +--> orchestratore + subagent
                                                          |         |
                                                          |         +--> fake filesystem Go (api http interna, non db)
                                                          |         +--> Fly.io Sprites (per sessione subagent, solo exec)
                                                          |
                                                          +--> Postgres condiviso (unico db, due ruoli)
                                                          +--> Redis (JWKS cache + jti denylist)
```

- **Laravel (control plane)**: CRUD `agents` / `teams` / `workspaces` / `chats` / `memory` / `wiki` / `skills`, gestione api key, `GET /api/v1/models` (LLM + team come modelli), dashboard, fatturazione, JWKS. Non tocca mai i byte dello stream.
- **Go gateway (execution plane)**: espone le api del protocollo ATP: `POST /api/v1/chats/{chat_id}/messages` apre un turno, `GET /api/v1/chats/{chat_id}/events` è lo stream SSE con replay (`?after=<seq>`), più le operazioni di controllo `cancel`, `steer`, `tool-output`, `approval` e `fork`. Multiplexa orchestratore e subagent, emette heartbeat `ping`, riporta usage in ogni evento terminale. Lo stato delle chat (turno attivo, buffer eventi, sequenza) è in memoria, senza TTL né chiusura; un restart interrompe il turno attivo con un evento terminale prima di accettare nuovi messaggi (vedi infra §11). Non conserva il contenuto della conversazione su disco.
- **fake filesystem Go**: servizio http interno al container team, consumato dagli agenti come api. Non è una vista sul db.
- **Sprite Fly.io**: solo code execution, uno per sessione di subagent, vuoto all'avvio della sessione, distrutto a fine sessione.

### 3.1 Container del team

- **tutti gli agenti del team girano nello stesso container Go**. Orchestratore e membri condividono lo stesso processo e contesto, cosa che semplifica coordinamento e scambio di stato.
- Il container non espone un filesystem reale agli agenti. L'interazione con i file passa dall'api del fake filesystem.

### 3.2 Workspace e chat

- `workspace_id` è la chiave di isolamento per wiki, skills e `MEMORY.md`. Due workspace diversi non vedono mai i dati dell'altro.
- `chat_id` distingue le conversazioni dentro un workspace. Ogni turno appartiene a una chat (`workspace_id` + `chat_id`).
- **stream paralleli**: più chat possono essere attive contemporaneamente sullo stesso workspace, ognuna con il proprio stream di eventi.
- Il workspace e la chat possono essere creati esplicitamente via api o implicitamente alla prima chiamata.
- Il workspace possiede lo stato wiki, skills e `MEMORY.md`, non un team. Il backend non conserva lo storico del contenuto su disco: lo storico della conversazione è il flusso eventi della chat, rileggibile con replay `?after=<seq>`; per diramare una chat il client usa fork (vedi §7.8). Non esiste chiusura né TTL.

### 3.3 Sprite — cosa sono e cosa non sono

- Gli Sprite sono **ambienti per code execution scoped alla sessione del subagent**, non lo storage del workspace.
- **Uno Sprite per sessione di subagent**: creato alla prima chiamata `exec` della sessione, riusato per tutte le chiamate successive della stessa sessione, distrutto quando il subagent termina (completamento, errore o cancellazione). Non è condiviso tra subagent diversi né con l'orchestratore, e non sopravvive a resume via `task_id` né a un nuovo task.
- Il filesystem reale esiste **solo dentro lo Sprite**, è **vuoto all'avvio della sessione** (non vengono caricati file dell'utente) e serve solo a scrivere ed eseguire codice durante il task. I file scritti in una chiamata `exec` restano visibili alle chiamate successive della stessa sessione.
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
- **wiki**: solo l'agente dedicato all'aggiornamento wiki, in esecuzione asincrona, può modificare la wiki. L'orchestratore può scrivere sulla wiki ma **solo riassunti generati**, mai `index` e `log` (gestiti esclusivamente dal wiki-updater asincrono).

### 4.2 Code execution — Fly.io Sprites

Ruolo: sandbox per eseguire codice prodotto dagli agenti, una per sessione di subagent.

Caratteristiche:

- ambiente isolato (microVM), creato on demand alla prima `exec` della sessione, **vivo per tutta la sessione del subagent**
- filesystem reale ma **vuoto all'avvio della sessione**: non contiene file dell'utente, viene popolato solo con il codice che l'agente decide di scrivere ed eseguire
- i file scritti in una chiamata `exec` restano visibili alle chiamate successive della stessa sessione
- al termine della sessione del subagent lo Sprite viene distrutto senza perdita di stato del workspace, perché lo stato rilevante è sul backend
- il backend Go crea lo Sprite alla prima `exec` della sessione, lo riusa per le chiamate successive della stessa sessione e lo distrugge al termine

Flusso:

1. agente richiede `exec(code, language, timeout)` e, se necessario, scrive file nello Sprite
2. Go crea lo Sprite alla prima `exec` della sessione e lo riusa per le chiamate successive della stessa sessione
3. lo Sprite restituisce stdout, stderr, exit code ed eventuali file prodotti
4. l'agente usa l'output per il passo successivo. I file scritti in una `exec` restano disponibili nelle `exec` successive della stessa sessione; per un artefatto durevole oltre la sessione lo salva tramite api del backend, non affidandosi allo Sprite

> Nota: la persistenza dello Sprite vale solo dentro la sessione di un subagent. Lo Sprite non è condiviso tra subagent diversi, con l'orchestratore o con i turni successivi: per gli artefatti durevoli usa sempre il fake filesystem api.

**Costi Fly.io — documentazione:**

- Modello a consumo sul tempo di accensione: lo Sprite è acceso dalla prima `exec` della sessione fino alla sua distruzione a fine sessione, e si paga tutto il tempo di accensione. Tempo CPU fatturato (ms) = millisecondi di accensione al default 1 vCPU; RAM GB-ms fatturata = millisecondi di accensione × 512/1024 (default 0.5 GB). L'idle tra una `exec` e l'altra dentro la stessa sessione è fatturato, perché la sandbox resta accesa; una sessione di subagent che non esegue mai codice non crea alcuno Sprite e non addebita nulla. Tariffe pubbliche (giugno 2026, verificate su sprites.dev e community), sovrascrivibili via env `SPRITE_CPU_USD_PER_HOUR` e `SPRITE_RAM_USD_PER_GB_HOUR`: CPU circa $0.07 per CPU-hour, RAM circa $0.04375 per GB-hour, hot storage circa $0.000683 per GB-hour, cold circa $0.000027 per GB-hour. Piani a livelli ($20–$2000 al mese) regolano il numero massimo di Sprite attivi in parallelo e includono un credito di consumo. Oltre il credito si paga a consumo standard.
- **Nessun costo per singola esecuzione esposto da Fly.io**: non esiste un endpoint billing ufficiale che restituisca `cost` per singolo Sprite o turno. La dashboard espone Cost Explorer e preview invoice (`/dashboard/{org}/billing/invoices/upcoming`), ma la community segnala che non c'è api REST billing supportata. Il campo GraphQL `organization.billables` è stato rimosso. Le uniche alternative esistenti sono scraping dashboard o api GraphQL non ufficiale, entrambe sconsigliate.
- **Implicazione per Envai**: il costo del turno va **calcolato da Envai** come tempo di accensione dello Sprite × tariffe (CPU e RAM, con i default 1 vCPU e 0.5 GB) + costo token LLM + costo tool esterni, aggregato in `usage` su `turn.completed` come `sprite_cpu_ms` e `sprite_ram_gb_ms`. Il `sprite_ms` dei singoli eventi `agent.tool.complete` riporta la sola durata della singola `exec`, valore solo informativo: i valori aggregati su turno/completion sono quelli autorevoli per la fatturazione. Non si può delegare a Fly.io un `cost` per turno affidabile.

### 4.3 Filesystem — `fake-filesystem-for-agents` come api

- Libreria: `digitalygo/fake-filesystem-for-agents`, implementata in Go ed esposta come **api http interna** al container team.
- Gli agenti **non hanno accesso a un filesystem reale e non leggono direttamente un db**. Tutte le operazioni su file (crea, leggi, scrivi, lista directory) passano dall'api del fake filesystem.
- L'api del fake filesystem è l'unica interfaccia file vista dagli agenti. Internamente può persistere su Postgres o storage del backend, ma per gli agenti è solo un'api. Questo mantiene disaccoppiamento tra runtime agenti e storage.
- Quando l'agente deve davvero eseguire codice, il contenuto rilevante viene materializzato nello Sprite della sessione, eseguito e poi scartato a fine sessione.
- Vantaggi: determinismo, facilità di mock e test, nessun rischio di leak tra workspace, nessun file utente esposto di default.
- Il layout canonico include anche `/artifact`, accanto a `/wiki`, `/skills` e `/MEMORY.md`: sono gli artefatti durevoli prodotti dagli agenti, distinti da wiki, skills e memory. Tutti gli attori possono scrivere sotto `/artifact/**`; la radice `/artifact` è protetta dalla cancellazione via api workspace-files.
- Il tool server `generate_image`, abilitato dal permesso booleano `generate_image` nella definizione dell'agente, salva le immagini generate in `/artifact/<artifact_id>/<name>` con un sidecar `artifact.json` ed emette un evento `agent.artifact` per immagine.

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
- Aggiornata incrementalmente durante e a fine turno.
- **Storage**: backend, scoped a `workspace_id`, esposta solo via fake filesystem api.

Regole:

- fatti compatti e durevoli, non log di turno
- niente dati temporanei con scadenza inferiore a 7 giorni, quelli restano nel transcript della chat
- **nessun formato a sezioni imposto**: l'agente organizza `MEMORY.md` liberamente, come fa Hermes
- **cap di 12k caratteri**: se l'agente lo supera, deve potare autonomamente con **priorità ai fatti recenti**, rimuovendo quelli obsoleti o meno rilevanti. Se un'informazione resta utile ma non entra nel cap, l'agente può, se lo ritiene opportuno, riversarla nella wiki tramite l'operazione dedicata.

---

## 5. Team e orchestrazione

### 5.1 Perché un team

Un singolo agente generalista degrada con task complessi. Un team con orchestratore permette parallelismo, specializzazione e controllo qualità con reviewer dedicato. L'orchestratore usa solo gli agenti che gli servono per il task, per questo non è previsto un limite fisso al numero di agenti per team.

### 5.2 Ruolo dell'orchestratore

- riceve goal sotto forma di messaggi + `workspace_id` + `chat_id` + context dal chiamante
- carica la configurazione del team della chat (da `chat.team_id`, obbligatorio, letta da Go direttamente su Postgres, vedi §6.5)
- costruisce il piano, assegna task ai membri
- monitora avanzamento, gestisce fallimenti, decide quando chiudere
- sintetizza output finale come fosse la risposta del modello principale

Gli agenti membri non comunicano direttamente con il chiamante, solo con l'orchestratore e tra loro via contesto condiviso nel container e via fake filesystem api se devono scambiarsi file virtuali. Tutti i loro eventi sono comunque inoltrati al chiamante tramite lo stream.

### 5.3 Ciclo di vita di un turno

1. il chiamante invia un messaggio a `POST /api/v1/chats/{chat_id}/messages` con jwt: il server accetta il messaggio, emette `turn.started` e apre il turno. Una chat è una conversazione long-lived che accetta più messaggi nel tempo, non una richiesta singola; al più un turno attivo per chat
2. Go valida il jwt via JWKS (vedi §8), verifica il `chat_id`, risolve il team da `chat.team_id`, carica la configurazione e lo stato workspace esposto via fake filesystem api
3. orchestratore pianifica ed esegue. Gli agenti leggono wiki, skills e memory via fake filesystem api. Ogni token, tool call e risultato viene emesso come evento sullo stream (bootstrap del team nello stesso container Go, più chat parallele possibili sullo stesso workspace)
4. quando serve eseguire codice: scrittura sullo Sprite della sessione del subagent, esecuzione, raccolta output, evento `agent.tool.*` sullo stream. La persistenza dello Sprite vale solo dentro la sessione del subagent
5. il turno termina solo quando l'orchestratore emette l'evento terminale: `turn.completed` con usage e costo aggregati, oppure `turn.cancelled` o `turn.failed`. La chat resta pronta e accetta il prossimo messaggio, che apre un nuovo turno. Non esiste chiusura né TTL: la chat non viene mai chiusa o scaduta dal gateway. Se agenti curatori hanno aggiornato wiki, skills o memory, Go persiste le modifiche tramite fake filesystem api

Non esiste polling sincrono sullo stato di un turno. Lo stato si osserva solo dallo stream: la liveness è lo stream di eventi della chat, con replay `?after=<seq>` in caso di riconnessione.

---

## 6. Personalizzazione agenti per utente

### 6.1 Modello dati

Ogni utente può configurare i propri agenti. Le configurazioni sono salvate sul backend Laravel e lette da Go direttamente su Postgres condiviso ad ogni esecuzione.

Entità:

- **user** — proprietario delle configurazioni
- **agent_definition** — template di un agente: `name`, `role`, `system_prompt`, `model`, `tools_enabled`, `can_write_knowledge`, `max_iterations`
- **team_definition** — collezione di `agent_definitions` + `orchestrator_definition`
- **workspace** — istanza con `workspace_id`, `user_id`; possiede lo stato wiki, skills e `MEMORY.md`, non un team
- **chat** — istanza con `id` `cht_<ulid>`, `workspace_id`, `user_id` e `team_id` obbligatorio
- **api_key** — jwt a scadenza configurabile, con `jti`, `kid`, `scopes` e `exp`

`chats.team_id` ha la foreign key verso `teams` con validazione in creazione chat: il team deve esistere e appartenere al proprietario della chat (422 altrimenti), come implementato dal task Team M3. `team_id` è obbligatorio e non esiste un team default di piattaforma (vedi §6.5). Non esiste override del team per singolo turno o messaggio.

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

# client tools (Laravel; registro user_tools per utente, kind client)
POST   /api/v1/tools            — registra un client tool (`twl_<ulid>`, condiviso tra tutti i workspace dell'utente)
GET    /api/v1/tools
GET    /api/v1/tools/{name}
PUT    /api/v1/tools/{name}     — solo description, parameters, timeout_seconds
DELETE /api/v1/tools/{name}

# modelli (ricicla Envai model list, esteso)
GET    /api/v1/models                    — lista modelli LLM + team come modelli (vedi §6.4)

# esecuzione — solo su Go gateway, protocollo ATP (vedi §7)
POST   /api/v1/chats/{chat_id}/messages      : invia un messaggio utente (apre un turno)
GET    /api/v1/chats/{chat_id}/events        : stream SSE; ?after=<seq> per replay
POST   /api/v1/chats/{chat_id}/cancel        : ferma il turno attivo
POST   /api/v1/chats/{chat_id}/steer         : inietta guida a metà turno
POST   /api/v1/chats/{chat_id}/tool-output   : risolve una tool call client (204, echo agent.tool.result)
POST   /api/v1/chats/{chat_id}/approval      : risolve una richiesta di approvazione (non implementato)
POST   /api/v1/chats/{chat_id}/fork          : copia lo storico della chat in una chat di destinazione
GET    /api/v1/capabilities                  : famiglie di eventi e feature emesse

# file workspace (Laravel; fake filesystem api; nessuno storico conversazione: lo storico è il flusso eventi della chat)
GET    /api/v1/workspaces/{workspace_id}/files?path=<path>                  — legge file o directory (path assoluto; `/` solo per la radice)
POST   /api/v1/workspaces/{workspace_id}/files                             — crea file (path + content; crea le directory mancanti)
PUT    /api/v1/workspaces/{workspace_id}/files                             — aggiorna file (path + content)
DELETE /api/v1/workspaces/{workspace_id}/files?path=<path>&recursive=<bool> — cancella file o directory (recursive per le non vuote)
GET    /api/v1/workspaces/{workspace_id}/files/download?path=<path>        — scarica il file come attachment
POST   /api/v1/workspaces/{workspace_id}/files/convert-to-pdf              — converte .md/.markdown/.txt in pdf (attachment; la conversione avviene nel fake filesystem service, pandoc/typst sidecar, auth e throttle restano qui)
```

L'edge proxy instrada le richieste per path: `/api/v1/api-keys`, `/api/v1/agents`, `/api/v1/teams`, `/api/v1/workspaces` (incluso `/files`), `/api/v1/tools*`, `/api/v1/models`, `/api/v1/memory`, `/api/v1/wiki`, `/api/v1/skills` verso Laravel, `/api/v1/chats*` e `/api/v1/capabilities` verso Go. I path legacy `/v1` non sono alias supportati e non ricevono redirect, in particolare per POST e stream.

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

> `max_tokens` non è esposto nella configurazione agente. Il limite di output, se necessario, è gestito a livello di turno o di policy globale, non come parametro per singolo agente.

L'orchestratore ha `role: orchestrator` e `can_write_knowledge` a discrezione dell'utente. Il campo `model` in `agent_definition` è opzionale: se omesso si usa il default di piattaforma per quel ruolo (vedi §6.4).

### 6.4 Modelli — default, override e deprecazione

Si ricicla `GET /api/v1/models` di Envai (lista modelli disponibili). La piattaforma definisce due default:

- **default per agente** (orchestratore): usato quando nessun modello è specificato
- **default per subagent** (leaf): usato per i membri quando non specificato

Regola di risoluzione del modello per ogni agente ad ogni turno:

1. se il chiamante specifica un modello **nel messaggio** e quel modello è ancora disponibile (non deprecato o rimosso) si usa quello
2. altrimenti se l'`agent_definition` ha un `model` configurato e quel modello è ancora disponibile si usa quello
3. altrimenti si usa il default per quel ruolo (orchestratore o subagent)

Se un modello richiesto (da config o da chiamata) non è più disponibile, si fa fallback silenzioso al default del ruolo e l'evento `turn.started` riporta il modello effettivamente usato per il turno. Il chiamante può scoprire i modelli disponibili e i default correnti via `GET /api/v1/models`.

**Team nel catalogo `GET /api/v1/models`**: oltre ai modelli LLM, `GET /api/v1/models` lista anche i team configurati dall'utente come voci di catalogo (es. `team_01j...`). La selezione del team avviene alla creazione della chat (`POST /api/v1/workspaces/{workspace_id}/chats` con `team_id` obbligatorio); al runtime Go risolve il team da `chat.team_id` e dà errore se assente. Non esiste override del team per singolo turno o messaggio.

**Deprecazione modelli**: a differenza di Envai interno, con le api pubbliche non si può deprecare subito un modello. Regola: **1 anno dopo l'uscita (release date) il modello viene deprecato** (annuncio + periodo di sunset), poi rimosso. Durante il periodo di deprecazione resta utilizzabile ma `GET /api/v1/models` lo segnala come `deprecated: true` con `sunset_at`.

### 6.5 Risoluzione al runtime e db condiviso

Go non chiama Laravel per caricare la configurazione al path caldo. Legge direttamente su Postgres condiviso con un ruolo limitato.

All'accettazione di un messaggio, Go:

1. valida il jwt via JWKS + Redis denylist (vedi §8), autorizza il `chat_id` contro gli scopes del jwt
2. carica la chat e risolve il team con `SELECT` su `chats`: usa il `team_id` persistito sulla chat, che è obbligatorio. Nessun override del team per singolo turno o messaggio
3. per ogni `agent_definition` risolve prompt, modello secondo §6.4 e tool effettivi con `SELECT` su `teams`, `team_agents` e `agent_definitions`; il registro dei client tool (`user_tools`) è letto direttamente da Postgres con cache TTL 60s per utente
4. inizializza il fake filesystem api con wiki, skills e `MEMORY.md` del workspace
5. inietta la configurazione nel container del team e avvia lo stream di eventi. Più chat in parallelo sono possibili sullo stesso workspace

La chat non conserva contenuto su disco: lo storico è il flusso eventi della chat (vedi §7.8) e, se agenti curatori hanno modificato wiki, skills o memory, Go persiste le modifiche via fake filesystem api. Laravel resta owner delle migration. Go non esegue mai migrate, usa solo `SELECT` e `INSERT` o `UPDATE` con utente limitato e `PgBouncer`.

---

## 7. Interfaccia di esecuzione (Agent Team Protocol, ATP)

Tutte le esecuzioni sono turni su chat, solo streaming. Non esiste un endpoint completion né una modalità sincrona con polling: la liveness è lo stream di eventi della chat. Il contratto è l'Agent Team Protocol (ATP), uno standard clean-room senza compatibilità OpenAI né trasporto nativo separato.

### 7.1 Trasporto

Il trasporto canonico è Server-Sent Events (SSE) su HTTP per lo stream di eventi, più un piccolo set di endpoint HTTP per il controllo client to server.

- `GET /api/v1/chats/{chat_id}/events` restituisce `text/event-stream` con una riga `data:` per evento, in JSON.
- Un client può connettersi o riconnettersi con `?after=<seq>` e ricevere tutti gli eventi strettamente successivi a quel numero di sequenza, così una disconnessione non perde mai stato. La riconnessione è replay: non esiste restore.
- Un evento `ping` viene emesso periodicamente per evitare che proxy e load balancer chiudano gli stream inattivi.

### 7.2 Envelope

Ogni evento usa un unico envelope:

```json
{
  "v": 2,
  "id": "evt_01j2x8...",
  "seq": 42,
  "ts": "2026-08-17T14:00:00Z",
  "chat_id": "cht_01j2x7...",
  "turn_id": "cmpl_01j2x9...",
  "agent": {
    "instance_id": "ag_01j2x6...",
    "name": "researcher",
    "role": "member",
    "parent_id": "ag_01j2x5..."
  },
  "type": "agent.text.delta",
  "data": { "delta": "..." }
}
```

- `v`: versione del protocollo.
- `id`: identificativo evento unico nella chat, usato da fork come `event_id`.
- `seq`: intero monotono, unico per chat e continuo tra i turni. È l'unica autorità di ordinamento sullo stream multiplexato.
- `ts`: timestamp RFC 3339.
- `chat_id`: la chat a cui appartiene l'evento.
- `turn_id`: il turno attivo, identificato dal completion id dell'orchestratore (`cmpl_<ulid>`). Nullo sugli eventi che non appartengono a un turno, ad esempio `ping`.
- `agent`: l'agente che ha prodotto l'evento. Nullo per gli eventi `turn.*` e per `approval.response` (che riecheggia l'utente, non un agente).
- `type`: namespace puntato, vedi §7.3.
- `data`: payload specifico del `type`.

### 7.3 Modello eventi

Tutti gli eventi di tutti gli agenti sono emessi sullo stesso stream in ordine temporale. L'orchestratore è l'unica autorità rivolta all'utente: solo lui emette richieste di approvazione e interroga l'utente; i subagent escalano all'orchestratore, mai all'utente.

| famiglia | eventi | note |
|---|---|---|
| turno | `turn.started`, `turn.completed`, `turn.cancelled`, `turn.failed`, `turn.steered`, `ping` | `turn.started` porta `{ message, model, chat }` con i metadati della chat; `turn.completed` porta `{ usage, cost, finish_reason, chat_usage, chat_cost }`; il turno è l'unità "un messaggio utente a una risposta finale" |
| agente | `agent.started`, `agent.plan`, `agent.text.delta`, `agent.text.done`, `agent.reasoning.delta`, `agent.reasoning.done`, `agent.delegated`, `agent.tool.*`, `agent.escalate`, `agent.escalation.result`, `agent.artifact`, `agent.context.compacting`, `agent.context.compacted`, `agent.done`, `agent.failed` | `agent.done` porta `{ status, summary, usage, duration_ms }` |
| approvazione | `approval.request`, `approval.response`, `approval.expire` | `approval.request` è emesso solo dall'orchestratore |

Mappatura dal vecchio contratto (completions) al nuovo:

| vecchio evento | nuovo evento |
|---|---|
| `completion.started` | `turn.started` |
| `completion.done` | `turn.completed` (porta usage e costo) |
| `completion.error` | `turn.failed` |
| `orchestrator.plan` | `agent.plan` |
| `orchestrator.delegate` | `agent.delegated` |
| `orchestrator.done` | `agent.done` |
| `agent.delta` | `agent.text.delta` (più `agent.text.done`) |
| `agent.reasoning` | `agent.reasoning.delta` (più `agent.reasoning.done`) |
| `agent.tool_call` | `agent.tool.start` |
| `agent.tool_result` | `agent.tool.complete` |
| `agent.code_execution` | `agent.tool.start` / `agent.tool.complete` con `kind: "code"` |
| `agent.wiki_read` / `agent.wiki_write`, `agent.skill_use` / `agent.skill_write`, `agent.memory_read` / `agent.memory_write` | `agent.tool.start` / `agent.tool.complete` con `kind: "knowledge"` |

### 7.4 Tool model

Tutta l'attività tool usa una sola famiglia di eventi, `agent.tool.*`, con un discriminatore `kind`:

```
kind ∈ { server, client, knowledge, code }
```

- `server`: eseguito dalla piattaforma
- `client`: eseguito dal client, che restituisce il risultato
- `knowledge`: lettura e scrittura di wiki, skills e memory
- `code`: esecuzione sandbox scoped alla sessione del subagent (Sprite), con i propri campi di risultato

I tool `server`, `knowledge` e `code` usano `agent.tool.start`, opzionale `agent.tool.delta`, e `agent.tool.complete`. I tool `client` usano `agent.tool.request` (mette in pausa l'agente e interroga il client) e `agent.tool.result` (riprende con l'output del client).

### 7.5 Delegazione

La delegazione non è un tipo di evento distinto. L'orchestratore che avvia un membro emette `agent.delegated` sul lato parent e `agent.started` sul lato child, collegati da `parent_id`.

- `agent.delegated`: `{ child_instance_id, child_name, mode, task }`. `mode` è `foreground` o `background`.
- `agent.started`: il child inizia a streammare il proprio intero ciclo di vita.

Il child streamma gli stessi eventi `agent.*` dell'orchestratore. In modalità foreground il parent non emette propri eventi finché il child non completa; in background parent e child si interlacciano.

### 7.6 Approvazione ed escalation

L'approvazione è un modello a due salti. Solo l'orchestratore parla con l'utente.

```
subagent ─agent.escalate─▶ orchestratore ─approval.request─▶ utente
    ◀agent.escalation.result─       ◀approval.response─
```

- Un subagent che deve prendere una decisione emette `agent.escalate` e si sospende (stato `waiting_decision`).
- L'orchestratore può risolverla internamente, negarla per policy, o esporla all'utente come `approval.request`.
- `approval.request` porta `origin_agent_id` così il client sa chi l'ha richiesta. Ha origine sempre dall'orchestratore.
- L'utente risolve via `POST /api/v1/chats/{chat_id}/approval`, riecheggiato come `approval.response`.
- L'orchestratore inoltra l'esito al subagent via `agent.escalation.result`, riprendendo o facendo fallire il subagent.
- Un'approvazione che raggiunge la `deadline` emette `approval.expire` e il ramo fallisce chiuso.

### 7.7 Uso e costo

Ogni evento `done` e terminale porta un oggetto `usage`:

```json
{
  "input_tokens": 1234,
  "output_tokens": 567,
  "cost_usd": 0.42,
  "duration_ms": 8123,
  "sprite_ms": 1500
}
```

`agent.done`, `agent.tool.complete`, `turn.completed` e `turn.cancelled` lo portano. Sui singoli eventi (es. `agent.tool.complete`) `sprite_ms` riporta la sola durata della singola `exec`, valore solo informativo. `turn.completed` e `turn.cancelled` portano il totale del turno (token LLM + tempo di accensione dello Sprite + tool, vedi §4.2 e §11) con i valori autorevoli per la fatturazione: `sprite_cpu_ms` e `sprite_ram_gb_ms`. Portano inoltre gli aggregati di chat `chat_usage` e `chat_cost` (somma sui completions della chat), solo informativi: nessun budget cumulativo limita o scade la chat.

### 7.8 Persistenza e fork

La chat non viene mai chiusa o scaduta dal gateway: non esiste TTL, né chiusura, né restore. Il server non conserva il contenuto della conversazione su disco: lo storico è il flusso eventi della chat, rileggibile con `GET /api/v1/chats/{chat_id}/events?after=<seq>`. Lo stato in memoria del gateway (turno attivo, buffer eventi, sequenza) è perso a un restart, che interrompe il turno attivo con un evento terminale prima di accettare nuovi messaggi (vedi infra §11).

- **fork**: `POST /api/v1/chats/{chat_id}/fork` copia lo storico della chat sorgente in una chat di destinazione (`destination_chat_id`), creata prima dal client sul control plane con il team scelto. Il gateway valida che la destinazione esista, appartenga allo stesso workspace e utente, e non abbia storico né turno attivo (422 altrimenti). Dopo il fork le due chat evolvono in modo indipendente: nessun secondo identificativo, nessuna lineage `forked_from`.
- **compattazione**: esposta come `agent.context.compacting` e `agent.context.compacted` (`{ new_context }`): riduce il contesto su cui lavorano gli agenti nelle chat long-lived, senza mai chiudere o scadere la chat.

### 7.9 Controllo client to server

- `POST /api/v1/chats/{chat_id}/messages`: `{ "message": "..." }`, apre un turno (il server emette `turn.started`). Se un turno è già attivo risponde 409 `turn_in_progress`.
- `POST /api/v1/chats/{chat_id}/cancel`: ferma il turno attivo, emette `turn.cancelled`; la chat resta viva e pronta per il prossimo messaggio. Se non c'è un turno attivo risponde 409 `no_turn_in_progress`.
- `POST /api/v1/chats/{chat_id}/tool-output`: `{ "call_id", "output", "is_error" }`, consegna l'output del client e riprende solo il ramo che ha emesso la chiamata (echo `agent.tool.result`). Successo: 204 No Content. Idempotente per `call_id` (tombstone per tutta la vita della chat in memoria): duplicato 409 `tool_already_resolved`, output arrivato dopo la scadenza 409 `tool_timed_out`, `call_id` sconosciuto o di un'altra chat 404 `not_found` senza leak di esistenza. Su scadenza (default 120s, max 600 dal registro) il gateway emette da solo `agent.tool.result` con `is_error: true` e output `{"code":"tool_timeout","message":"Client tool output was not received before the deadline"}`.
- `POST /api/v1/chats/{chat_id}/approval`: `{ "approval_id", "approve", "reason" }` (echo `approval.response`). Non implementato: risponde 409 `not implemented`.
- `POST /api/v1/chats/{chat_id}/steer`: `{ "text", "target_agent_id?" }`, inietta guida a metà turno; senza `target_agent_id` la guida è per l'orchestratore. Non muta mai lo storico della chat.
- `GET /api/v1/capabilities`: famiglie di eventi e feature emesse, così il client si adatta senza hardcodare una versione. Annuncia la feature `client_tools` e gli eventi `agent.tool.request`/`agent.tool.result` (nessuna feature `approval`: l'approval resta stub).

I client tool sono risorse scoped all'utente registrate su Laravel (`user_tools`, id `twl_<ulid>`), condivise tra tutti i workspace del proprietario: un agente li vede solo se il nome è in `agent_definitions.external_tools_enabled` E registrato dall'utente proprietario, senza restrizioni derivate. Ogni `agent.tool.request` con kind `client` porta una firma EdDSA (stessa chiave Ed25519 dei jwt api-key, `kid` dal JWKS) sul payload canonico `call_id + "\n" + tool_name + "\n" + canonical_json(args)` RFC 8785, che il client verifica prima di eseguire. Il registro è letto da Go direttamente da Postgres con cache TTL 60s per utente. Nessun `agent.tool.start`/`complete` per i client tool.

---

## 8. Infrastruttura e auth

### 8.1 Edge e routing

Un edge proxy (Caddy, Traefik o Fly proxy) termina TLS, applica rate limiting e instrada per path:

- `/api/v1/api-keys`, `/api/v1/agents`, `/api/v1/teams`, `/api/v1/workspaces`, `/api/v1/tools*`, `/api/v1/models`, `/api/v1/memory`, `/api/v1/wiki`, `/api/v1/skills`, `/.well-known/jwks.json` verso Laravel (control plane)
- `/api/v1/chats*`, `/api/v1/capabilities` verso Go gateway (execution plane). La CRUD delle chat (`/api/v1/workspaces/{id}/chats`) resta sul control plane

I path legacy `/v1` non sono alias supportati e non ricevono redirect, in particolare per POST e stream. Lo stream usa solo `/api/v1/chats/{chat_id}/events`.

Lo stream non passa mai da php. Laravel non tiene connessioni SSE aperte.

### 8.2 Api key come jwt a scadenza lunga

Le api key che il chiamante usa da altri programmi sono jwt, create dalla dashboard Laravel:

- `POST /api/v1/api-keys` con `name`, capability `scopes`, `expires_at` a scelta (30 giorni, 90 giorni, 1 anno, mai). Se `expires_at` è mai, il jwt non ha `exp` e vale fino a revoca. La chiave non contiene workspace o chat: può essere emessa prima che esistano e può creare/usare quelli futuri del suo proprietario.
- Laravel genera jwt firmato `EdDSA`:

  ```
  header: { "alg": "EdDSA", "kid": "sig_01j..." }
  payload: { "sub": "usr_...", "jti": "key_01j...", "scopes": ["chats:write"], "iat": ..., "exp": ... }
  ```

  Risposta: `envai_sk_01j...<jwt>` mostrato una volta sola. Su Postgres Laravel salva `jti`, hash del jwt, `kid`, `expires_at`, `revoked_at`, owner `user_id`, `name` e `scopes`; il plaintext non viene mai persistito.
- Laravel espone `GET /.well-known/jwks.json` con chiavi pubbliche e `kid` per rotazione.
- `DELETE /api/v1/api-keys/{key_id}` revoca la chiave: Laravel imposta `revoked_at` e scrive `jti` nella denylist Redis.

L'utente può creare più chiavi con scadenze e scopes diversi, come ritiene meglio.

### 8.3 Validazione su Go senza chiamare Laravel per ogni chunk

Il client chiama direttamente Go con:

```
POST /api/v1/chats/{chat_id}/messages
Authorization: Bearer ***
```

con `chat_id` nel path.

Go valida **localmente** senza http verso Laravel per ogni richiesta:

1. verifica firma via JWKS in cache (refresh ogni 5 minuti, kid per rotazione)
2. verifica `exp` se presente
3. verifica revoca: lookup `jti` in Redis denylist (scritta da Laravel alla revoca, cache locale dei soli verdetti positivi per circa 10 secondi su Go). Così una chiave revocata smette di funzionare subito anche se il jwt è lungo
4. verifica il capability scope richiesto
5. legge Postgres con il ruolo Go: verifica che la api key attiva identificata da `jti` appartenga a `sub` e che il `chat_id` richiesto appartenga a `sub`

I claim non contengono workspace/chat: una chiave lunga può essere creata prima che esistano e creare/usare nuovi workspace del suo proprietario. Se valido, Go procede con §6.5 (lettura team e agenti da Postgres, inizializzazione fake filesystem api, avvio stream). L'unico stato condiviso tra Laravel e Go per l'auth è la denylist Redis dei `jti` revocati, il JWKS e il database consultato da Go al handshake. Go non fa introspection HTTP per ogni chunk.

---

## 9. Isolamento e sicurezza

| livello | meccanismo |
|---|---|
| tra workspace | isolamento logico per `workspace_id` su Postgres e storage + validazione su ogni chiamata. Wiki, skills e memory mai condivise tra workspace |
| tra chat | isolamento per `chat_id` dentro il workspace. Stream paralleli per chat diverse |
| tra team | container diversi per team diversi |
| dentro il team | stesso container Go: fiducia reciproca, coordinamento via memoria condivisa e fake filesystem api |
| code execution | sandbox Sprite per sessione di subagent (rete limitata, timeout, limiti risorse), nessun file utente precaricato |
| scrittura conoscenza | skills: solo agenti `can_write_knowledge`. Wiki: solo agente wiki-updater asincrono (orchestratore solo riassunti, mai index o log). Memory: cap 12k con potatura a carico dell'agente |
| auth | jwt a scadenza configurabile firmato da Laravel, validato da Go via JWKS + Redis denylist per revoca immediata. Edge con rate limiting |
| streaming | autenticazione bearer su http (SSE), autorizzazione per `workspace_id` + `chat_id`, limite durata e byte per stream |

Da definire:

- quota risorse per Sprite (CPU, RAM, disco, timeout) — tariffe note, vedi §4.2
- policy di pooling, timeout e limiti risorse Sprite
- backup wiki, skills e memory su backend (nessun versionamento, solo stato corrente)
- audit log di chi ha scritto cosa su wiki, skills e memory
- limiti per stream (durata massima, eventi massimi, token massimi per turno)

---

## 10. Flussi principali

### 10.1 Primo utilizzo

1. utente crea definizioni agenti via `POST /api/v1/agents` (Laravel)
2. utente crea team via `POST /api/v1/teams` (Laravel)
3. utente crea workspace via `POST /api/v1/workspaces` e chat via `POST /api/v1/workspaces/{id}/chats` selezionando il team con `team_id` (Laravel)
4. utente crea api key via `POST /api/v1/api-keys` con scadenza a scelta (Laravel, riceve jwt)
5. utente invia un messaggio su Go (`POST /api/v1/chats/{chat_id}/messages` con jwt) e apre lo stream (`GET /api/v1/chats/{chat_id}/events`). Go valida via JWKS, risolve il team da `chat.team_id`, avvia il container, e multiplexa eventi di orchestratore e subagent (via fake filesystem api e Sprite per sessione di subagent) sullo stream SSE

### 10.2 Esecuzioni successive (anche parallele)

1. nuovo messaggio sullo stesso `chat_id` (continua la chat, con lo storico nel flusso eventi: riallineati con `?after=<seq>`) o su un `chat_id` diverso (nuova chat parallela), sempre con jwt
2. Go valida jwt, carica lo stesso stato workspace esposto via fake filesystem api, isola lo stato per `chat_id`
3. il team riparte con un nuovo turno. Eventuali Sprite sono nuovi ed effimeri. Il client riceve gli eventi del turno sullo stesso stream della chat. Più chat possono essere attive in parallelo sullo stesso workspace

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
    └── (nessuno storico conversazione su disco: lo storico è il flusso eventi della chat)

Go gateway (execution plane) — ruolo limitato su Postgres, via PgBouncer
  ├── read: workspaces, chats, teams, team_agents, agent_definitions, user_tools, models_defaults
  │         wiki, skills, memory (solo via fake filesystem api, non via query diretta degli agenti)
  └── write: completions (solo metadata, senza contenuto), wiki, skills, memory se modificati via fake filesystem api

Redis (condiviso)
  ├── JWKS cache (Go)
  └── jti denylist (scritta da Laravel alla revoca, letta da Go)

container team Go (runtime)
  └── fake filesystem Go — api http interna (non db)
        └── espone wiki, skills, MEMORY.md e file virtuali agli agenti

Fly.io Sprites (solo code execution)
  └── uno per sessione di subagent, filesystem reale vuoto all'avvio della sessione
        └── file scritti per eseguire codice, visibili tra le exec della sessione, scartati a fine sessione
```

Principi:

- **lo stato durevole del workspace vive su Postgres**, non sullo Sprite. Lo Sprite è solo esecuzione.
- **fake filesystem è api, non db**: gli agenti non fanno query su Postgres. Chiamano l'api del fake filesystem, che internamente legge e scrive su Postgres.
- **Go accede al db direttamente** per caricare agenti e per salvare le richieste, senza passare da Laravel al path caldo. Laravel resta source of truth per creare e revocare api key e per le migration.
- **persistenza**: il server non conserva il contenuto della conversazione su disco: lo storico è il flusso eventi della chat. La chat non viene mai chiusa o scaduta dal gateway (nessun TTL, nessuna chiusura); per diramare una chat il client usa fork, per riallinearsi rilegge lo stream con `?after=<seq>` (vedi §7.8). Lo stato in memoria (turno attivo, buffer eventi, sequenza) è perso a un restart del gateway.

Il server non conserva il contenuto della conversazione su disco. Usage e costo sono emessi in ogni evento terminale sullo stream (`turn.completed` e `turn.cancelled` portano il totale del turno e gli aggregati di chat `chat_usage`/`chat_cost`, `agent.done` e `agent.tool.complete` i parziali per agente e tool, vedi §7.7): il client riceve già il dato di fatturazione dallo stream. Lo storico per chat resta disponibile come `GET /api/v1/workspaces/{id}/chats/{chat_id}/completions` (solo metadata) sul control plane, e lo stream si riallinea con `?after=<seq>`; per diramare una chat il client usa fork (vedi §7.8).

---

## 12. Roadmap proposta

**fase 1: MVP api**
- Laravel: CRUD agent, team, workspace, chat, api-keys con jwt a scadenza configurabile, `GET /api/v1/models` con LLM + team, JWKS
- Go gateway: protocollo ATP (`POST /api/v1/chats/{chat_id}/messages`, `GET /api/v1/chats/{chat_id}/events` SSE con replay, `cancel`, `steer`, `tool-output`, `approval`, `fork`, `GET /api/v1/capabilities`)
- Postgres condiviso (Laravel owner, Go ruolo limitato), Redis per denylist e JWKS cache
- fake filesystem Go come api http, Sprite per sessione di subagent per code execution
- nessuno storico conversazione su disco: usage e costo emessi negli eventi terminali, completions metadata su Postgres

**fase 2: robustezza**
- replay e riconnessione via `?after=<seq>`
- fork tra chat con validazione della destinazione
- gestione ciclo vita Sprite (pool, timeout, limiti)
- log, metriche, trace e pricing per turno (costo aggregato LLM + Sprite + tool) e aggregazione per chat

**fase 3: estensioni**
- template di workspace e team condivisibili
- import ed export workspace
- policy granulari per tool e scrittura
- estensioni del protocollo ATP segnalate via `GET /api/v1/capabilities`

**Nota stato implementazione (gap da chiudere)** — il flusso client tools è chiuso: `POST /api/v1/chats/{chat_id}/tool-output` risolve le call con 204/409/404/422 (vedi §7.9), i client tool si registrano su `POST /api/v1/tools` (registro `user_tools` per utente), e `GET /api/v1/capabilities` annuncia la feature `client_tools` e gli eventi `agent.tool.request`/`agent.tool.result`. Resta stub solo `POST /api/v1/chats/{chat_id}/approval`: registrato e auth-protetto ma risponde 409 `not implemented`, non esiste emissione di `approval.request`, né mapping escalation→approval, né store di approval pendenti o scadenza `approval.expire`, e la feature `approval` NON è annunciata in `GET /api/v1/capabilities` (features attuali: `replay`, `fork`, `steer`, `restore`, `ping`, `background_delegation`, `client_tools`). Da chiudere: implementare il flusso approval oppure rimuovere l'endpoint e la documentazione OpenAPI finché non è implementato.

---

## 13. Decisioni

**Decise:**

- **concorrenza** — chat parallele. Oltre al `workspace_id` ogni esecuzione è legata a un `chat_id`. Più chat possono procedere in parallelo sullo stesso workspace, ognuna con il proprio stream SSE.
- **versionamento wiki e skills** — nessun versionamento. Wiki, skills e `MEMORY.md` vivono su Postgres come stato corrente del workspace, senza cronologia git o snapshot.
- **pricing** — per turno. Il costo è la somma dei costi del turno: token LLM (orchestratore + subagent) + tempo di accensione dello Sprite (CPU e RAM, default 1 vCPU e 0.5 GB) + tool esterni. Esposto in `usage` e `cost` su `turn.completed` (e nei parziali `agent.done` e `agent.tool.complete`), con aggregati di chat `chat_usage`/`chat_cost` solo informativi. Vedi §4.2 per le tariffe Fly.io.
- **`GET /api/v1/models`** — catalogo modelli (control plane). `GET /api/v1/models` lista sia i modelli LLM disponibili sia i team come voci di catalogo (es. `team_01j...`); la selezione del team avviene alla creazione della chat, non per turno.
- **team e workspace** — il workspace possiede lo stato wiki, skills e `MEMORY.md`, non un team. La chat seleziona il team alla creazione (`team_id` obbligatorio); al runtime Go risolve il team da `chat.team_id` e dà errore se assente. Nessun override del team per singolo turno o messaggio.
- **persistenza** — nessuno storico conversazione su disco. La chat non viene mai chiusa o scaduta dal gateway (nessun TTL, nessuna chiusura, nessun restore): lo storico è il flusso eventi della chat, rileggibile con `?after=<seq>`; per diramare una chat il client usa fork.
- **costo Fly.io per singola esecuzione** — documentato in §4.2: Fly.io non espone un costo per singolo turno o Sprite via api billing ufficiale (GraphQL `billables` rimosso, nessuna REST billing supportata, solo dashboard Cost Explorer e preview invoice). Tariffe a consumo note (CPU circa $0.07 per CPU-hour, RAM circa $0.04375 per GB-hour, sovrascrivibili via env). Envai calcola il costo Sprite come tempo di accensione × tariffe (`sprite_cpu_ms` e `sprite_ram_gb_ms`, default 1 vCPU e 0.5 GB) e lo somma al costo LLM e tool per ottenere il costo del turno.
- **cap MEMORY.md** — 12k caratteri, priorità ai fatti recenti quando l'agente deve potare. Se un'informazione resta utile ma non entra nel cap, l'agente può riversarla nella wiki se lo ritiene opportuno.
- **modello LLM per agente** — risolto in §6.4: due default di piattaforma (uno per orchestratore, uno per subagent) via `GET /api/v1/models`. Risoluzione a cascata richiesta > config > default, con fallback se il modello non è più disponibile. Deprecazione a 1 anno dalla release, non immediata come in Envai interno.
- **limite agenti per team** — nessun max fisso. L'orchestratore usa solo gli agenti che gli servono per il task, quindi un limite rigido non ha senso. Se serve contenere costi o latenza si agisce su policy (timeout, budget token, concorrenza) non su cap numerico.
- **max_tokens** — rimosso dalla configurazione agente (vedi §6.3). Se serve un limite di output, va gestito a livello di turno o policy globale.
- **infrastruttura** — Laravel per control plane, Go per execution plane. Lo stream non passa da php. Edge proxy instrada per path.
- **auth** — jwt a scadenza lunga configurabile in dashboard (fino a mai), firmato da Laravel, validato da Go via JWKS + Redis denylist per revoca immediata. Niente ticket breve, niente introspection per ogni chunk.
- **db condiviso** — unico Postgres, Laravel owner delle migration, Go con ruolo limitato che legge team e agenti e scrive completions metadata e wiki, skills e memory se modificate via fake filesystem api (nessuno storico conversazione su disco).
- **fake filesystem** — Go, esposto come api http interna al container team, non come vista sul db.
- **linguaggio execution plane** — Go (gateway + container team + fake filesystem sono tutti Go). Scelto su TypeScript per stabilità su workload long-lived con migliaia di socket paralleli.

Nessuna decisione aperta residua su questi punti. Restano da definire solo quote Sprite, policy Sprite, audit log e limiti per stream (vedi §9).

---

## 14. Glossario

- **workspace**: contesto isolato identificato da `workspace_id`, con wiki, skills e memory proprie
- **chat**: l'unica entità di esecuzione, identificata da `chat_id`, con una storia continua e molti turni. Non esiste alcun ciclo di vita separato oltre alla chat
- **chat_id**: identificativo della chat dentro un workspace (`workspace_id` + `chat_id`). Più chat possono procedere in parallelo sullo stesso workspace
- **Sprite**: microVM Fly.io per code execution, una per sessione di subagent, con filesystem reale vuoto all'avvio della sessione e distrutto a fine sessione
- **fake-filesystem-for-agents**: filesystem virtuale in Go esposto come api http interna al container team, usato dagli agenti al posto del filesystem reale e del db
- **orchestratore**: agente capo-team che pianifica e coordina
- **subagent**: agente membro del team, delegato dall'orchestratore
- **ATP (Agent Team Protocol)**: standard clean-room per lo streaming di team multi agente su HTTP, senza compatibilità OpenAI. Definisce trasporto (SSE), envelope, endpoint, tassonomia eventi e il modello di stato a chat e turni
- **turno (turn)**: unità "un messaggio utente a una risposta finale" dentro una chat, aperto dal messaggio e chiuso solo dall'evento terminale dell'orchestratore; uso e costo sono aggregati per turno (`turn.completed`), con totali di chat (`chat_usage`, `chat_cost`) solo informativi
- **control plane**: Laravel — CRUD, auth, modelli, fatturazione, JWKS
- **execution plane**: Go gateway — streaming SSE (ATP), orchestrazione team, fake filesystem api, Sprite, stato chat in memoria
- **skill**: pacchetto procedurale riusabile (`SKILL.md` + assets), scoped al workspace, esposto via fake filesystem api
- **wikillm / wiki**: knowledge base markdown del workspace, esposta via fake filesystem api
- **MEMORY.md**: memoria durevole del workspace, 12k cap, esposta via fake filesystem api

---

*documento generato per Envai AaaS — v0.8: modello chat-only senza run, infrastruttura Go + fake filesystem come api, auth jwt lunga con JWKS, db condiviso senza storico conversazione su disco, chat long-lived con stream SSE paralleli (ATP).*
