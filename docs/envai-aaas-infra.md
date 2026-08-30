# Envai AaaS — infrastruttura

> documento infra — v1.0 — 9 agosto 2026
> complementare a `envai-aaas-progetto.md`, copre solo infrastruttura, auth, db e rete

## 1. Obiettivo

Separare control plane ed execution plane così che lo streaming non passi mai da php, mantenendo Laravel come source of truth per configurazione e fatturazione e Go come gateway per esecuzione, websocket e code execution.

Requisiti:

- chat (stream SSE) parallele sullo stesso `workspace_id`
- endpoint per chat (`messages`, `cancel`, `steer`, `approval`, `tool-output`, `fork`)
- fake filesystem come api, non come vista sul db
- Sprite Fly.io uno per sessione di subagent, vuoti all'avvio della sessione, solo per eseguire codice
- api key jwt a scadenza lunga configurabile in dashboard
- Go legge configurazione agenti e salva completion metadata senza contenuto direttamente su Postgres

## 2. Panoramica

```
internet
   |
edge proxy (Caddy / Traefik / Fly proxy) — TLS + rate limiting + routing per path
   |
   +-------------------------------+-------------------------------+
   |                                                               |
/api/v1/api-keys                                            /api/v1/chats/{chat_id}/messages
/api/v1/agents                                              /api/v1/chats/{chat_id}/events
/api/v1/teams                                               /api/v1/chats/{chat_id}/cancel · steer · fork
/api/v1/workspaces                                          |
/api/v1/workspaces/{id}/chats                                 |
/api/v1/models  ─────────────────> Laravel                  ────────────────> Go gateway
/api/v1/memory              (control plane, php 8.3)                      (execution plane, Go)
/api/v1/wiki/skills                                         |
/.well-known/jwks.json                                       +--> container team Go (orchestratore + subagent)
                                                             |         |
                                                             |         +--> fake filesystem Go — api http interna (non db)
                                                             |         +--> Fly.io Sprites — microVM per sessione di subagent
                                                             |
                                                             +--> Postgres (unico db, due ruoli) via PgBouncer
                                                             +--> Redis (JWKS cache + jti denylist)
```

- **Laravel** non tiene mai connessioni SSE o websocket aperte.
- **Go** non chiama Laravel al path caldo. Valida jwt via JWKS e legge o scrive su Postgres con ruolo limitato.
- **Fake filesystem** è api http interna al container team, non una tabella letta dagli agenti.
- **Sprite** è solo esecuzione, senza file utente precaricati, distrutto a fine sessione del subagent.

## 3. Componenti

| componente | runtime | responsabilità |
|---|---|---|
| edge proxy | Caddy o Traefik (o Fly proxy se deploy su Fly) | TLS, rate limiting, routing per path, header `X-Request-Id` |
| Laravel control plane | php 8.3, Laravel con `laravel-action-request`, `xxx_<ulid>` | CRUD `agents`, `teams`, `workspaces`, `chats`, `wiki`, `skills`, `MEMORY.md`, gestione api key, `GET /api/v1/models`, `GET /.well-known/jwks.json`, dashboard, fatturazione per turno |
| Go gateway | Go, `chi` + `nhooyr.io/websocket`, SSE via `http.Flusher` | validazione jwt, handshake SSE (websocket alias), orchestrazione team, multiplex eventi orchestratore e subagent, heartbeat, controllo turno (`messages`, `cancel`, `steer`), calcolo usage e costo per turno, scrittura completion metadata, stato chat in memoria |
| container team | Go nello stesso container del gateway (o pool di container) | orchestratore + subagent, stesso processo, coordinamento via memoria e fake filesystem api |
| fake filesystem | Go, `digitalygo/fake-filesystem-for-agents` come api http | espone `wiki`, `skills`, `MEMORY.md` e file virtuali agli agenti. Unico contratto file visto dagli agenti |
| Sprite Fly.io | microVM Fly.io | code execution, uno per sessione di subagent. Filesystem reale vuoto all'avvio della sessione, popolato con codice da eseguire, scartato a fine sessione. Tariffe note: CPU circa $0.07 per CPU-hour, RAM circa $0.04375 per GB-hour, sovrascrivibili via env `SPRITE_CPU_USD_PER_HOUR` e `SPRITE_RAM_USD_PER_GB_HOUR` (vedi progetto §4.2) |
| Postgres | unico db, gestito da Laravel | stato durevole workspace. Vedi §6 |
| Redis | singolo o cluster | JWKS cache per Go e denylist `jti` per revoca api key |
| PgBouncer | davanti a Postgres | pool per Go (transazionale) |

