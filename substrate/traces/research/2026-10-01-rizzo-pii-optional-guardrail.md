---
document_type: mycelium-research
status: completed
created_at: 2026-10-01
scope: Analisi della proposta di guardrail PII opzionale per richiesta, senza implementazione.
baseline_commit: d952587a497542920ae39e8fa3fc0af60b183a19
local_delta: Worktree alpha con modifiche applicative e ATP preesistenti; analizzate senza alterarle o sincronizzare il checkout.
---

# Rizzo PII come guardrail opzionale in Envai AAAS

## Ambito

L'utente chiede come integrare Rizzo PII in Envai AAAS come guardrail attivabile attraverso un parametro della richiesta. Questa indagine riguarda il percorso chat del gateway Go, i provider LLM, la propagazione a orchestratore, subagent e compaction, lo streaming e il confine di privacy. Non implementa la funzionalità e non avvia test, gateway, migrazioni o chiamate LLM.

Il checkout `/home/lorenzo/Documents/github-digitalygo/1-1-5-envai-aaas` è sul branch `alpha`, uguale al default indicato dal riferimento locale `origin/HEAD`, con HEAD `d952587a497542920ae39e8fa3fc0af60b183a19`. I risultati descrivono il worktree, non soltanto quel commit: diverse parti del runtime sono modificate o nuove e non committate. Il checkout non è stato sincronizzato, per non interferire con il lavoro in corso.

## Sintesi

L'integrazione è fattibile nel Go execution plane senza spostare lo stream in Laravel. Il parametro proposto è `guardrails.pii`, booleano con default `false`, su `POST /api/v1/chats/{chat_id}/messages`. Deve attivare una policy immutabile per l'intero turno e un adapter del provider limitato a quel turno. L'adapter pseudonimizza il contenuto prima delle chiamate LLM e, nella variante reversibile, ripristina localmente i riferimenti necessari alla risposta e ai tool autorizzati.

Il punto corretto non è un semplice filtro sul nuovo messaggio HTTP: anche storico, risultati dei tool, contesto dei subagent e compaction possono contenere PII. Nel codice corrente esistono tre percorsi produttivi che condividono il provider: parent loop, child loop e riassunto del contesto. La funzionalità non esiste oggi; un campo JSON extra nella richiesta corrente viene ignorato dal decoder e non attiva alcuna protezione.

Il confine proposto protegge le richieste ai provider LLM. Non modifica automaticamente il contenuto persistito da AAAS, né protegge le chiamate ad altri servizi esterni come Exa, Sprite o i provider di immagini. Inoltre un turno successivo senza il flag può inviare nuovamente lo storico originale: un opt-in per messaggio non equivale a una chat permanentemente protetta.

## Fonti e metodo

Verifica diretta dei file, quattro ricerche locator per codebase, tracce, direttive e aspettative, analisi separata di quei domini e controverifica del ciclo background con pattern-finder. Alcuni riferimenti di linea e conclusioni dei subagent divergono dal sorgente corrente; le conclusioni sotto adottano le letture dirette.

