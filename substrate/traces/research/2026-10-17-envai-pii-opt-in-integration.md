---
document_type: mycelium-research
status: completed
created_at: 2026-10-17
baseline_commit: 1363f8e7f42232ddcbaec544e3b8e5acb4231625
working_branch: feature/coding-load-tests
scope: Proposta di integrazione opt-in di Envai PII per prompt, file e contesto degli agenti, senza implementazione.
---

# Integrazione opt-in di Envai PII in Envai Teams

## Ambito

L'utente richiede un booleano per richiesta, disattivato per default, che abiliti l'anonimizzazione di prompt e file prima di passarli agli agenti. La richiesta deve accettare `dictionary` e restituire `dictionary_delta`.

Questa ricerca descrive il checkout corrente, non il default remoto: dopo il fetch, `HEAD` diverge da `origin/alpha` di otto commit locali e sei remoti. Non sono stati eseguiti merge, modifiche applicative, migrazioni, test o chiamate ai provider. I file preesistenti sono descritti nello [stato iniziale della ricerca](../status/2026-10-17-pii-integration-workspace-state.md).

Il servizio di riferimento è il fork `digitalygo/envai-pii`, disponibile nel checkout fratello `~/Documents/github-digitalygo/envai-pii`. Le letture di quel repository non autorizzano modifiche a entrambi i progetti. L'ambiente VPN già avviato è un trial, non il layout di produzione.

## Sintesi

Inserire una fase privata di preprocessing nel Go execution plane, prima della pubblicazione del nuovo input nello storico e prima di qualunque inferenza, inclusa la generazione del titolo. Il controllo deve essere deterministico, non un tool che l'orchestratore può scegliere di chiamare.

Proposta di contratto: `anonymize: false` per default, `dictionary` opzionale nella direzione placeholder verso originale e `dictionary_delta` con sole aggiunte. Il client conserva il dizionario. Il gateway usa una copia limitata al turno e non passa agli agenti né il seed né i valori del delta. Gli agenti lavorano con placeholder; il ripristino per la visualizzazione resta una scelta del client.

Un filtro soltanto sul nuovo prompt non basta. Storico precedente, file letti durante il turno, risultati dei tool, contenuti wiki e wakeup cron possono introdurre PII dopo il preprocessing iniziale. Servono sia il preprocessing iniziale sia un confine comune per gli input successivi alle inferenze.

## Evidenze verificate

| Area | Stato attuale e fonti |
| --- | --- |
| API chat | `internal/gateway/handlers.go:99-123` accetta soltanto `message`, ignora campi sconosciuti e restituisce un ACK JSON 202. Lo stream è una GET SSE separata. |
| Versione pubblica | `internal/gateway/protocol.go:10-21`, `internal/protocol/version.go:13-40` e `packages/contracts/openapi.yaml:18-20,34-60` richiedono `X-Envai-Contract-Version: 3` e il namespace `/api/v1/atp/v3` per nuove mutazioni. Le vecchie mutation route rispondono 426. |
| Storico | `internal/chat/chat.go:220-273` acquisisce il claim, accoda il messaggio originale e ne avvia la persistenza prima del runtime. Questo ordine va cambiato nel percorso protetto. |
| Titolo | `internal/orchestrator/chattitle.go:218-236,252-272` chiama il provider sul messaggio utente e può usare il messaggio come fallback del titolo. Non basta proteggere il solo parent loop. |
| Provider | Parent, child, compaction e titolo usano `rt.provider`: `loop.go:115`, `child.go:97`, `compact.go:126`, `chattitle.go:264`. Il provider è condiviso fra chat. |
| File | Non esiste un allegato nella richiesta chat: `ChatMessageRequest`, `packages/contracts/openapi.yaml:3830-3840`, ha soltanto `message`. Le letture `read` restituiscono il contenuto di `fs.Read`, `internal/orchestrator/tools.go:352-364`. |
| Wiki | `internal/orchestrator/runtime.go:407-416` installa `wiki.Filesystem`. Le letture `/wiki` usano il servizio wiki e non il solo filesystem legacy, `internal/wiki/filesystem.go:29-57`. Esistono anche tool wiki dedicati. |
| Conversioni | `SourceUploadService.php:23-89` salva l'originale e accoda la conversione. `SourceFormatInspector.php:49-50` seleziona Mistral OCR per PDF e DOCX; `ConversionRunner.php:163-168` gli passa un URL temporaneo dell'originale. |
| Input in corso | `internal/chat/delivery.go:126-150` accoda e persiste wakeup sintetici nel turno attivo; `handlers.go:221-272` riceve risultati dei client tool. Nessuna protezione PII esiste su questi percorsi. |
| Persistenza | `internal/chat/persist.go:44-55,112-134` salva il contesto con contenuto. `trace/writer.go:52-145` conserva soltanto metadati degli eventi. Non esiste un registro PII applicativo. |
| Replay | `packages/contracts/openapi.yaml:98-104` dichiara replay limitato alla RAM: eviction e restart perdono gli eventi e non espongono un segnale cursor-expired. Non è un archivio affidabile del dizionario. |
| Servizio PII | Il [contratto corrente del fork](../../../../envai-pii/docs/GUARDRAIL_API.md) implementa JSON singolo testo oppure multipart multifile, seed immutabile, risultati testuali e delta aggregato. Non implementa OCR, ripristino, PDF redatti o persistenza del mapping. |

