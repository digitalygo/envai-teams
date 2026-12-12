---
document_type: mycelium-research
status: completed
created_at: 2026-10-06
scope: Proposta architetturale di registro PII persistente per più documenti, testo e turni, senza implementazione.
baseline_commit: d813b9beb004c08e8d2e5ba5ed4cbd4c18ba8be3
working_branch: fix/atp-event-conformance
local_delta: Solo .ai-telemetry preesistente e non tracciata; nessuna modifica applicativa prodotta da questa indagine.
---

# Registro persistente dei mapping PII

## Ambito

L'utente chiede come usare un database per gestire i mapping di Rizzo PII fra più file, testo aggiuntivo e richieste. Si tratta di una proposta, non di un'autorizzazione a creare tabelle o attivare la funzionalità. Nessuna migrazione, configurazione, servizio o chiamata provider è stata eseguita.

Questa variante estende la [ricerca sul guardrail opzionale](2026-10-01-rizzo-pii-optional-guardrail.md), che proponeva inizialmente mappe soltanto in memoria. Quel documento resta la descrizione del primo ambito investigato, non una direttiva che vieta ulteriori varianti. La persistenza dei mapping introduce una nuova categoria di dati sensibili e richiede una decisione esplicita su scope, retention e custodia delle chiavi.

Il worktree corrente è `fix/atp-event-conformance`, HEAD `d813b9beb004c08e8d2e5ba5ed4cbd4c18ba8be3`. È diverso dalla baseline `alpha` della prima ricerca. I file standard pertinenti risultano invariati rispetto a `d952587a497542920ae39e8fa3fc0af60b183a19`; il checkout non è stato sincronizzato o modificato. `.ai-telemetry` è preesistente.

## Sintesi

Usare il Postgres già presente in AAAS, con un registro applicativo distinto da Rizzo e isolato per proprietario e chat. Rizzo resta il rilevatore stateless; AAAS assegna placeholder persistenti e rimappa ogni risultato locale del rilevatore. La stessa categoria e lo stesso valore normalizzato ritrovati in documenti diversi dello stesso scope ricevono il medesimo token, anche se le analisi avvengono in parallelo o in turni successivi.

Non creare un archivio globale delle PII di tutti gli utenti. Conservare soltanto ciò che serve: mapping cifrato, indice di riconoscimento protetto, riferimenti alle fonti, versione della policy e scadenza. Non duplicare in queste tabelle tutti i PDF, i prompt o le risposte.

Il default consigliato è per chat. Un registro condiviso da un intero workspace può soddisfare casi di più chat sugli stessi documenti, ma amplia correlazione e visibilità dei dati e deve essere una scelta esplicita. La persistenza del registro non rende automaticamente attivo il guardrail nelle richieste future.

## Fatti verificati

- Le migrazioni Laravel sono l'unica fonte dello schema Postgres; Go non esegue DDL. Le regole pertinenti sono nei DRC di infrastruttura e auth sotto `apps/control-plane/substrate/directives/`.
- `workspaces` ha unicità `(id, user_id)`; `chats` ha unicità `(workspace_id, id, user_id)` e una foreign key composta che associa workspace e proprietario. Fonti: `apps/control-plane/database/migrations/2026_08_10_000001_create_workspaces_table.php:13-25`, `2026_08_10_000002_create_chats_table.php:13-32`.
- `chat_contexts.context` è JSONB e non applica una cifratura del contenuto nello schema; il gateway serializza role/content/compact. Fonti: `2026_08_24_000004_create_chat_contexts_table.php:13-23`, `apps/execution-plane/internal/chat/persist.go:44-60`.
- I default di retention del contesto e dei trace sono distinti e configurabili in `apps/control-plane/config/envai.php:48-51`. Non esiste una retention per un registro PII.
- Esistono pattern di cifratura autenticata e indice HMAC, ma sono per i media: `MediaEncryptionService.php:12-77,223-232`, `ProviderIdentifierLookup.php:11-28`. Il lookup attuale media non include scope o versione nella sua funzione; non va copiato come se fosse già un indice PII scoped.
- Le chiavi media hanno scadenza assoluta in Redis, con namespace riservato a generation/upload: `RedisMediaKeyStore.php:16-63`. Il DRC `images/DRC-generation-scoped-media-retention.md:88-99` esclude esplicitamente chat e workspace non-media. Non è un key vault persistente per le chat.
- Non esiste un registro PII in codice o schema. In Rizzo, `src/app/app.py:409-428` ricrea contatori e mapping a ogni `analyze`; uno stesso placeholder locale può indicare valori diversi fra risposte.

