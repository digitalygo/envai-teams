---
document_type: mycelium-research
status: completed
created_at: 2026-09-30
scope: read-only investigation
baseline_commit: d952587a497542920ae39e8fa3fc0af60b183a19
local_delta: ATP priority 1, completed and uncommitted
---

# Verifica della compaction delle chat

## Ambito

L'utente chiede di controllare come e se funziona la compaction, inserendo questo controllo prima delle nuove funzionalità ATP. La verifica riguarda trigger, stima dei token, modello, contenuto del riassunto, persistenza, errori, test ed evidenze locali. Non modifica codice, configurazione, database o piano di implementazione già completato; non avvia gateway, test, provider o chiamate LLM a pagamento.

Il backlog discusso diventa: punto 1 conformità degli eventi completato; punto 2 affidabilità stream/recovery; punto 3 compaction; punto 4 funzionalità ATP mancanti. Questo documento chiude l'indagine del punto 3, non le correzioni individuate.

## Sintesi

La compaction è implementata e il percorso base è coperto da test con provider e store simulati, passati nella precedente verifica completa del 2026-09-30. Non è uno stub, ma non garantisce una gestione affidabile delle chat lunghe: il prompt può perdere messaggi per troncamento prima della soglia di compaction; la finestra resta globale anziché dipendere dal modello; il contatore usato tra turni è consumo aggregato, non dimensione dell'ultimo prompt. Sono inoltre presenti perdita del contesto tool, divergenze fra history runtime e chat e nessuna verifica che il riassunto sia effettivamente più piccolo.

Nello stack Docker Compose locale il gateway Go non è avviato. Le query aggregate read-only sul Postgres locale non trovano eventi di compaction né righe in `chat_contexts`. Questi dati non dimostrano il funzionamento live e non dicono cosa accada in un ambiente remoto.

## Fonti e metodo

- Trigger, stima, richiesta di riassunto: `apps/execution-plane/internal/orchestrator/compact.go:11-209`.
- Chiamata del trigger e costruzione del prompt: `apps/execution-plane/internal/orchestrator/loop.go:74-191,242-280`.
- Default, avvio del turno e notifiche background: `apps/execution-plane/internal/orchestrator/runtime.go:32-33,174,395-441`.
- Aggregazione root/child: `apps/execution-plane/internal/orchestrator/lifecycle.go:193-234`.
- History chat, hint e applicazione del compact: `apps/execution-plane/internal/chat/chat.go:180-280,619-654`.
- Persistenza: `apps/execution-plane/internal/chat/persist.go:38-137`, `apps/execution-plane/internal/chatcontext/store.go:51-95`.
- Idratazione/fork/restore: `apps/execution-plane/internal/chat/manager.go:243-266,289-338`, `apps/execution-plane/internal/chat/restore.go:32-67`.
- Risoluzione del modello e richiesta provider: `apps/execution-plane/internal/orchestrator/models.go:16-47`, `store.go:38-46`, `openrouter.go:257-296`.
- Catalogo: `apps/control-plane/database/migrations/2026_09_24_000001_add_openrouter_catalog_metadata_to_models_table.php:16`, `apps/control-plane/app/Actions/v1/Model/IndexModelAction.php:45`.
- Config Compose: `compose.yaml:174-201`; chiavi selezionate di `.env`, senza leggere o riportare credenziali.
- Requisiti: `apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md:39-48,151,161,176` e `apps/control-plane/substrate/expectations/orchestration/EXP-one-chat-one-history-many-turns.md:17,24-28`.
- Test: `internal/orchestrator/compact_test.go`, `internal/chat/compact_test.go`, `internal/chat/persist_test.go`, `internal/chatcontext/store_test.go`, `internal/atp/scenario_test.go`, `internal/atp/schema_test.go` e test compaction della debug UI.
- Prove precedenti: [operazione chat](../operations/2026-08-24-chat-execution-model.md) e [piano ATP priority 1](../plans/2026-09-30-atp-event-conformance.md).