I percorsi `internal/` nella tabella sono relativi ad `apps/execution-plane/`; i servizi PHP sono sotto `apps/control-plane/app/Services/Wiki/` e `Conversion/`.

Le evidenze sono state ricontrollate con locator e analyzer per i quattro domini, più un pattern-finder indipendente. Non vengono adottate due interpretazioni troppo restrittive emerse dalle analisi: l'assenza di una direttiva PII non vieta una proposta di estensione; una nuova fase interna non richiede un secondo identificatore di esecuzione.

## Contratto pubblico proposto

### Campi

| Campo | Semantica proposta |
| --- | --- |
| `message` | Mantiene il nome esistente del prompt. Nel ramo JSON resta il testo del messaggio. |
| `anonymize` | Booleano opzionale. Assente o `false`: percorso normale, nessuna chiamata PII. `true`: policy immutabile per quel turno. Tipi diversi dal booleano, compreso `null`, vengono rifiutati. |
| `dictionary` | Oggetto opzionale placeholder verso originale. Assente equivale a `{}`. Formato, conflitti e limiti devono rispettare Envai PII. Il seed non viene riecheggiato. |
| `files` | Nuovo intake da progettare: file binari ripetuti nel ramo multipart. Non è un campo già supportato dal messaggio JSON. |
| `dictionary_delta` | Oggetto contenente soltanto nuove coppie allocate rispetto al seed. Senza aggiunte vale `{}`. Non contiene il dizionario completo. |

Per il solo testo si conserva JSON con `message`, `anonymize` e `dictionary`. Per file e testo nello stesso messaggio si propone un nuovo ramo multipart sulla stessa route: `message`, `anonymize` come valore rigorosamente `true` o `false`, `dictionary` come stringa JSON e parti `files` ripetute. Il gateway traduce `message` nel campo `text` dell'API PII.

L'intake multipart è lavoro aggiuntivo reale. Il body limit attuale del gateway è 1 MiB e non va alzato indiscriminatamente per tutti gli endpoint. Servono limiti specifici, lettura bounded senza spool implicito dei dati sensibili e una policy esplicita sui file non anonimizzati. Aggiungere gli allegati non deve attivare l'anonimizzazione quando il flag è falso.

Per evitare richieste ambigue si raccomanda di rifiutare un `dictionary` non vuoto con `anonymize: false`, anziché ignorarlo silenziosamente. Questa è una scelta proposta, non un requisito già espresso dall'utente.

### Compatibilità e negoziazione

Il server attuale ignora `anonymize`: inviare oggi il campo non protegge nulla. Aggiungere una capability e una conferma della modalità accettata, ma non considerarle da sole una garanzia durante rollout misti: un vecchio backend può già aver avviato inferenze prima che il client noti la conferma mancante.

Prima dell'implementazione scegliere una distribuzione omogenea con routing verificato oppure una nuova negoziazione/versione o route che i server vecchi rifiutino prima di avviare il turno. Il ramo disattivato deve restare compatibile con i client esistenti. Non introdurre un secondo sinonimo `guardrails.pii` insieme ad `anonymize`.

## Sequenza raccomandata