## 4. Edge e routing

Regola di routing per path:

- verso Laravel: `/api/v1/api-keys`, `/api/v1/agents`, `/api/v1/teams`, `/api/v1/workspaces`, `/api/v1/models`, `/api/v1/memory`, `/api/v1/wiki`, `/api/v1/skills`, `/.well-known/jwks.json`
- verso Go: `/api/v1/chats/{chat_id}` e sotto-path (`/messages`, `/events`, `/cancel`, `/steer`, `/tool-output`, `/approval`, `/fork`), `/api/v1/capabilities` e il webhook immagini `/api/v1/webhooks/image-generations/*`

I path legacy `/v1` non sono alias supportati: nessun redirect, in particolare
per POST e stream.

Tutte le richieste che toccano lo streaming sono autenticate con jwt sullo stesso edge, ma non passano da php. L'edge propaga `X-Request-Id` e `X-Workspace-Id` e `X-Chat-Id` per tracing.

Rate limiting a due livelli: edge (per ip e per `sub` del jwt) e applicativo (Go limita per `chat_id` e per `workspace_id`).

## 5. Auth — api key jwt a scadenza lunga

Le api key create in dashboard sono jwt, non opaque.

### 5.1 Creazione (Laravel)

`POST /api/v1/api-keys` con `name`, capability `scopes`, `expires_at` a scelta (30 giorni, 90 giorni, 1 anno, mai). La chiave non contiene né limita l'accesso a workspace/chat specifici: la stessa chiave può creare nuovi workspace in momenti diversi e accedere a quelli di cui il suo proprietario è autorizzato.

Laravel genera:

```
header:  { "alg": "EdDSA", "kid": "sig_01j..." }
payload: { "sub": "usr_...", "jti": "key_01j...", "scopes": ["chats:write"], "iat": ..., "exp": ... }
```

- se `expires_at` è mai, il jwt non ha `exp` e vale fino a revoca
- risposta: `envai_sk_01j...<jwt>` mostrato una volta sola
- su Postgres Laravel salva `jti` (`key_<ulid>`), hash sha256 del token, `kid` (`sig_<ulid>`), `expires_at` nullable, `revoked_at` nullable, owner `user_id`, `name` e `scopes`; il plaintext `envai_sk_<ulid><jwt>` è mostrato una volta sola e mai persistito
- il materiale delle chiavi di firma sta in `signing_keys` (Ed25519: public key PEM, private key PEM cifrata a riposo, una sola chiave attiva per volta con `kid` `sig_<ulid>`); `GET /.well-known/jwks.json` pubblica ogni chiave, attiva e ritirata, così i token già emessi continuano a verificarsi. La rotazione crea una nuova chiave attiva e ritira la precedente; i token firmati con chiavi ritirate restano validi fino a scadenza
- `DELETE /api/v1/api-keys/{key_id}` revoca: imposta `revoked_at` e scrive `jti` nella denylist Redis

### 5.2 Validazione (Go)

Il client chiama direttamente Go:

```
POST /api/v1/chats/{chat_id}/messages
Authorization: Bearer <jwt>
```

con il `chat_id` nel path.

Go valida al handshake, senza http verso Laravel e senza validare per ogni chunk:

1. verifica firma via JWKS in cache (refresh ogni 5 minuti, con un retry di refresh se il `kid` non è noto)
2. verifica `exp` se presente
3. verifica revoca: lookup `jti` nella denylist Redis, un set scritto da Laravel alla revoca. Go tiene in cache locale solo i verdetti positivi per circa 10 secondi (la revoca è permanente, quindi la cache positiva è sicura); i risultati negativi non vengono mai cachati e Redis viene sempre ricontrollato. Su Redis miss o errore, Go ricade sulla riga della api key su Postgres: `revoked_at IS NULL` richiesto, riga mancante rifiutata
4. verifica il capability scope richiesto
5. legge Postgres con il ruolo Go: autorizza la api key (`jti` attiva e di proprietà di `sub`) e il `chat_id` richiesto (di proprietà di `sub`)

Un comando Laravel schedulato, `api-keys:sync-deny-list`, riconcilia il set Redis con le chiavi revocate su Postgres ogni minuto.

Il controllo su workspace/chat avviene sempre su database, non nei claim: una chiave lunga può essere emessa prima che esistano workspace e può crearne e usarne di nuovi nel tempo. Se valido, Go passa a §6 per caricare la configurazione. Una chiave revocata smette di funzionare subito anche se il jwt è lungo.

Non esiste endpoint `/tickets` separato. La stessa api key vale sia per chiamare Laravel sia per aprire stream su Go.