Quattro locator hanno verificato directives, expectations, traces e codebase. Due analyzer indipendenti hanno ricostruito trigger/accounting e contenuto/persistenza; ulteriori analyzer hanno verificato requisiti e forza delle prove. Le conclusioni principali sono state confrontate direttamente con le sorgenti. Gli esempi numerici sono stati verificati con calculator e convert_units, senza eseguire l'applicazione.

## Come funziona oggi

### Trigger

`NewRuntime` legge una configurazione globale all'avvio. La finestra predefinita è 128000 token e la soglia 0,8; la soglia numerica predefinita è quindi 102400 token.

Il controllo avviene prima di ogni richiesta dell'orchestratore nel loop, non soltanto all'inizio di un messaggio utente. Il turno può rieseguire il loop dopo tool o notifiche background. I subagent non hanno questo compact: applicano dedup/purge della history tool e il backstop `boundHistory`.

Il trigger richiede configurazione abilitata, stima almeno pari alla soglia, crescita rispetto all'ultimo tentativo e almeno un messaggio precedente all'ultimo `role=user`. Non può quindi riassumere una history composta soltanto dal messaggio corrente.

La stima usa i prompt token dell'ultima chiamata parent più `len(Content)/4 + 2` per ciascun messaggio successivo non coperto. Il valore `len` in Go conta byte, non caratteri Unicode. Quando manca il baseline provider, la stima considera soltanto la history testuale.

### Riassunto

Su trigger:

1. Emette `agent.context.compacting` con le metriche pre-compaction.
2. Chiama lo stesso modello dell'orchestratore, senza streaming e senza tool.
3. Invia un system prompt di riassunto e la history precedente all'ultimo `role=user`, resa come testo `[role] content`.
4. Accetta un risultato non vuoto e sostituisce la history runtime con un messaggio `system` marcato `Compact: true`, seguito dalla coda dall'ultimo `role=user`.
5. Emette `agent.context.compacted` con `new_context`.
6. La chat intercetta l'evento, riscrive la propria history, registra il `seq` e pianifica un upsert asincrono in `chat_contexts`.

La chiamata di riassunto è conteggiata nei consumi root e turno. Non esiste un modello separato configurato per il compact.

### Errori

Un errore del provider o un riassunto vuoto lascia la history runtime invariata e non interrompe intenzionalmente il turno. Il codice scrive un log e non emette `agent.context.compacted`; non esiste un evento dedicato di fallimento del compact. La UI del punto 1 mostra il tentativo come non confermato se il checkpoint non arriva.

La stima del tentativo è salvata prima della chiamata, quindi un nuovo tentativo nella stessa esecuzione richiede che la stima cresca. I test verificano lo skip sul primo errore, non un successivo retry riuscito.

La scrittura del contesto ha timeout di cinque secondi ed è best-effort. Il checkpoint nello stream prova la riscrittura runtime/chat, non il commit nel database. Idratazione con errore DB o JSON corrotto degrada a history vuota, con log.

## Problemi verificati

### Il troncamento del prompt può precedere il compact

`maybeCompact` viene valutato prima di `buildParentMessages`, ma quest'ultimo applica sempre `boundHistory`: prova a trattenere gli ultimi 48 messaggi e una coda entro 256 KiB. Il taglio non modifica la history conservata in chat o database, ma toglie contenuto dal prompt ricevuto dall'LLM senza un evento di compaction.

Un controesempio derivato dal codice è una history di 49 messaggi non-tool con contenuto ASCII `ok` e baseline zero. La stima è 98 token, sotto 102400, perciò il compact non scatta. `boundHistory` invia 48 messaggi e il primo è escluso. Non è stata eseguita una nuova prova runtime per questo caso; è una conseguenza diretta delle due funzioni.

Per messaggi ASCII, 256 KiB sono 262144 byte, circa 65536 token nella stessa stima byte/4, meno della soglia predefinita. I token di system e tool possono cambiare il totale reale, ma non eliminano il controesempio.

Il backstop non preserva esplicitamente il messaggio di compact. Una coda lunga dopo un compact può escludere anche il riassunto. Non è inoltre un limite assoluto: se nessuna coda non-tool rientra nella dimensione, il fallback può restituire una history ancora troppo grande.