1. Il gateway autentica, autorizza la chat e valida forma e limiti della richiesta. La chiave interna PII è server-side e distinta dal JWT del chiamante. Non accetta URL PII o URL arbitrari di download dal client.
2. Acquisisce il normale claim del turno e la sua esclusività. Il preprocessing appartiene a quel turno, con timeout e cancellazione; un altro messaggio riceve ancora 409. Nessuna chiamata PII avviene tenendo il mutex generale della chat.
3. Prima di accodare il nuovo messaggio, persisterlo o invocare il titolo, prepara una snapshot protetta del contesto necessario e invia prompt e allegati al servizio privato. Per il batch iniziale usa un solo dizionario di lavoro e conserva gli identificatori dei risultati per documento. Un errore su un allegato fa fallire l'intero batch.
4. Valida la risposta, fonde il delta senza sovrascritture e pubblica soltanto i contenuti protetti. I file diventano viste testuali private del turno con identificatori opachi, non URL degli originali né PDF apparentemente redatti. Non riscrive gli originali del workspace o le viste condivise delle altre chat.
5. Mantiene `turn.started` come primo evento. Nel percorso protetto il suo input deve essere già anonimizzato; il nuovo evento proposto `turn.input.anonymized` segue e restituisce il delta iniziale prima di qualunque inferenza o evento agente. Prima della preparazione può esserci uno stato interno attivo senza contenuto pubblico. In caso di errore il lifecycle deve produrre un terminale senza usare il prompt originale nel fallback di `turn.started`.
6. Avvia titolo, orchestratore e subagent soltanto dopo il completamento della preparazione. Il ramo `false` non istanzia la sessione PII e non dipende dalla disponibilità del servizio.

L'ACK 202 può restare immediato con `status`, `turn_id` e conferma della modalità, poiché il prodotto usa SSE per gli esiti. Il delta va definito esplicitamente come risultato asincrono della stessa richiesta, non promesso nell'ACK prima che esista. Se il requisito diventa avere il delta direttamente nella risposta HTTP, occorre attendere la preparazione prima del 202; la latenza e la semantica di cancel durante l'attesa diventano una scelta diversa.

Il journal e l'esatta emissione terminale devono coprire anche il preprocessing: non basta fallire una goroutine prima di `ExecuteTurn`, perché `closeTurnWithoutRuntimeTerminal` non chiude il turno quando esiste un journal (`internal/chat/chat.go:404-407`).

## Protezione durante il turno

Il booleano è per richiesta, ma vale per tutto il turno che la richiesta apre. Non deve essere disattivabile tramite delega, risultati tool o un argomento del modello.

- Il nuovo prompt e gli allegati vengono preparati insieme prima degli agenti.
- Il contesto precedente da reinviare, inclusi restore e fork, viene controllato prima dell'inferenza. Filtrare soltanto il messaggio corrente lascerebbe esposti i turni precedenti in chiaro.
- Le letture di file, skills, memory, sorgenti e artefatti wiki restituiscono contenuti protetti prima di diventare risultati per l'agente. Una wrapper sul solo `Legacy` non copre wiki e tool wiki dedicati.
- Liste, nomi, percorsi e metadati richiedono alias opachi o trattamento dedicato; non basta sostituire il corpo del file. Non esporre un secondo percorso che consenta di rileggere l'allegato originale.
- I risultati dei client tool e gli input sintetici, compresi i cron che entrano in un turno protetto, ereditano la stessa sessione prima di raggiungere il contesto agente. Un cron che apre un turno indipendente resta disattivato per default finché non esiste un opt-in esplicito nel suo contratto.
- Parent, child, background, titolo e compaction devono passare dallo stesso controllo finale delle richieste provider. Conservare ruoli, ID, nomi tool e struttura JSON; non anonimizzare indiscriminatamente il JSON serializzato. Errori PII non devono essere assorbiti dai normali fallback di titolo e compaction.

Creare una sessione PII per turno, propagata esplicitamente nello stato. Non modificare `rt.provider`, che è condiviso. Eventuali facade o adapter devono preservare capacità streaming e comportamento dei fake provider. Una cache può essere limitata al turno e alle sorgenti identiche, non globale per testo o mapping.

Le firme dei client tool continuano a coprire esattamente gli argomenti emessi: qualunque trasformazione deve precedere la firma. Gli argomenti restano mascherati nel primo ambito proposto. Un tool che richieda un indirizzo reale, come `send_email`, non riceve automaticamente l'originale: il ripristino locale autorizzato da parte del client o una futura policy server-side devono essere espliciti.

Questa protezione non è un filtro universale sull'egress di ogni servizio. OCR esterni, ricerche web, provider media e codice con accesso ad altre sorgenti richiedono un confine dichiarato; il booleano non autorizza implicitamente ripristino e invio degli originali a quelle destinazioni.

## Dizionario, delta e ripristino

Il seed è copiato e immutabile. Ogni nuova analisi usa lo stato completo e validato del turno. L'allocazione e il merge sono serializzati per sessione, anche quando i child lavorano in parallelo: due analisi con lo stesso seed non possono assegnare `[FULLNAME_8]` a persone diverse. Un limiter di capacità del servizio è separato da questo stato e non condivide i dizionari fra chat.