Questi fatti sono stati verificati direttamente e incrociati con locator, analyzer e pattern-finder. Non sono stati eseguiti test applicativi: test e coverage N/A per la sola ricerca.

## Modello logico proposto

La tabella seguente descrive responsabilità, non DDL da applicare.

| Componente | Responsabilità e dati minimi |
| --- | --- |
| `pii_scopes` | Proprietario, workspace, eventuale chat, stato attivo/scaduto, policy e normalizzazione versionate, scadenza, riferimenti alla versione delle chiavi. |
| `pii_entities` | Scope, categoria, fingerprint HMAC del valore normalizzato, token univoco, valore di ripristino cifrato con metadati di cifratura. È un registro di valori, non un'anagrafe di persone. |
| `pii_sources` | Scope, tipo file/messaggio/risultato tool, riferimento opaco alla fonte esistente, versione dell'estrazione e stato di elaborazione. Nessuna copia completa del documento richiesta. |
| `pii_occurrences` | Collegamento fonte-voce e posizione nel testo estratto, quando necessaria alla ricostruzione per documento. Facoltativa nel primo ambito testuale. |

Anche nomi di file, percorsi e metadati possono contenere PII: un riferimento opaco è preferibile alla loro copia in chiaro. Se si richiede ripristino esatto della grafia e degli spazi di ogni occorrenza, il singolo valore canonico non basta; occorre una fonte originale disponibile o una variante originale cifrata per occorrenza. Il solo indice testuale non garantisce la redazione corretta del layout PDF.

Le foreign key composte dovrebbero impedire associazioni fra scope, fonti e chat di utenti o workspace diversi. L'autorizzazione resta necessaria oltre ai vincoli DB. Una mappa non deve essere visibile a tutto il tenant soltanto perché risiede nel medesimo database.

## Flusso operativo proposto

1. AAAS autorizza la richiesta attraverso l'identità e la chat già presenti; risolve uno scope valido senza fidarsi di un identificatore arbitrario fornito dal modello.
2. Per ciascuna fonte estrae il testo e chiama Rizzo. Le analisi possono avvenire separatamente e in parallelo: non è necessario che Rizzo supporti un endpoint batch.
3. Per ciascun valore rilevato costruisce un fingerprint tramite HMAC su una codifica canonica di scope, categoria, versione di normalizzazione e valore normalizzato. Usare una chiave dedicata e segreta, distinta dalla chiave di cifratura. Un semplice hash senza chiave è inadatto a nomi, codici e altri valori facilmente enumerabili.
4. Un vincolo univoco sul valore scoped e un upsert atomico restituiscono la voce esistente oppure creano la nuova voce. Il chiamante deve usare il token restituito dalla riga vincente, non il token candidato creato dal proprio tentativo.
5. AAAS sostituisce i placeholder locali Rizzo con i token del registro, tramite le strutture analizzate e non con un merge ingenuo dei dizionari.
6. Il provider LLM riceve soltanto la rappresentazione protetta. AAAS ripristina i riferimenti autorizzati nelle risposte o negli argomenti dei tool consentiti, preservando la struttura JSON e gestendo i confini dello stream.

