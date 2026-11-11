---
document_type: mycelium-research
status: completed
created_at: 2026-11-01
scope: read-only classification retry analysis and retained native metadata
runtime_release: 2.0.0-alpha.13
runtime_source_revision: 36489c47a4c3e4c874f9f3a793432d3ad06b3d3d
---

# Tentativi e ripresa della classificazione wiki

## Ambito

La domanda è se il classificatore riprovi automaticamente dopo un errore.
Sono distinti classificazione, recupero del worker, nuovo sync esplicito,
retry dei proposer e conversione OCR.

Sono stati letti solo sorgenti locali e metadati nativi già acquisiti.
Nessun accesso SSH o API, sync, OCR, inferenza del prodotto, test eseguibile,
modifica applicativa o reset di checkpoint. Nessun corpo di documento o
summary è stato letto. L'unico nuovo file è questa ricerca.

## Sintesi

Il classificatore effettua una sola chiamata HTTP per valutazione.
Non esiste un ciclo di retry o backoff per HTTP 400, HTTP 429, 5xx o timeout.
Il file viene differito nell'operazione corrente. Un nuovo sync esplicito
può riprendere il documento convertito in inbox senza ripetere l'OCR.
I retry dei proposer sono invece richiesti dal leader entro budget per slot.

Nell'ultima operazione i 561 file con `classification_unavailable` hanno
esattamente una invocazione di classificazione ciascuno, tutte `http_400`.
Non sono 561 retry dello stesso documento. La spiegazione upstream dei 400
non è conservata.

## Fonti e verifiche

Le ricerche locator hanno coperto direttive, aspettative, tracce e codice;
analyzer-a ha verificato il flusso. I risultati sono stati controllati nel
codice e nel ledger conservato. Nessuna EXP specifica governa questo retry.

- [Classificatore][classifier], righe 33-93: un documento completo, shortcut
  a catalogo vuoto, limite byte e una sola `Provider.Decide` alla riga 75.
- [Client Decisions][client], righe 27-114: timeout 120 secondi, una sola
  `HTTP.Do` alla riga 70 e nessun ciclo di retry.
- [Worker inbox][worker], righe 165-235: checkpoint `submitting`, singola
  classificazione e differimento su errore.
- [Snapshot della coda][queue], righe 163-236: selezione degli inbox con
  conversione completata, indipendente dalle operazioni precedenti.
- [Test contro replay ciechi][tests], righe 82-129: una richiesta anche per
  HTTP 429 e 500. Il test è stato letto, non eseguito.
- [Documentazione wiki][wiki]: nuova operazione e retry dei proposer.
- [Direttiva infrastrutturale][directive]: intenti durevoli e divieto di
  replay automatico degli esiti di pagamento ambigui.

Classificatore, worker, coda, client e leader inbox sono byte-identici alla
revisione di runtime registrata sopra. Il confronto usa oggetti Git locali,
non una nuova attestazione del runtime remoto. Le evidenze private sono
sotto `tmp/wiki-remaining-20261101/`, nei file `native-terminal-audit.json`
e `report.json`.

## Comportamenti distinti

### Classificazione nella stessa operazione

Il worker legge il catalogo, salva `classification_status=submitting` e
invoca il classificatore una volta. Un catalogo vuoto assegna `new_category`
senza provider; input non validi o oltre il limite locale possono fallire
prima della richiesta HTTP.

- HTTP 400 e 429 producono invocazione `failed` e file `deferred` con
  `classification_unavailable`.
- Errori 5xx, trasporto o timeout producono un esito ambiguo e
  `classification_outcome_unknown`, senza nuova chiamata automatica.
- Non è implementata una ripartenza dopo una pausa, neppure per un 429.
- Le valutazioni di altri documenti non sono retry di quello fallito.

### Recupero dello stesso worker

La coda può recuperare un'operazione attiva dopo perdita della lease.
Non equivale a tre richieste al classificatore. Prima riconcilia RAW già
applicati; un file `running` o con classificazione `submitting` viene
differito anziché reinviato. Il recupero tecnico dell'operazione non
garantisce un retry del modello.

### Nuovo sync esplicito

Il nuovo sync fotografa i sorgenti del workspace in inbox con conversione
completata. Le nuove assegnazioni non ereditano la classificazione fallita
della vecchia operazione. Riutilizzano il Markdown: nessun nuovo caricamento
o OCR è necessario. I RAW già promossi non rientrano nello snapshot inbox.

La presenza di file differiti non avvia automaticamente un nuovo sync.
Ripetere la richiesta con la vecchia chiave idempotente restituisce invece
l'operazione precedente, senza nuova elaborazione. Lo snapshot include tutti
gli inbox eleggibili, non un filtro arbitrario di singoli file.

### Proposer e OCR

Il leader può richiedere altri tentativi soltanto per proposer falliti
marcati `retry_eligible`, conservando le proposte valide. Il limite per slot
comprende il primo tentativo e vale tre per impostazione predefinita.
Timeout, trasporto e 5xx rimangono esiti sconosciuti, senza replay cieco.
Questa politica non si applica al classificatore, che viene prima del team.

Le conversioni hanno un diverso recupero tecnico programmato, esposto con
`recoverable` e `next_retry_at`. Non implica una pianificazione analoga per
la classificazione.

## Conseguenze operative

Prima di riprendere i 561 file serve comprendere l'HTTP 400: non è dimostrato
che ripetere la stessa richiesta risolva il problema. Le 255 categorie finali
sono un'osservazione, non la prova di uno specifico limite upstream.
Nessuna nuova chiamata diagnostica o ripresa è stata avviata nell'analisi.

Un'eventuale proposta deve distinguere rifiuti confermati ed esiti ambigui,
correlare e contabilizzare ogni nuova chiamata, e non confondere recupero
dei metadati e ripetizione dell'inferenza. Questa ricerca non implementa o
autorizza tale modifica.

## Verifica del documento

Test eseguibili e copertura N/A: nessun comportamento applicativo modificato.
Verifica statica di Markdown, riferimenti locali e whitespace. Le evidenze
native sono state ricontate senza contattare provider o runtime.

[classifier]: ../../../apps/execution-plane/internal/wiki/classifier.go
[client]: ../../../apps/execution-plane/internal/decisions/openrouter.go
[worker]: ../../../apps/execution-plane/internal/wiki/worker.go
[queue]: ../../../apps/execution-plane/internal/wiki/queue.go
[tests]: ../../../apps/execution-plane/internal/decisions/openrouter_test.go
[wiki]: ../../../docs/wiki.md#managed-attempt-recovery
[directive]: ../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md
