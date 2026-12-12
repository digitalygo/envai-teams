---
created_at: 2026-12-10
---

# Din Din: rifiuto dell'identificativo nella seconda tool call

## Perimetro

Verifica in sola lettura dei turni del progetto locale `Din Din local acceptance` dopo l'attivazione del gateway delle 16:49 CET. Un solo nuovo turno corrispondeva alla finestra verificata. Sono stati consultati l'esito dei turni e i metadati dei tool in Teams e BudgetMind, i log filtrati, la contabilità e il codice dell'immagine attiva. Non sono stati pubblicati il PDF, l'identificativo della proposta rifiutata, il corpo della risposta del modello o i dati del dizionario.

## Esito e sequenza

- Alle 16:52:18 l'allegato è stato caricato. Teams ha accettato il turno alle 16:52:40, dopo copia e verifica dello snapshot S3.
- Mistral ha completato l'OCR di una pagina con HTTP 200 alle 16:52:50. L'anonimizzazione iniziale locale è terminata con successo alle 16:52:52. OpenRouter ha poi completato la chiamata per il titolo e due chiamate dell'orchestratore con `openai/gpt-6-luna`.
- Alle 16:53:29, la prima chiamata dell'orchestratore ha prodotto una proposta valida per `list_company_counterparties`. BudgetMind ha eseguito il tool con due interi di paginazione invariati, `limit: 20` e `offset: 0`. Il filtro testuale inviato era vuoto o composto di spazi, senza segnaposto. Il tool ha risposto `ok` con zero controparti e `has_more=false`. Teams ha accettato il risultato via `POST .../tool-output`, HTTP 204. La prova non attesta la risoluzione di un segnaposto nella ricerca.
- Alle 16:53:58 la seconda chiamata dell'orchestratore ha restituito un'altra proposta client. Teams ha registrato `stage=assistant_response`, `reason=unsupported_json`, `rejected_field=tool_call_id`, `detail=schema_text_rewritten`, `proposed_tool_calls=1`. Non risultano una seconda richiesta al tool o un evento di testo finale. BudgetMind ha ricevuto `turn.failed` e registrato `remote_turn_failed`, non `stream_reset`.
- La voce separata nella sezione Documenti era ancora `uploading` con `upload_unverifiable` al momento della lettura. Non ha impedito la disponibilità dell'allegato, la copia privata o l'OCR di questo turno.
- Il registro contabile associa al turno un addebito di 0,004 EUR per l'OCR; le tre osservazioni OpenRouter erano pari a 0 USD, senza addebiti OpenRouter associati al turno.

## Causa verificata e limiti

Nella build attiva, `apps/execution-plane/internal/orchestrator/privacy.go:289–301` invia ancora il `ToolCall.ID` ricevuto dal provider attraverso `validateSchemaTextDetailed`, prima del controllo sugli argomenti e dell'eventuale eccezione per i tool di lettura autorizzati. A `privacy.go:927–935`, una rappresentazione cambiata dall'analizzatore causa `schema_text_rewritten`. È l'ID del provider, non il `call_id` firmato generato successivamente dal broker Teams. Il log non consente di ricostruire valore, categoria PII o nome del secondo tool. Non prova che l'ID fosse un dato personale.

Il limite numerico che precedentemente interrompeva la prima richiesta non spiega il nuovo arresto: questa volta il primo tool ha effettivamente funzionato e la seconda risposta è stata rifiutata prima della validazione degli argomenti. La ricerca locale senza risultati è un esito distinto, non un errore tecnico del tool. Lo stato di mancata sincronizzazione del nuovo prompt non è la causa verificata della riscrittura dell'ID.

## Prossima verifica

Separare la gestione degli identificativi tecnici dall'analisi semantica dei contenuti, senza allentare la protezione degli argomenti, la firma o il legame tra chiamata e risultato. Verificare poi un turno con una controparte sintetica presente e un filtro con segnaposto noto, per distinguere una ricerca riuscita da un semplice transito corretto del tool. Nessun replay, modifica al codice o riavvio è stato eseguito durante l'indagine.

## Riferimenti

- [Piano per la risposta LLM e i tool locali](../plans/2026-12-10-protected-llm-output-and-local-tool-resolution.md)
- [Attivazione del gateway e diagnostica](../operations/2026-12-10-protected-turn-diagnostics.md)
- [Precedenti blocchi di stream e argomenti numerici](2026-12-10-protected-pdf-stream-reset-and-numeric-rewrite.md)