Preferire token con componente opaca casuale e unicità garantita dal DB, anziché un contatore calcolato con `max + 1`. Categoria e valore normalizzato uguali producono una deduplicazione testuale, non una prova che due occorrenze appartengano alla stessa persona. Omonimi e alias richiedono un'altra decisione di dominio; non effettuare fusioni fuzzy automatiche.

La chiave di lookup e la normalizzazione devono restare coerenti nel lifetime dello scope. Cambiare chiave HMAC produce fingerprint diversi e può duplicare le voci: aggiungere soltanto una key version al vincolo non risolve il problema. Serve una strategia esplicita, per esempio mantenere una chiave lookup per scope e ruotare soltanto la sua chiave di wrapping, oppure reindicizzare con transizione coordinata e lookup delle versioni precedenti. La rotazione per compromissione richiede una valutazione separata.

## Sicurezza, lifetime e recovery

### Cifratura e custodia

Cifrare i valori con cifratura autenticata prima della scrittura, usando librerie standard. Legare i metadati autenticati a scope e identità della voce per impedire lo scambio di ciphertext fra righe. Chiavi, testo originale e dizionari non devono finire in log, trace, errori o eventi pubblici.

La chiave di decifratura non può essere salvata in chiaro insieme ai valori nel database. Per recuperare i mapping dopo un riavvio occorre una custodia delle chiavi recuperabile e separata dal dump DB, da scegliere esplicitamente. Un secret manager o KMS sarebbe una possibile nuova dipendenza, non un servizio già presente. Il keyring volatile dei media non deve essere riutilizzato con un lifetime diverso senza una nuova policy.

Un token non concede accesso al suo valore originale. Il runtime può risolvere soltanto i riferimenti effettivamente autorizzati per quella chiamata e per quella destinazione. Un subagent non deve poter enumerare i token della chat per recuperare informazioni che non aveva ricevuto. Il ripristino verso tool esterni richiede una policy distinta: proteggere il provider LLM non autorizza automaticamente l'invio degli originali ad Exa o altri servizi.

### Scadenza e cancellazione

Definire un lifetime del registro compatibile con storico, documenti e aspettative di ripristino. A scope scaduto gli accessi devono fermarsi immediatamente, indipendentemente dal momento del cleanup fisico; job e retry non devono resuscitare mappe scadute. Il pruning durevole resta lavoro Laravel.

La cancellazione di una riga non elimina il contenuto da backup, WAL o repliche. Anche cancellare una chiave wrapped nel database non produce crypto-erasure se un backup conserva quella chiave e la chiave di wrapping resta disponibile. Qualsiasi garanzia di irreversibilità deve comprendere tutte le copie e la custodia delle chiavi, non soltanto un `expires_at` o un job di delete.

Quando una mappa o una chiave non è disponibile, fallire senza usare mappe di altri scope o inviare l'originale in chiaro. I contenuti pseudonimizzati che sopravvivono al registro diventano non reversibili: questo esito va dichiarato, non presentato come un errore temporaneo recuperabile automaticamente.

### Chat, fork e opt-in

Il default consigliato associa il registro alla chat per riutilizzarlo fra i suoi turni. Un fork deve avere uno scope indipendente: se la history contiene token persistenti, occorre copiarne in modo autorizzato le corrispondenze e rimappare i token, oppure impedire un fork che lasci riferimenti non risolvibili. La semplice copia dei messaggi non basta. Il restore deve verificare riferimenti, proprietario e scope senza fidarsi di placeholder inviati dal client.

Il registro persistente non cambia `guardrails.pii` da opzionale a permanente. Un turno futuro senza opt-in può ancora spedire contenuto originale, perché il contesto chat corrente resta contenuto durevole. Per una chat sempre protetta serve una policy persistente aggiuntiva. Cifrare il mapping non cifra automaticamente `chat_contexts` né rende anonimi i documenti di workspace.

## Compatibilità con gli standard del repository