### La finestra non segue il modello scelto

Go risolve l'identificatore del modello e ne verifica disponibilità, ma non legge `models.context_length`. Usa sempre la finestra globale da env. La colonna esiste dal 2026-09-24 ed è esposta dall'API modelli; il commento in `compact.go` che ne afferma l'assenza è superato.

Una finestra globale può far scattare il compact troppo tardi per un modello più piccolo o inutilmente presto per uno più grande. Il rischio dipende dal modello effettivamente scelto; questa indagine non presume quale sia quello usato in produzione.

Compose inoltra `CHAT_CONTEXT_WINDOW_TOKENS`, ma non `CHAT_COMPACTION_THRESHOLD`. La sola presenza della seconda variabile nel `.env` Compose non la inoltra al processo gateway. Non esiste override workspace; la configurazione resta globale. Un threshold maggiore di 1 viene accettato dal parser positivo e poi disabilita il compact attraverso `Enabled()`, senza una validazione esplicita di startup.

### Il baseline tra turni usa il consumo, non la dimensione del contesto

Dentro un turno, il baseline viene aggiornato dal `PromptTokens` della singola chiamata parent. Tra turni, `appendTerminalTurn` salva invece `usage.input_tokens` del terminale: include tutti i giri root, i child e l'eventuale richiesta di compact.

Questi sono token consumati, non token presenti nel prossimo prompt dell'orchestratore. Il baseline può quindi sovrastimare il contesto e causare un compact inutile. Esempio illustrativo verificato aritmeticamente: root con 100 prompt token più child con 103000 prompt token produce un hint di 103100; aggiungendo una nuova stringa `hi` la stima arriva a 103102, oltre 102400, anche se il prompt root era piccolo. La persistenza del risultato child nella risposta finale può aumentare il prompt reale, ma non rende quei 103000 token automaticamente contesto dell'orchestratore.

La sottostima è anch'essa possibile. L'indice coperto viene salvato dopo aver aggiunto la risposta finale alla history chat, sebbene quella risposta non facesse parte dell'ultimo input provider. Tale risposta non viene stimata alla chiamata successiva. Inoltre il fallback senza baseline ignora system prompt e definizioni tool, mentre gli argomenti `ToolCalls` non hanno `Content` e vengono quasi interamente ignorati.

Il baseline e l'indice sono azzerati su restore e non vengono ricostruiti su idratazione/fork. Dopo un compact non sono immediatamente ricalcolati per il nuovo contesto; la successiva chiamata parent li aggiorna, ma il hint del turno seguente può ancora includere il consumo della richiesta di riassunto.

### Il contesto tool non viene conservato integralmente

`turnState.history` riceve tool call, risultati e notifiche background. `Chat.history` riceve il messaggio utente e il testo finale dell'orchestratore, oltre agli eventuali compact. La history completa del loop non viene trasferita alla chat alla fine del turno. Il successivo messaggio riparte quindi dalla history user/final-answer, non da tutti i risultati intermedi.

Anche quando il compact avviene dentro un turno, `renderConversation` legge soltanto ruolo e contenuto: omette nome, argomenti e identificatore delle tool call; i risultati tool conservano il testo ma perdono il binding alla chiamata. La persistenza serializza soltanto `role`, `content` e `compact`.

Il riassunto non può garantire la conservazione di decisioni, risultati e identificatori che non riceve. Questa limitazione era già documentata nel protocollo per la persistenza, ma la direttiva richiede un contesto che includa tool call, risultati e riepiloghi delle delegazioni.

### Runtime e contesto persistito possono scegliere code diverse

Il runtime individua l'ultimo `role=user`, includendo warning del loop e notifiche background sintetiche. Questi messaggi non sono nella history chat; `applyCompacted` individua invece l'ultimo messaggio utente reale.

I due lati possono quindi preservare code differenti. Nel primo turno, un messaggio sintetico può rendere possibile un compact nel runtime mentre l'utente reale rimane a indice zero nella chat. In quel caso `applyCompacted` registra `compact_at_seq` ma non assegna il nuovo messaggio compact alla history. Nessun test attuale copre questo caso.

