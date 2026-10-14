# Debug ui

Pagina singola per provare le api del monorepo senza client esterni: workspaces,
agents, chats, stream SSE e risoluzione manuale dei client tools.

## Avvio

```bash
./run.sh
```

Lo script avvia `server.mjs` e inoltra le chiamate `/api/v1/*` all'edge
configurato con `EDGE_URL`. Serve Node.js, nessuna dipendenza npm.
Configurazione con variabili ambiente:

- `HOST` (default `127.0.0.1`): indirizzo di bind del server. Per la prova VPN
  scegli un IP specifico, non gli indirizzi wildcard `0.0.0.0` o `::`.
- `PORT` (default `3333`): porta HTTP della pagina.
- `EDGE_URL` (default `http://localhost:8111`): origine dell'edge che riceve le
  chiamate `/api/v1/*`.
- `OPEN_BROWSER` (default `1`): con `1` apre il browser all'avvio, con `0` resta
  fermo.

Esempio locale sulla rete VPN della macchina, con il debug ui sulla porta 3333
e l'edge sulla porta 8111, senza apertura automatica del browser:

```bash
export VPN_HOST="indirizzo-vpn"
HOST="$VPN_HOST" PORT=3333 EDGE_URL="http://$VPN_HOST:8111" OPEN_BROWSER=0 ./run.sh
```