Usare lo stesso Postgres; eventuali nuove tabelle devono arrivare da migrazioni Laravel incrementali. Go può usare soltanto permessi aggiuntivi strettamente necessari e scoped, senza DDL. Rizzo non diventa owner dello schema e non riceve accesso generale al database.

Il DRC di esecuzione chat indica il contesto come unico luogo durevole del contenuto conversazionale; auth e infrastruttura enumerano i permessi Go attuali. Un registro reversibile aggiunge un archivio sensibile: richiede una nuova direttiva o un aggiornamento esplicito del contratto, della retention e dei permessi prima di essere implementato. La proposta iniziale di ricerca con mapping soltanto in memoria non è un divieto normativo.

Non inserire valori o mapping in `completions` o `chat_events`, che restano metadata-only. Il piano S3 dei media ha un ambito separato e non va modificato per ospitare questa funzionalità.

## Collocazione nel servizio privacy e sostituzione

Il registro può essere gestito lato servizio Rizzo anziché nel runtime Go, ma non è una capacità del container upstream attuale. Esistono due varianti: un fork che modifica l'allocazione dei placeholder in `rizzo-pii/src/app/app.py:409-421`, oppure un wrapper privato che chiama l'API upstream e rimappa `segments` e `mapping` senza modificarne il codice. La seconda variante riduce il lavoro di mantenimento degli aggiornamenti upstream. Se distribuito con AAAS, anche questo servizio usa uno schema Laravel-owned nello stesso Postgres e un ruolo dedicato limitato; non crea autonomamente un secondo database o tabelle.

### Sostituzione attuale

Il modello individua le span con posizione iniziale, finale e categoria; regex e controlli aggiungono altri candidati. `_merge` sceglie span non sovrapposte e corregge i confini di parola (`app.py:296-381`). `analyze` identifica le ripetizioni tramite categoria e `_norm(valore)`, che compatta gli spazi e applica `casefold` (`app.py:386-421`).

L'output viene costruito conservando i pezzi di testo fra le span e inserendo un placeholder al posto di ciascuna span (`app.py:424-444`). Non è un replace indiscriminato di tutte le sottostringhe uguali del documento. Con mapping attivo, il dizionario conserva il valore originale della prima occorrenza per quel token; contatori e dizionario ripartono a ogni analisi.

Il ripristino del testo è il percorso inverso: lookup del placeholder e sostituzione con il valore associato. Il placeholder non è un ciphertext decifrabile. Nell'app attuale questa funzione è JavaScript della UI (`reverse`, `app.py:1778-1828`), senza un endpoint HTTP di ripristino. La funzione usa una singola passata e confini di token per evitare collisioni fra indici e sostituzioni ricorsive; normalizzazioni della grafia originale possono comunque ripristinare la prima variante registrata invece di ogni singola variante iniziale.

### Sostituzione con registro persistente

Nel fork, l'allocatore consulterebbe la voce scoped nel DB invece di assegnare sempre un nuovo numero locale. Nel wrapper, la rilevazione rimarrebbe upstream e un passaggio successivo ricostruirebbe il testo a partire dai segmenti, usando i token del registro. In entrambi i casi non serve riaddestrare il modello: cambiano la gestione del dizionario e l'allocazione dei segnaposto.

Il servizio esteso dovrebbe offrire analisi di più input nello stesso scope e ripristino autorizzato, mantenendo mapping e originali cifrati, scadenza e controllo del tenant. Gli endpoint sono proposti, non presenti. Il servizio Rizzo attuale non ha autenticazione: non è sufficiente aggiungergli una tabella di valori sensibili e lasciare l'API invariata.

### Differenza per i PDF