Per le sorgenti acquisite dopo il batch iniziale, un evento incrementale proposto `turn.dictionary.delta` precede i token o l'uso del nuovo testo protetto. Il terminale del turno ripete il delta cumulativo delle trasformazioni effettivamente accettate, anche per cancel o errore se il client ha già visto contenuti che lo usano. Tutti questi campi richiedono schemi, capability e test di contratto aggiornati.

Il client fonde delta incrementali o cumulativi in modo idempotente: stessa coppia è un no-op, stessa chiave con originale diverso è un conflitto. Conserva il dizionario per chat e lo ripresenta nelle richieste successive. Placeholder persistenti, seed incompleto, token letterali dell'utente e collisioni fra turni devono avere una policy validata prima dell'implementazione; non riassegnare un placeholder già presente nello storico a un altro originale. Fork e restore devono coordinarsi con il dizionario posseduto dal client.

La risposta degli agenti resta pseudonimizzata. Il client può ripristinarla per la UI usando seed più delta, senza reinserire la versione ripristinata nel contesto del team. Se esegue ripristino durante lo stream deve gestire placeholder spezzati fra chunk. Il backend non ha bisogno di un percorso di deanonymizzazione nel primo ambito.

Il dizionario e il delta sono dati personali, non metadati anonimi. Restano fuori da prompt, tool context, `completions`, trace durevole, log ed errori. Possono viaggiare soltanto sui canali autenticati autorizzati del chiamante, con TLS e senza caching dei payload sensibili; la fan-out SSE attuale è per chat, non per singola richiesta o singola chiave API. L'eventuale necessità di un destinatario più ristretto richiede un'altra scelta di contratto.

Il replay RAM e il delta terminale riducono gli inconvenienti di riconnessione ma non garantiscono recupero dopo crash o eviction. Il client deve salvare i delta mentre arrivano. Una garanzia durevole di recupero richiede un meccanismo aggiuntivo con retention e cifratura approvate; non va ottenuta mettendo il mapping nei trace o nello storico letto dagli agenti.

## File, OCR e limiti effettivi

Il servizio attuale accetta TXT, Markdown e PDF con testo estraibile e restituisce testo protetto, non file PDF redatti. Non copre testo dentro immagini, scansioni, allegati incorporati o l'intero contenuto visivo di PDF misti. Per un primo ambito verificabile usare formati testuali e PDF digitali entro limiti, senza inviare il binario originale ai modelli. Non dichiarare copertura delle parti raster; rifiutare input che richiedono OCR oppure introdurre prima un estrattore privato con copertura verificata.

Il percorso wiki esistente può aver già inviato l'originale a Mistral OCR prima che arrivi il messaggio chat. Un flag impostato in seguito non può annullare quel trattamento. Il nuovo percorso allegati protetto deve andare direttamente al servizio privato, oppure l'intake della sorgente deve avere una policy privacy esplicita prima della conversione. Sanificare una successiva lettura wiki protegge le inferenze successive, non rende privato retroattivamente l'upload.

Limiti del [contratto PII corrente](../../../../envai-pii/docs/GUARDRAIL_API.md), sezioni Fixed limits e Deadline:

- Dieci file, 5 MiB ciascuno, body multipart 20 MiB, 100000 caratteri estratti complessivi, 200 pagine per PDF.
- Seed in ingresso: 256 voci, 4096 caratteri per originale e 65536 complessivi. Il delta di una singola risposta può superare tali tetti: non è automaticamente riutilizzabile come seed della richiesta seguente.
- Un'analisi per processo; il servizio risponde 429 se occupato. Deadline applicativa cooperativa predefinita di 60 secondi, distinta dal timeout HTTP e non capace di interrompere tutte le operazioni native.

Per una prima integrazione che riusa il servizio senza cambiarlo occorrono cap espliciti sullo stato riutilizzabile del turno, verificati prima di pubblicare o usare un delta, e errori tipizzati se seed più aggiunte non possono essere ripassati integralmente. Non troncare seed o storico e non dividere il dizionario in batch indipendenti: si perderebbero coerenza e riserva degli ID. Input e storico grandi richiedono una strategia di segmentazione con confini e placeholder preservati, oppure un rifiuto esplicito; il cap PII non coincide col context window LLM.

Se si vuole supportare un dizionario crescente senza questo limite pratico, occorre prima estendere il contratto Envai PII e verificarne risorse e compatibilità. Non è una capacità già disponibile né una modifica autorizzata da questa ricerca.

## Sicurezza, errori e stato durevole

Con flag attivo un errore del servizio, timeout, risposta invalida, conflitto, limite superato o file non supportato impedisce il passaggio di quel contenuto al provider. Prima dell'inferenza iniziale questo significa zero chiamate LLM, titolo incluso. Un errore successivo chiude il turno senza inviare il nuovo contenuto non protetto; non cancella retroattivamente le chiamate protette già effettuate.

