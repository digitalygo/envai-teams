---
created_at: 2026-12-11
---

# Din Din: rifiuto OCR del DOCX e fallimento preflight dello XLSX

## Perimetro

Verifica in sola lettura dei turni Din Din del 10 e 11 dicembre 2026. Evidenze: metadati dei turni e della contabilità di Envai Teams e BudgetMind, diagnostica del worker OCR, log del gateway e richieste all'analizzatore locale. Orari CET. Nessun contenuto di allegati, dizionario o conversazione è stato acquisito; nessun invio o riavvio è stato eseguito.

## DOCX del 10 dicembre

- Alle 17:49:36 lo snapshot privato era pronto. Preparazione diretta del DOCX e autorizzazione alla chiamata OCR sono riuscite. Alle 17:49:41 `mistral_ocr_submission` ha registrato HTTP 400. La stessa impronta del file risulta nel tentativo delle 10:26: entrambi sono falliti durante l'invio OCR, ma non è disponibile il codice HTTP del tentativo mattutino nella diagnostica esaminata.
- Il [client Mistral](../../../apps/control-plane/app/Services/Wiki/Conversion/MistralOcrProvider.php) tratta il 400 come errore HTTP; il [worker OCR](../../../apps/control-plane/app/Services/ChatAttachments/ProtectedOcrWork.php) registra il tentativo come `provider_submission_outcome_unknown` senza unità confermate. Il log limitato non conserva il dettaglio del 400. Non è possibile stabilire se Mistral abbia rifiutato il file, l'accesso all'URL o un altro aspetto della richiesta.
- Nessuna ricevuta OCR, chiamata OpenRouter o movimento contabile per i due tentativi DOCX. Non interpretare l'assenza del movimento come una quantificazione definitiva dell'uso provider.

## XLSX dell'11 dicembre

- Turno accettato alle 09:01:07 con snapshot privato pronto. Teams ha convertito lo XLSX in un PDF di quattro pagine. Mistral ha restituito HTTP 200 alle 09:01:18; ricevuta e tentativo OCR risultano completati. Il registro riporta 0,016 EUR di consumo OCR.
- `turn.anonymization.started` alle 09:01:19 dimostra che il gateway aveva ottenuto il testo OCR, perché viene emesso dopo `resolveOCRFiles` nel [preflight](../../../apps/execution-plane/internal/chat/privacy.go). Tra le 09:01:33.159 e le 09:01:33.646 il servizio PII locale ha registrato cinque risposte HTTP 200 a richieste provenienti dall'indirizzo del gateway. Il log dell'analizzatore non contiene un identificativo di turno per legare ogni richiesta a un singolo campo.
- Alle 09:01:33.665 il gateway ha registrato `pii_preflight outcome=failed route_tag=local http_status=0`, poi `turn.failed` con `pii_preflight_failed`. BudgetMind ha registrato `remote_turn_failed`, anonimizzazione fallita e nessuna risposta. Non ci sono invocazioni OpenRouter per lo XLSX. Il CSV precedente nella stessa chat era completato alle 08:59.
- `http_status=0` significa che l'errore finale non espone un `pii.HTTPError`, non che l'analizzatore non sia stato chiamato. Il [client PII](../../../apps/execution-plane/internal/pii/client.go) valida struttura, limiti e coerenza di testo e dizionario anche dopo una risposta HTTP 200. Il preflight comprende anche validazione locale degli input, persistenza del dizionario e altri controlli prima del modello. Il log non distingue questi passaggi; le evidenze circoscrivono il blocco all'anonimizzazione iniziale o ai suoi controlli locali, non a un rifiuto OCR o a un timeout HTTP osservato.

## Prossimi controlli

- DOCX: conservare uno stato HTTP e un codice di errore del provider se classificabile senza corpo, URL firmati o contenuto. Non ritentare automaticamente un esito marcato come sconosciuto.
- XLSX: registrare il sottopasso e la classe di errore senza contenuto per storico, testo utente, testo OCR, validazione della risposta PII, commit del dizionario e verifica finale. La visualizzazione dei segnaposto nella risposta dell'LLM è un confine diverso; questo turno non ha raggiunto il modello.