`pdf_export.redact_pdf` localizza le corrispondenze sul PDF, applica redazioni reali tramite `page.apply_redactions()` e pulisce altre superfici come metadati e allegati (`pdf_export.py:352-441`). Non disegna soltanto un rettangolo sopra il testo. L'output e il mapping non consentono di ricostruire fedelmente il PDF originale, perché la rimozione è distruttiva e non conserva il suo layout originale completo. Un requisito di ripristino esatto del PDF richiede conservare separatamente la fonte originale con una retention esplicita.

## Variante stateless con dictionary in ingresso e risposta delta

L'utente propone successivamente di fornire il dizionario in ogni richiesta e richiede che il sistema restituisca soltanto le voci nuove. Questo riduce il bisogno di persistenza dentro Rizzo: AAAS resta owner del registro; la fork riceve una snapshot del dizionario e opera con stato limitato alla richiesta. Il requisito riguarda le corrispondenze restituite, non esclude i testi protetti dei risultati.

Il campo proposto `dictionary` avrebbe la direzione placeholder → valore originale, coerente con il mapping upstream. Le voci fornite resterebbero immutabili e dovrebbero essere cercate come span anche quando il modello non le rileva: inizializzare `seen` e i contatori non aggiunge questa capacità. Le PII nuove avrebbero token non occupati dal seed. Conflitti, formati invalidi e corrispondenze ambigue richiedono errori espliciti.

La risposta del nuovo contratto conterrebbe `dictionary_delta`, soltanto le aggiunte rispetto al dizionario ricevuto, e un risultato protetto per input. Senza nuove voci il delta sarebbe `{}`. Non dovrebbe riecheggiare il seed, `source_text` o i valori originali delle entità già note dentro `segments`; il serializzatore upstream con mapping attivo li restituisce invece (`rizzo-pii/src/app/app.py:435-449,600-601`). Un endpoint aggiuntivo evita di cambiare silenziosamente il significato di `mapping` per API e UI esistenti.

### Più file e testo nello stesso batch

La complessità della variante che restituisce JSON è media: l'estrazione PDF/TXT/Markdown esiste già in `_text_from_bytes` (`app.py:517-552`), ma la route sceglie oggi un unico file o il testo (`app.py:560-601`) e `analyze` ricrea il mapping a ogni invocazione (`app.py:409`). Occorrono un intake multipart multi-file, testo opzionale, dizionario iniziale validato, allocatore comune e una risposta con identificatore e risultato per ciascun input.

La prima variante può elaborare gli input in sequenza dentro una singola richiesta, condividendo il mapping di lavoro e calcolando il delta una volta per l'intero batch. Non serve concatenare i documenti e perdere i loro confini. Limiti di numero file, dimensione individuale, dimensione totale, testo estratto e timeout devono essere espliciti; il cap Flask esistente è soltanto per richiesta (`app.py:144`). La policy iniziale consigliata è all-or-nothing per input non leggibili, senza un risultato apparentemente completo che abbia saltato un documento.

Un mapping comune garantisce coerenza nel batch, non fra batch concorrenti che partono dalla stessa snapshot: l'allocazione dei nuovi token fra richieste richiede ancora coordinamento per scope in AAAS. La valutazione non include un benchmark e non assegna una durata di implementazione.

Restituire anche i PDF redatti aggiunge un'altra parte di lavoro: serve un archivio ZIP oppure download autorizzati con lifetime definito. Il percorso `/pdf` attuale produce un solo binario, e il cache documenti ha un LRU di sei elementi (`app.py:161-182,698-733`), non un sistema batch di consegna. Nuovi formati, OCR e conservazione durevole dei file non sono inclusi implicitamente. Nessuna capacità dictionary, delta o multi-file è stata implementata o attivata da questa indagine.

## Decisione ancora necessaria

Decidere se il registro debba essere comune soltanto ai documenti e ai turni della stessa chat, oppure condiviso dalle chat di un workspace. La raccomandazione iniziale è per chat, con estensione workspace esplicita quando un caso d'uso lo richiede. Nessun mapping persistente, schema o servizio descritto qui è stato implementato.