Mantenere cancel, claim fencing, un solo terminale e una policy di backpressure con attesa limitata. Non ritentare l'intero turno per un 429 PII e non usare mai un fallback in chiaro. Gli errori pubblici riportano codici stabili senza body upstream, file, originali o token.

Persistendo il nuovo input protetto, i turni attivati aggiungono placeholder al contesto. Ciò non anonimizza retroattivamente lo storico esistente né gli originali nel workspace e negli storage di upload. Un turno futuro disattivato può reinviare parti storiche originali: opt-in per richiesta non significa chat permanentemente protetta. Disattivare il flag non ripristina contenuti già mascherati.

Non serve un registro DB PII nel primo ambito. Se in futuro viene approvato, richiede schema incrementale Laravel, autorizzazione scoped, retention, cifratura e custodia chiavi dedicate. Non riutilizzare automaticamente la policy media per le chat.

Il termine tecnico del flusso reversibile è pseudonimizzazione. Il detector può mancare PII o mascherare dati utili: non è una certificazione GDPR o una garanzia di assenza di dati personali.

## Allineamento a direttive e aspettative

Le regole pertinenti sono sotto `apps/control-plane/substrate/`, non nelle cartelle omonime alla root:

- DRC di chat execution e streaming: stessa chat, uno stato di turno, eventi ordinati, contesto con contenuto e trace metadata-only.
- DRC di client tools e orchestrazione: nessun cambio a team, delega, permessi o firme.
- DRC di auth e infrastruttura: ownership prima delle chiamate, streaming in Go, fake filesystem come API, schema soltanto Laravel e servizio PII interno autenticato.
- EXP di una chat con una history e molti turni, ed EXP di team esplicito: nessun secondo modello di esecuzione o override di team.

Non esiste una DRC o EXP PII-specifica. I vecchi riferimenti a run, `/v1`, team implicito e registro proposti nelle ricerche non prevalgono su `AGENTS.md`, DRC chat, EXP team e contratto ATP v3 corrente. Gli esempi della ricerca del 1 ottobre sono storici: non rappresentano endpoint o opzioni già disponibili.

## Superfici di intervento e verifica futura

| Superficie | Intervento da pianificare |
| --- | --- |
| Gateway e contratti | Richiesta tipizzata, multipart bounded, negoziazione sicura, conferma della modalità, nuovi eventi e capability. |
| Chat e lifecycle | Admission del turno, preprocessing prima dello storico, gestione journal/cancel/errori, delta iniziale e terminale. |
| Nuovo client PII | HTTP autenticato, limiti, timeout, validazione della risposta, merge e sessione isolata. |
| Runtime e inferenze | Propagazione della policy; parent, child, titolo, compaction e input dinamici. |
| File e wiki | Viste protette degli allegati, letture sanitizzate a tutti i percorsi effettivi, alias e nessun bypass verso originali. |
| Configurazione | Servizio privato e wiring nella composizione root; segreto PII nella configurazione dei segreti, URL e limiti nella configurazione versionata. |

I test futuri devono catturare gli input realmente inviati ai provider, non soltanto verificare che il client PII sia stato chiamato. Coprire default false con zero chiamate, tipi invalidi, seed/delta e collisioni, batch all-or-nothing, storico misto, titolo e fallback, compaction, child paralleli/background, wiki e tool result, cron injection, firme, cancel durante preprocessing, errori journal e assenza di PII in trace/log. Coprire anche il superamento dei limiti del seed da parte del delta e il tentativo di opt-in contro un server che non supporta la feature.

Test e coverage di questa ricerca: N/A, soltanto Markdown e analisi in lettura. La futura implementazione richiede i delta test di `AGENTS.md`, inclusi contratti e percorsi upstream, e coverage eseguibile fra 80% e 100%.

## Scelte da confermare prima del piano esecutivo

La proposta raccomanda opt-in `anonymize`, mapping posseduto dal client, output degli agenti mascherato e delta restituito via SSE prima dei token, con nuove aggiunte durante il turno. Non assume un registro persistente né il ripristino automatico dei tool.

Restano decisioni di contratto: delta asincrono oppure direttamente nel 202; route e modalità per allegati e messaggi solo-file; negoziazione che escluda vecchi server; comportamento con dizionario incompleto o troppo grande; confine OCR dei PDF misti; garanzia di recupero del delta dopo crash. Vanno fissate prima dell'implementazione, senza presentare come disponibile ciò che richiede nuove capacità.