### Il successo non certifica che il contesto sia più piccolo

Il provider gateway non imposta un budget output specifico per il riassunto. La sola condizione di successo è testo non vuoto. Non controlla dimensione prima/dopo, rispetto della finestra, preservazione dei fatti o presenza di una coda ancora troppo grande.

Un errore del compactor lascia il turno continuare, eventualmente attraverso il troncamento del prompt. Questo preserva la disponibilità del turno, ma non garantisce la memoria. La chiamata di riassunto usa inoltre il prefisso integrale della history, non il solo prompt già limitato, e può essa stessa superare il contesto del modello.

## Prove disponibili e mancanti

### Test esistenti e precedentemente passati

I test con provider simulati verificano trigger sopra/sotto soglia, ordine degli eventi, riscrittura `[compact, ultimo utente]`, consumo della chiamata di riassunto, skip su errore, uso dell'hint e configurazione disabilitata. Il test chat verifica history, marker e upsert con uno store simulato. I test SQL usano pgxmock; quelli ATP/UI verificano schema e rendering dei checkpoint.

La suite completa e quella Go con race detection sono passate nella precedente implementazione del punto 1. Non sono state rieseguite in questa indagine. Il punto 1 ha modificato schema, UI e accounting lifecycle della compaction, non trigger, stima, cutoff o modello.

### Casi non coperti

- Modelli con finestre differenti e threshold inoltrato dal deploy.
- History lunga con messaggi piccoli prima del trigger e conservazione del compact dopo il backstop.
- Hint aggregato contaminato da child, più chiamate root o compaction precedente.
- Risposta finale, system prompt, definizioni tool e argomenti tool nel conteggio.
- Compaction con tool/delegazioni, warning o notifiche background come ultimo `role=user`.
- Primo turno con compact sintetico, più compact nello stesso turno e retry dopo errore/risultato vuoto.
- Riassunto più lungo del prefisso, ancora fuori finestra o qualitativamente incompleto.
- Round trip su DB reale, errori di upsert e continuità dopo idratazione/eviction con tool.
- Chiamata di compaction con un provider LLM reale e relativo wire request.

Non vengono dedotti risultati positivi dei casi mancanti dai test del percorso base.

### Evidenze locali del 2026-09-30

`docker compose ps -a` non mostra gateway, gateway-dev, edge o PgBouncer avviati. La porta 8081 osservata sul nodo appartiene a Deno, non al gateway di questo repository. Non è stato interrogato un servizio remoto.

Una transazione Postgres `READ ONLY`, conclusa con `ROLLBACK`, ha restituito:

- Tabelle `chat_events` e `chat_contexts` presenti.
- Nessun evento locale `agent.context.compacting` o `agent.context.compacted`.
- Zero righe in `chat_contexts`, quindi nessun checkpoint da ispezionare.
- Nel catalogo locale disponibile, 459 modelli con `context_length` non nullo; 41 sotto la finestra globale 128000 e 390 sopra.

Sono stati letti soltanto aggregati e metadati, non messaggi o contenuti delle chat. Assenza di dati locali e retention non permettono conclusioni sul passato o sulla produzione.

## Raccomandazioni per il punto compaction

1. Correggere il rapporto tra compaction e backstop: nessuna perdita silenziosa dal prompt prima del riassunto; il compact deve restare disponibile.
2. Separare consumo contabilizzato e dimensione del contesto; risolvere la finestra dal modello effettivo e stimare tutti i componenti non ancora inviati.
3. Definire un cutoff stabile e un contesto condiviso tra runtime, chat e persistenza, includendo i risultati necessari delle delegazioni/tool.
4. Verificare riduzione e budget del riassunto, con comportamento esplicito quando il compact fallisce o non basta.
5. Aggiungere i casi mancanti e una prova controllata di provider e DB prima di dichiarare la funzione verificata live.

Queste sono raccomandazioni d'indagine, non un piano esecutivo né modifiche applicate. Per il backlog restano separati affidabilità dello stream e nuove funzionalità ATP.
