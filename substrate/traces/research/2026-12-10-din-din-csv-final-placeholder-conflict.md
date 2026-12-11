---
created_at: 2026-12-10
---

# Din Din: conflitto sui segnaposto nella risposta finale del turno CSV

## Perimetro

Verifica in sola lettura del turno Din Din con allegato CSV delle 17:52 CET del 10 dicembre 2026. Evidenze: metadati PostgreSQL di Teams e BudgetMind, diagnostica del gateway e dell'OCR, contabilità e codice dell'artefatto locale attivo. Nessuna lettura del testo, degli argomenti o delle mappe PII; nessun invio, riavvio o modifica al runtime.

## Esito

- Alle 17:52:29 lo snapshot privato era pronto e il turno è stato accettato. Il CSV è stato convertito in un PDF di una pagina. Mistral ha restituito HTTP 200 alle 17:52:37 e la preflight privacy locale è riuscita alle 17:52:45. La voce separata nella sezione Documenti era `uploading` con `upload_unverifiable`, ma l'allegato di chat era `ready` e ha raggiunto l'OCR.
- Il root agent ha emesso tre richieste client, una per `list_company_counterparties` e due per `list_company_documents`, tutte con evento di risultato. Un subagente è stato delegato e ha pubblicato il proprio `agent.text.done` alle 17:57:55. Nessun `agent.text.done` appartiene al root agent.
- Alle 17:58:50 l'ultima richiesta OpenRouter è riuscita. Il gateway ha immediatamente registrato `stage=assistant_response`, `reason=placeholder_conflict`, `rejected_field=content`, `detail=unspecified`, `proposed_tool_calls=0`. Teams ha chiuso con `pii_protection_failed`; BudgetMind ha registrato `remote_turn_failed`, `anonymization_status=succeeded` e `response_done=false`.
- Sei passaggi di preparazione/protezione delle richieste verso il modello dopo il titolo hanno totalizzato 291,515 secondi, circa 4m52s sui 6m21s tra ammissione e fine registrata nel journal. Non attribuire l'intera durata al solo servizio PII: il contatore misura la fase di preparazione e protezione della richiesta. L'OCR ha generato un movimento di 0,004 EUR; le sette osservazioni OpenRouter erano a zero USD, senza movimento associato.

## Interpretazione e limiti

Il progetto corrisponde alla deroga foreground configurata nel gateway. Nel codice in esecuzione (`internal/orchestrator/loop.go:167–177`, `internal/orchestrator/privacy.go:116–129,298–311`), il ramo di visualizzazione del root agent verifica il testo senza passarlo all'analizzatore. Il controllo locale può bocciare un riferimento non presente nel dizionario, sintatticamente non valido o incompleto (`internal/orchestrator/privacy_display.go:113–141`, `internal/pii/dictionary.go:76–114`). Il log non distingue questi casi. Non stabilisce quale stringa è stata riconosciuta come segnaposto, se provenisse dal subagente, o se fosse testo innocuo interpretato come segnaposto. Il rifiuto non riguarda argomenti, ID o nomi dei tool, e non corrisponde al precedente HTTP 400 di Mistral sul DOCX.

## Verifica dell'assemblaggio dello stream

L'adapter OpenRouter accumula nel messaggio finale gli stessi frammenti che consegna al buffer, senza riscriverli (`internal/orchestrator/openrouter.go:216–222,257`, `internal/orchestrator/privacy_display.go:178–193`). Nel percorso in uso, il gateway controlla prima il messaggio assemblato e pubblica i frammenti solo se il controllo riesce (`internal/orchestrator/privacy.go:114–146`). Il codice restringe quindi il rifiuto al controllo del testo assemblato prima della pubblicazione: la semplice divisione di un segnaposto fra due frammenti non spiega il blocco. Non esclude che il testo assemblato contenesse un riferimento incompleto. Il gateway scarta la risposta rifiutata e non la salva nello storico; nei metadati dell'invocazione rimane il riferimento al provider, non il testo.

## Verifica successiva

Con fixture sintetiche, distinguere un segnaposto sconosciuto, un riferimento malformato, testo ordinario fra parentesi quadre e una risposta che termina con un riferimento incompleto. La diagnostica dovrebbe indicare regola, superficie (testo finale o stream) e posizione, non il testo originale o il dizionario. Qualsiasi modifica alla presentazione deve restare separata dai controlli per risoluzione, esecuzione dei tool e richieste verso il modello. Nessun test eseguibile o misurazione di copertura si applica al presente record.

## Riferimenti

- [Attivazione del gateway e perimetro del fix per i tool](../operations/2026-12-10-protected-turn-diagnostics.md)
- [Errore precedente sull'identificativo tecnico](2026-12-10-din-din-tool-call-id-rewritten.md)
- [Direttiva sul confine di anonimizzazione](../../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md)