## 6. Postgres condiviso — un solo db, due ruoli

Laravel è owner delle migration. Go non esegue mai migrate.

```
Postgres (unico)
  Laravel role = owner (DDL + tutto)
  Go role      = limitato (solo tabelle che gli servono)
```

Privilegi Go:

- read: `workspaces`, `chats`, `teams`, `team_agents`, `agent_definitions`, `models_defaults`, `api_keys` (solo `id`, `user_id` e `revoked_at`, per autorizzazione e fallback su Redis miss/errore)
- read e write via fake filesystem api: `wiki`, `skills`, `memory` (esposte solo come api, non lette dagli agenti via sql)
- write: `completions` (solo metadata, senza contenuto)

Go si connette via `pgx` attraverso `PgBouncer` in modalità transazionale. Tutte le query sono per `workspace_id` e `chat_id`.

`chats.team_id` ha ora la foreign key verso `teams`, introdotta dal task Team M3: la creazione della chat valida che il team esista e appartenga al proprietario della chat (422 altrimenti). Al runtime Go risolve il team da `chat.team_id`, obbligatorio dalla creazione della chat. Non esiste override del team per singolo turno o messaggio.

### 6.1 Tabella completions (scritta da Go, letta da Laravel)

Solo metadata, mai contenuto:

```sql
completions (
  id                  text primary key, -- cmpl_<ulid>; il completion dell'orchestratore è il turn_id
  workspace_id        text not null,
  chat_id             text not null,
  team_id             text not null, -- team risolto da chat.team_id
  user_id             text not null,
  model_orchestrator  text,
  models_subagents    jsonb,
  started_at          timestamptz not null,
  finished_at         timestamptz,
  duration_ms         integer,
  usage               jsonb,  -- { input_tokens, output_tokens, sprite_cpu_ms, sprite_ram_gb_ms }
  cost_usd            numeric(16,8), -- costo LLM da OpenRouter usage.cost + Sprite (tempo di accensione × tariffe) + tool
  status              text,   -- completed, failed, canceled
  finish_reason       text,   -- stop, error, canceled
  content_hash        text    -- sha256 opzionale per audit senza salvare testo
  -- nessun campo messages, delta o tool output
)
```

Il costo per turno è la somma del costo LLM riportato da OpenRouter (`usage.cost`, per ogni chiamata) più lo Sprite (tempo di accensione per tariffe, aggregato in `sprite_cpu_ms` e `sprite_ram_gb_ms`) più il costo tool, ed esposto in `turn.completed` (`usage` + `cost_usd`). Fly.io non espone un costo per singolo turno via api ufficiale, quindi il costo Sprite è calcolato da Envai; quello LLM è preso da OpenRouter.

L'uso per chat (display only, nessun budget cumulativo) è la somma dei `usage`/`cost_usd` dei completions della chat. Storico esposto da Laravel:

```
GET /api/v1/workspaces/{workspace_id}/chats/{chat_id}/completions
```

restituisce solo metadata, non il contenuto.

## 7. Fake filesystem come api

`digitalygo/fake-filesystem-for-agents` è Go ed è esposto come api http interna al container team.

- gli agenti non fanno query su Postgres e non vedono un filesystem reale
- tutte le operazioni su file (`read`, `write`, `list`, `stat`) sono chiamate http verso l'api del fake filesystem
- l'api internamente legge e scrive su Postgres (`wiki`, `skills`, `memory`) e su storage se necessario, ma per gli agenti è solo un'api
- scope per `workspace_id` e `chat_id` applicato dall'api, non dagli agenti

Questo mantiene disaccoppiamento tra runtime agenti e storage e permette di cambiare storage senza toccare il codice degli agenti.

## 8. Sprite Fly.io

- creati on demand da Go alla prima `exec` della sessione di un subagent, riusati per le chiamate successive della stessa sessione
- filesystem reale ma vuoto all'avvio della sessione, senza file utente precaricati; i file scritti in una `exec` restano visibili nelle `exec` successive della stessa sessione
- lo Sprite non è condiviso tra subagent diversi, né con l'orchestratore, e non sopravvive a resume via `task_id` o a un nuovo task
- al termine della sessione del subagent lo Sprite viene distrutto senza perdita di stato, perché lo stato del workspace è su Postgres
- se l'agente deve persistere un artefatto durevole, lo salva tramite fake filesystem api, non affidandosi allo Sprite

## 9. Flusso di un turno