Sostituisci `indirizzo-vpn` nel primo comando con l'indirizzo VPN della macchina
(ad esempio quello usato dall'edge per il traffico di prova): i valori di `HOST`
ed `EDGE_URL` vanno sempre citati o passati via variabile, così il placeholder
non viene interpretato come ridirezione shell. In alternativa ometti `HOST` per
restare su `127.0.0.1`.

## Titolo automatico e rename della chat

Il gateway genera e salva il titolo della chat prima della prima risposta
dell'agente quando manca, e l'orchestratore può rinominarla durante il turno con
il tool `set_chat_title`. La pagina riflette entrambi i casi senza ricaricare:

- La riga nella lista chat e l'intestazione del pannello mostrano `chat.title`
  quando è una stringa non vuota, altrimenti restano il nome e poi l'id. Gli id
  delle chat restano sempre visibili nella riga e nel pannello.
- Durante lo stream della chat selezionata, l'evento `chat.title.updated`
  aggiorna la risorsa in cache, l'intestazione e la riga della lista sul posto:
  la selezione non cambia e il focus non viene perso.
- L'attività mostra `Chat title updated` con il titolo come testo semplice, senza
  markup eseguibile.
- I duplicati cadono sul dedup già presente per id evento. Gli eventi di un'altra
  chat e i payload con titolo mancante, non stringa o vuoto vengono ignorati e
  non toccano il turno attivo.
- Un evento vecchio non riporta mai indietro il titolo più recente, nemmeno quando
  arriva mentre la lista chat si sta aggiornando.

Per provare il titolo senza backend, con dati sintetici e senza chiavi, incolla
nella console del browser dopo l'apertura della pagina:

```js
state.selectedChat = { id: 'cht_demo', name: 'Chat', team_id: 'team_demo' };
state.chats = [state.selectedChat];
renderChatList();
renderTurnControls();
addEvent({ v: 2, id: 'evt_demo_1', seq: 1, ts: '2026-10-12T10:00:00Z', chat_id: 'cht_demo', turn_id: null, agent: null, type: 'chat.title.updated', data: { title: 'Titolo aggiornato' } });
```

## Risvegli programmati (cron)

Un risveglio arriva sullo stesso stream in due pezzi: `turn.started` con
`source: "cron"` quando apre un turno nuovo, oppure il solo
`chat.cron.wakeup` dentro il turno attivo con `dispatch_mode:
"turn_injected"`, senza un secondo `turn.started`. Il filtro UI riguarda solo
il messaggio automatico: `turn.started` con `source: cron` non è un messaggio
umano e `chat.cron.wakeup` va mostrato una volta sola, anche quando il replay
ripete l'evento. I lifecycle `agent.*` e `turn.*` restano quelli normali.

Per provare il percorso senza backend, con dati sintetici e senza chiavi,
incolla nella console del browser dopo l'apertura della pagina:

```js
const chatId = 'cht_01j5abcdefghjkmnpqrstvwxyz';
const turnId = 'cmpl_01j5abcdefghjkmnpqrstvwxyK';
const root = { instance_id: 'ag_01j5abcdefghjkmnpqrstvwxyN', name: 'orchestrator', role: 'orchestrator', parent_id: null };
addEvent({ v: 2, id: 'evt_01j5abcdefghjkmnpqrstvwxyK', seq: 1, ts: '2026-10-14T09:30:01Z', chat_id: chatId, turn_id: turnId, agent: null, type: 'turn.started', data: { turn_id: turnId, input: 'Riassumi le novità della wiki di oggi.', source: 'cron' } });
addEvent({ v: 2, id: 'evt_01j5abcdefghjkmnpqrstvwxy2', seq: 2, ts: '2026-10-14T09:30:01Z', chat_id: chatId, turn_id: turnId, agent: null, type: 'chat.cron.wakeup', data: { cron_id: 'cron_01j5abcdefghjkmnpqrstvwxyz', occurrence_id: 'occ_01j5abcdefghjkmnpqrstvwxyz', scheduled_at: '2026-10-14T09:30:00Z', delivered_at: '2026-10-14T09:30:01Z', prompt: 'Riassumi le novità della wiki di oggi.', target_mode: 'same_chat', dispatch_mode: 'turn_started' } });
addEvent({ v: 2, id: 'evt_01j5abcdefghjkmnpqrstvwxyM', seq: 3, ts: '2026-10-14T09:30:02Z', chat_id: chatId, turn_id: turnId, agent: root, type: 'agent.started', data: { name: 'orchestrator', role: 'orchestrator', model: 'openrouter/model', parent_id: null } });
```

## Uso

1. Incolla una bearer jwt api key nel campo dedicato e premi Test.
2. Registra un client tool sul tuo account (sezione Client tools): i tool
   sono user-scoped e condivisi tra i workspace del proprietario.
3. Autorizza l'agente con i nomi dei tool nel campo External tools enabled del
   pannello Agents.
4. Apri una chat e invia un messaggio: quando il modello chiama un client tool
   compare una card pending con args e signature.
5. Incolla il risultato a mano nella textarea della card e premi Resolve.

## Note di sicurezza

Il bearer jwt incollato resta in `localStorage` del browser sotto la chiave
`envai-debug-api-key` ed è inviato solo all'edge locale. Non incollare chiavi di
produzione.

La pagina non contiene token e non esegue login automatico: tutte le chiamate
`/api/v1/*` passano dal bearer jwt che incolli tu. Il server binda solo
l'indirizzo `HOST` scelto, quindi in locale esponi la pagina solo dove serve.

Il proxy accetta solo target di richiesta in forma origin su `/api/v1/...`:
target assoluti, relativi allo scheme o con host diverso dall'edge configurato
vengono rifiutati con `400 Invalid request target` prima di qualsiasi inoltro,
un target malformato viene rifiutato con lo stesso `400` e le altre path non
note rispondono `404`, senza mai inoltrare il bearer jwt verso origini diverse
da `EDGE_URL`.

## Test e copertura

I test coprono il JavaScript inline di `index.html` con `node:test` e `node:vm`,
senza dipendenze npm. Comando dalla root del repo:

```bash
node --test debug-ui/*.test.mjs
```

Gli stessi test si eseguono con `make test-debug-ui`; `make test` esegue in
sequenza Go, Laravel e debug UI.

La copertura delle righe modificate si ottiene in due passi. Il report V8
integrato copre i moduli di test (`test-harness.mjs`, `coverage-report.mjs`) e
elenca anche `index.html`:

```bash
node --test --experimental-test-coverage debug-ui/*.test.mjs
```

La percentuale di `index.html` in quel report è però calcolata sull'intero
documento, markup e stili compresi, e non filtra le righe modificate: è un
riscontro rapido, non il numero del delta. Il numero autorevole sulle righe
inline modificate viene dagli artifact grezzi di V8 e dal reporter con mapping:

```bash
NODE_V8_COVERAGE=/tmp/envai-debug-ui-coverage node --test debug-ui/*.test.mjs
node debug-ui/coverage-report.mjs /tmp/envai-debug-ui-coverage --check
```

Mapping degli artifact: ogni file di test carica lo script inline dentro
`node:vm` con `filename: debug-ui/index.html` e `lineOffset` pari alla riga di
inizio dello script dentro il documento, quindi i range negli artifact
`NODE_V8_COVERAGE` puntano allo stesso `index.html` con i numeri di riga inline
originali. `debug-ui/coverage-report.mjs` riconcilia quei range (offsets sullo
script inline estratto, poi riallineati sulle righe del documento) con le righe
cambiate ricavate da `git diff -U0` e stampa per ogni riga modificata lo stato
(covered, uncovered, non eseguibile, markup). Le righe eseguibili senza mapping
di range v8 contano come uncovered nel denominatore: la percentuale non arriva
mai a 100 per esclusione. `--check` fallisce sotto il minimo `--min` (default
80) e anche quando restano righe eseguibili senza mapping. Lo stesso report
misura il delta eseguibile di `test-harness.mjs` e `coverage-report.mjs` sugli
stessi artifact e stampa la mappa artifact grezzi per file misurato. La
verifica `verifyLineMapping` è eseguita anche dai test, così uno slittamento del
mapping rompe la suite. Gli artifact V8 restano fuori dal repo, nella directory
temporanea indicata in `/tmp`.

Oltre ai test del JavaScript inline, `debug-ui/server-runtime.test.mjs` copre
`server.mjs` avviando child usa e gettamento fermati a fine test e misura le righe
eseguibili del server sugli artifact V8 raccolti in una directory temporanea, con
gate 80 e risultato atteso 100. `debug-ui/run-script.test.mjs` copre `run.sh` in
modo comportamentale con un `node` falso nel `PATH`, visto che gli script shell
non producono artifact V8.

### Smoke browser senza autenticazione

Avvia `node debug-ui/server.mjs`, apri `http://localhost:3333/` e incolla nella
console del browser una sequenza di eventi deterministica che attraversa i
percorsi inline reali: figlio fallito, tool in errore, compaction, escaping del
markup e totali turno/chat. `addEvent` è globale nella pagina e non effettua
chiamate di rete:

```js
const chatId = 'cht_01J5ABCDEFGHJKMNPQRSTVWXY1';
const turnId = 'cmpl_01J5ABCDEFGHJKMNPQRSTVWXY2';
const root = { instance_id: 'ag_01J5ABCDEFGHJKMNPQRSTVWXY3', name: 'orchestrator', role: 'orchestrator', parent_id: null };
const child = { instance_id: 'ag_01J5ABCDEFGHJKMNPQRSTVWXY4', name: 'researcher', role: 'member', parent_id: root.instance_id };
const serverCallId = 'call_01J5ABCDEFGHJKMNPQRSTVWXY5';
const clientCallId = 'tc_01J5ABCDEFGHJKMNPQRSTVWXY6';
const kid = 'sig_01J5ABCDEFGHJKMNPQRSTVWXY7';
const hostile = '<img src=x onerror=alert(1)>';
const toolUsage = { input_tokens: 4, output_tokens: 1, cost_usd: 0.1, duration_ms: 10, sprite_ms: 0, tool_calls: 1 };
const childUsage = { input_tokens: 4, output_tokens: 2, cost_usd: 0.2, duration_ms: 30, sprite_ms: 0, tool_calls: 2 };
const rootUsage = { input_tokens: 8, output_tokens: 1, cost_usd: 0.3, duration_ms: 70, sprite_ms: 0, tool_calls: 0 };
const turnUsage = { input_tokens: 12, output_tokens: 3, cost_usd: 0.5, duration_ms: 100, sprite_ms: 0, tool_calls: 2 };
const chatUsage = { input_tokens: 60, output_tokens: 10, cost_usd: 2, duration_ms: 90100, sprite_ms: 0, tool_calls: 2 };
const seq = { n: 0 };
const crockford = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
const suffix = (n) => crockford[Math.floor(n / 32)] + crockford[n % 32];
const event = (type, agent, data) => ({
  v: 2,
  id: `evt_01J5ABCDEFGHJKMNPQRSTVWX${suffix(++seq.n)}`,
  seq: seq.n,
  ts: '2026-09-30T10:00:00Z',
  chat_id: chatId,
  turn_id: turnId,
  agent,
  type,
  data
});
[
  event('turn.started', null, { turn_id: turnId, input: 'smoke test ' + hostile }),
  event('agent.started', root, { name: 'orchestrator', role: 'orchestrator', model: 'openrouter/model', parent_id: null }),
  event('agent.delegated', root, { child_instance_id: child.instance_id, child_name: 'researcher', mode: 'foreground', title: 'smoke task', task: 'run the smoke task' }),
  event('agent.started', child, { name: 'researcher', role: 'member', model: 'openrouter/model', parent_id: root.instance_id }),
  event('agent.tool.start', child, { call_id: serverCallId, tool_name: 'read_wiki', kind: 'knowledge', args: { page: 'traffic' } }),
  event('agent.tool.complete', child, { call_id: serverCallId, result: hostile, is_error: true, usage: toolUsage }),
  event('agent.tool.request', child, { call_id: clientCallId, tool_name: 'my_tool', kind: 'client', args: { q: 1 }, signature: { alg: 'EdDSA', kid, sig: 'fixture-only-not-a-real-signature' } }),
  event('agent.tool.result', child, { call_id: clientCallId, output: 'manual smoke output', is_error: false }),
  event('agent.context.compacting', root, { turn_id: turnId, reason: 'tokens', context_tokens: 2200, threshold_tokens: 2000, window_tokens: 4000, threshold: 0.5 }),
  event('agent.context.compacted', root, { turn_id: turnId, new_context: 'smoke summary', context_tokens: 2200 }),
  event('agent.done', child, { status: 'failed', summary: 'smoke child failed', usage: childUsage, duration_ms: 30 }),
  event('agent.text.done', root, { text: 'smoke root answer' }),
  event('agent.done', root, { status: 'completed', summary: 'smoke root done', usage: rootUsage, duration_ms: 70 }),
  event('turn.completed', null, { turn_id: turnId, usage: turnUsage, cost: 0.5, chat_usage: chatUsage, chat_cost: 2, finish_reason: 'completed' })
].forEach(addEvent);
```

Il campo `signature` è un valore di fixture iniettato direttamente in
`addEvent`: la pagina lo mostra senza verificarlo e non è una firma EdDSA
valida. Gli id sono `xxx_<ulid>` ben formati, ma il payload non viene
serializzato in rete.

Esito atteso: riga `Orchestrator done: completed`, card `researcher` con stato
`failed` e testo `done: failed` (nessuno stile di successo), riga tool `error`
con il markup `<img ...>` mostrato come testo e non come elemento, card
compaction `compacted` con summary, card client tool risolta con output
autorevole, e barra usage con totali turno `15 tokens | $0.50` separati dai
totali chat `70 tokens | $2.00`.

Nota di test: il dedupe del replay ignora solo eventi duplicati per id e
terminali duplicati per chiave `type:turn_id`. Non recupera lacune nel replay e
non simula recovery: le righe `duplicates ignored` rendono visibile cosa è stato
scartato.