- Contratto e handler: `packages/contracts/openapi.yaml:2273-2283`, `apps/execution-plane/internal/gateway/handlers.go:88-119`.
- Apertura e contesto del turno: `apps/execution-plane/internal/chat/chat.go:159-240`, `apps/execution-plane/internal/orchestrator/runtime.go:257-329,364-445`.
- Provider e serializzazione: `apps/execution-plane/internal/orchestrator/provider.go:9-78`, `apps/execution-plane/internal/orchestrator/openrouter.go:238-303`.
- Chiamate produttive: `apps/execution-plane/internal/orchestrator/loop.go:96-119`, `apps/execution-plane/internal/orchestrator/child.go:44-98`, `apps/execution-plane/internal/orchestrator/compact.go:66-144`.
- Inheritance: `apps/execution-plane/internal/orchestrator/delegate.go:294-305,380-415`; ciclo background `apps/execution-plane/internal/orchestrator/runtime.go:426-442`.
- Persistenza del contesto: `apps/execution-plane/internal/chat/persist.go:38-137`.
- Standard: `AGENTS.md`, `.github/CONTRIBUTING.md`, direttive in `apps/control-plane/substrate/directives/{streaming,orchestration,infrastructure,auth}/` e aspettative in `apps/control-plane/substrate/expectations/orchestration/`.
- Tracce correlate: [verifica della compaction](2026-09-30-chat-compaction-review.md), [modello di esecuzione chat](../operations/2026-08-24-chat-execution-model.md).
- API Rizzo già verificata nel trial locale: [operazione di deployment](../../../../rizzo-pii/substrate/traces/operations/2026-10-01-rizzo-pii-vpn-trial.md), [sorgente Rizzo upstream](https://github.com/Rizzo-AI-Academy/rizzo-pii).

Le cartelle `substrate/directives` e `substrate/expectations` non esistono alla root, ma esistono sotto `apps/control-plane` e contengono regole valide per il prodotto completo. Non esistono una direttiva o un'aspettativa PII-specifiche, né un'integrazione Rizzo precedente.

## Stato attuale verificato

### Richiesta e scoping

`messagesChat` accetta soltanto `message`. `Chat.StartTurn` aggiunge l'input allo storico e costruisce `CompletionRequest`, passando lo storico al runtime. Il turno usa un contesto di cancellazione proprio, separato dal ciclo di vita della risposta HTTP di accettazione. La chiamata Rizzo dovrebbe usare il contesto del turno o del child, non un contesto HTTP già terminato dopo il 202.

`Runtime.provider` è condiviso fra chat. `ExecuteTurn` crea invece un nuovo `turnState`; i child mantengono un riferimento a quel medesimo stato. Gli esiti background vengono inseriti in `st.history` e riattivano il parent loop dentro lo stesso `executeTurn`, prima del terminale. Non richiedono una nuova richiesta pubblica né un nuovo flag.

Non viene quindi adottata la conclusione di una prima analisi delle direttive secondo cui il background obbligherebbe a persistere la policy per un nuovo turno. La formulazione storica "new orchestrator turn" del DRC di orchestrazione va interpretata insieme al modello chat più recente e al runtime effettivo. La policy deve vivere fino alla conclusione dell'intero turno, background incluso.

### Chiamate LLM

- Parent: `loop.go` usa `ChatStream` se disponibile, altrimenti `Chat`.
- Child foreground e background: `child.go` usa le stesse due interfacce.
- Compaction: `compact.go` chiama `Chat` con il testo renderizzato dello storico.

La richiesta wire include `Message.Content`, gli argomenti JSON delle chiamate tool e le definizioni dei tool. Proteggere solo `Content` non basta se descrizioni, esempi, valori predefiniti di schema o argomenti storici contengono dati personali. Ruoli, nomi tool, chiavi JSON, ID e associazioni fra chiamata e risultato devono restare semanticamente validi.

### Persistenza e superfici non coperte

`encodeContext` serializza `role`, `content` e il marker `compact` in `chat_contexts`. `StartTurn` persiste il messaggio dell'utente prima di eseguire il provider. Le risposte finali vengono aggiunte allo storico; i riassunti di compaction lo riscrivono. Questo contenuto non diventerebbe anonimizzato semplicemente installando un adapter all'uscita LLM.

Completions ed event trace restano metadata-only per contratto; il flusso SSE e i buffer possono contenere il testo originale. Le policy di cifratura e scadenza delle generazioni media non sono una policy per le chat e non vengono estese automaticamente.

## Proposta

### Parametro pubblico

Aggiungere `guardrails.pii` con default `false`. Esempio di payload proposto: `{"message":"Analizza questo contratto...","guardrails":{"pii":true}}`.

Assenza o `false` conserva il percorso attuale e non deve chiamare Rizzo. `true` vale per tutte le chiamate LLM del turno, non soltanto per il primo messaggio o il primo agente. Il parametro non cambia team, permessi, selezione modello o retention. La policy effettiva non può essere disattivata da un subagent o da un argomento di `delegate_task`.

Non esporre URL Rizzo, timeout arbitrari o esclusioni libere dei tag al client nel primo contratto. Endpoint e policy dei tag sono configurazione server versionata. Rizzo dovrebbe essere un servizio interno dello stack, senza una porta pubblica; il container del trial raggiungibile dalla VPN non è il layout di produzione proposto.

### Adapter per turno

Conservare il provider base condiviso e creare un provider protetto su `turnState` quando il flag è attivo. Parent, child e compaction dovrebbero usare quello stesso adapter. Sostituire `rt.provider` per ogni richiesta introdurrebbe una race fra chat e contaminazione di policy e mappe.

L'adapter deve preservare le capacità del provider: un wrapper che implementa sempre `ChatStream` può cambiare il percorso dei provider non streaming e dei fake usati nei test. La protezione dovrebbe coprire entrambi i metodi senza modificare involontariamente il comportamento quando è disattivata.

Il flusso concettuale è: contesto locale → Rizzo → richiesta pseudonimizzata → provider LLM → eventuale ripristino locale → runtime e client. Per questo Rizzo vede il testo originale e appartiene al confine fidato di AAAS.

### Mapping e uso agentico

La variante reversibile è preferibile per mantenere l'usabilità degli agenti. Una sostituzione irreversibile può essere adeguata a riassunti senza tool, ma può anche far produrre indirizzi, nomi di file o query contenenti placeholder invece dei valori richiesti.

Rizzo restituisce numerazione locale alla singola analisi, per esempio `[FULLNAME_1]`. Non si possono concatenare mappe indipendenti: quel token potrebbe rappresentare due persone diverse. Serve un registro per turno, isolato per tenant/chat/turno, con assegnazione stabile e sicura sotto concorrenza di parent e child. L'adapter deve rimappare i placeholder delle analisi Rizzo al proprio spazio di riferimenti e distinguere i placeholder già presenti nel testo dell'utente.

La mappa contiene PII: tenerla in memoria, senza log, trace, database o risposta pubblica. Al termine può essere eliminata soltanto se il contenuto destinato a essere riusato o persistito non dipende da riferimenti non più risolvibili. Con storico locale ripristinato, ogni nuovo turno protetto rianalizza tutto ciò che sta per spedire; mantenere uno storico pseudonimizzato persistente richiederebbe invece un'altra strategia di lifetime e retention.

Il ripristino deve essere JSON-aware per gli argomenti tool, validato prima del dispatch, senza riscrivere struttura o nomi operativi. Limitare inoltre il ripristino ai riferimenti autorizzati nella specifica chiamata: un child non deve poter indovinare un placeholder della mappa globale e ottenere una PII che non aveva ricevuto. I placeholder non sono una capability di accesso ai dati.

Per tool che inviano dati a terze parti, come una ricerca Exa, il ripristino non può essere indiscriminato: occorre una policy separata sulla destinazione. Proteggere OpenRouter e poi inviare la query originale a un altro servizio non costituisce una protezione generale dell'egress.

### Streaming, errori e prestazioni

Il ripristino dello stream deve gestire token spezzati tra più delta e produrre un testo finale coerente con i delta, compresi cancel e EOF. Una sostituzione separata per ogni chunk non è corretta. I token sconosciuti non devono risolversi mediante mappe di altri turni o riferimenti non autorizzati.

Con flag attivo, timeout, indisponibilità o risposta invalida di Rizzo impediscono la chiamata al provider. Nessun fallback in chiaro. Se il guasto si verifica dopo l'accettazione HTTP, il runtime deve mantenere il proprio ciclo terminale e segnalare un `turn.failed` con codice stabile, senza includere il body o il testo sensibile nell'errore. La compaction oggi assorbe gli errori provider: va decisa esplicitamente la gestione dell'errore guardrail, assicurando comunque che né il riassunto né una chiamata successiva spediscano testo non protetto.

Il modello PII aggiunge costo CPU e latenza prima del primo token. Evitare di rianalizzare porzioni identiche a ogni iterazione attraverso un cache limitato al turno, coerente con la policy, senza cache globale di testo o mapping. Limiti di concorrenza, dimensione e timeout devono essere misurati su documenti realistici; i tempi del trial non costituiscono un benchmark del prodotto.

## Superfici di intervento future

| Superficie | Motivazione |
| --- | --- |
| `internal/gateway/handlers.go`, `packages/contracts/openapi.yaml` | Accettare e documentare l'opt-in, rifiutare tipi invalidi e non promettere supporto inesistente. |
| `internal/chat/chat.go`, `internal/orchestrator/runtime.go` | Trasmettere la policy e creare lo stato protetto del turno. |
| `internal/orchestrator/loop.go`, `child.go`, `compact.go` | Usare l'adapter per ogni chiamata produttiva. |
| Nuovo client Rizzo e adapter nel Go execution plane | HTTP limitato, mapping, gestione JSON, streaming e errori. |
| `compose.yaml` e wiring gateway | Servizio interno e configurazione visibile; `.env` soltanto per eventuali segreti. |
| Contratti ATP e capabilities, se estesi | Dichiarare supporto e risultati tramite soli metadati, senza un nuovo flusso di contenuto. |
| Test gateway, runtime e provider | Dimostrare isolamento, copertura dell'egress e compatibilità col comportamento esistente. |

Il primo contratto può evitare nuove tabelle, migrazioni, CRUD Laravel e modifiche ai client esterni al monorepo. Il provider del lab è separato da quello produttivo: va incluso esplicitamente o dichiarato fuori ambito, non considerato automaticamente protetto. Immagini, scansioni e chiamate ai provider media sono anch'esse fuori dal confine testuale proposto; i file di workspace sono coperti soltanto quando il loro testo entra nei messaggi al modello.

## Verifiche raccomandate prima dell'implementazione

- Flag assente o falso: zero chiamate Rizzo e comportamento invariato, streaming incluso.
- Flag vero: nessun valore sintetico noto in chiaro nella richiesta catturata dal provider, inclusi storico, system prompt, risultati tool, argomenti e compaction.
- Parent, child paralleli e background condividono la policy fino al terminale; due chat parallele non condividono mappe o opzioni.
- Placeholder ripetuti, collisioni fra analisi e placeholder inseriti dall'utente non scambiano identità o ampliano la visibilità dei child.
- Tool JSON valido, chiavi e ID preservati, escaping corretto e ripristino limitato alla destinazione autorizzata.
- Placeholder spezzato nello stream, EOF e cancel: risposta finale e delta coerenti, nessun frammento indecifrabile o dato recuperato da un'altra mappa.
- Rizzo non disponibile, HTTP non valido o timeout: nessuna chiamata LLM in chiaro, nessun errore con contenuto, terminale coerente.
- Restore, fork e turno successivo protetto rianalizzano lo storico; un turno successivo senza opt-in è documentato come non protetto.
- Il dizionario non entra in trace, completions, log, database o API pubblica. Il confine at-rest della chat rimane quello dichiarato, senza garanzie implicite aggiuntive.

Questa indagine non esegue tali test: test e coverage N/A per il solo documento. La futura implementazione deve seguire AGENTS, i test del delta e il requisito di copertura fra 80% e 100%.

## Raccomandazione

Adottare un guardrail di pseudonimizzazione reversibile per turno al confine `Provider`, con opt-in `guardrails.pii`, default disattivato e fail-closed. Definire prima la policy di ripristino per tool esterni e la garanzia di privacy pubblica: "protezione dell'egress verso i provider LLM nel turno attivato" è un obiettivo verificabile; "nessuna PII esce mai dalla chat" richiederebbe un ambito più ampio.

Il rilevatore resta probabilistico e non dimostra anonimizzazione completa o conformità GDPR. Servono valutazioni di falsi negativi, falsi positivi e compatibilità dei tool su documenti reali autorizzati, oltre ai test di correttezza dell'adapter.