```
1. client crea workspace e chat su Laravel (la chat seleziona il team via `team_id`) e api key (jwt con exp a scelta)
2. client invia un messaggio su Go (`POST /api/v1/chats/{chat_id}/messages`) con jwt
   Go: valida firma via JWKS, verifica exp, verifica jti su Redis, verifica scopes, autorizza il chat_id
3. Go: SELECT chats, teams, agent_definitions su Postgres
       risolve il team da chat.team_id (obbligatorio)
       risolve modello per ogni agente (richiesta > config > default per ruolo, fallback se non disponibile)
       inizializza fake filesystem api con wiki, skills, MEMORY.md
4. Go: avvia orchestratore e subagent nello stesso container, multiplexa eventi su SSE (uno per chat)
   agenti -> fake filesystem api e -> Sprite per sessione di subagent
5. Go: a fine turno INSERT su completions (solo metadata, duration, usage, cost_usd)
       se wiki, skills o MEMORY.md sono stati modificati, UPDATE via fake filesystem api
6. Laravel: legge completions per storico e fatturazione per turno
```

Più chat (e più stream) possono essere attive in parallelo sullo stesso workspace.

## 10. Deploy e scalabilità

- Laravel e Go sono deploy separati, dietro lo stesso edge. Possono girare entrambi su Fly.io o su provider diversi, purché condividano Postgres e Redis.
- Postgres gestito (Fly Postgres, Supabase, Neon o RDS) con PgBouncer davanti per Go.
- Redis per denylist e JWKS cache. Non usato come coda.
- Go scala orizzontalmente per numero di stream paralleli (una goroutine per stream). Laravel scala per richieste control plane, non per streaming.
- Sprite scalano con i piani Fly ($20–$2000 al mese regolano max Sprite attivi in parallelo, oltre si paga a consumo standard).

## 11. Osservabilità

- `X-Request-Id` propagato da edge a Laravel e Go.
- Go emette log strutturati per `chat_id`, `team_id`, turno, durata, usage e costo.
- metriche: stream attivi per workspace e chat, durata Sprite, token per agente, errori per tool, revoche jwt.
- **stato chat in memoria e restart**: il gateway tiene per chat il turno attivo, il buffer eventi e il contatore di sequenza in memoria, senza TTL né chiusura. Un restart del gateway interrompe il turno attivo con un evento terminale prima di accettare nuovi messaggi, e il buffer in memoria è perso: il client si riallinea rileggendo lo stream con `?after=<seq>` finché gli eventi sono disponibili. Nessuno storico conversazione su disco: solo metadata di fatturazione su Postgres.

## 12. Sicurezza e isolamento

- tra workspace: isolamento logico per `workspace_id` su Postgres, validato ad ogni handshake
- tra chat: isolamento per `chat_id`
- tra team: container diversi
- dentro il team: stesso container, fiducia reciproca
- code execution: sandbox Sprite con rete limitata, timeout e limiti risorse
- scrittura conoscenza: `can_write_knowledge` per skills, solo wiki-updater asincrono per wiki (orchestratore solo riassunti, mai index o log), cap 12k per MEMORY.md con priorità ai fatti recenti
- revoca api key immediata via Redis anche con jwt a scadenza lunga

## 13. Integrazione generazione immagini

Il tool `generate_image` del gateway sottomette le generazioni all'api immagini del control plane (`POST /api/v1/images/generations`, autenticata con la api key del chiamante) e riceve il callback su `POST /api/v1/webhooks/image-generations/{token}`. I byte immagine vengono scaricati solo dall'origine del control plane, validati (PNG, JPEG, WebP, SVG) e salvati nel fake filesystem del workspace sotto `/artifact`.

Variabili d'ambiente del gateway:

- `IMAGE_CONTROL_PLANE_BASE_URL`: origine del control plane per submit, status check e download
- `IMAGE_WEBHOOK_PUBLIC_BASE_URL`: origine pubblica su cui il gateway costruisce la `webhook_url` passata al control plane. Deve essere HTTPS pubblico perché il callback raggiunga il gateway: per il flusso end-to-end in sviluppo locale serve un tunnel
- `IMAGE_GENERATION_TIMEOUT`: timeout di attesa del webhook; alla scadenza il gateway esegue un ultimo status check autenticato (`GET /api/v1/images/generations/{record}`) prima di chiudere la tool call
- limiti opzionali: `IMAGE_MAX_FILE_BYTES`, `IMAGE_MAX_PENDING_GLOBAL`, `IMAGE_MAX_PENDING_PER_USER`, `IMAGE_MAX_PENDING_PER_TURN`

---

*infra v1.0 — Go execution plane con fake filesystem come api, edge con routing per path, Postgres condiviso con completions senza contenuto, jwt lunghi validati via JWKS.*
