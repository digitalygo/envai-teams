---
document_type: mycelium-research
created_at: 2026-10-31
status: findings
scope: Esposizione economica se il consumo viene contabilizzato senza prenotare credito
---

# Consumo senza prenotazioni e massimo scoperto

## Ambito

L'utente contesta la necessità del credito riservato e chiede la massima perdita possibile con addebito live. Questa analisi distingue il comportamento attuale da un'alternativa senza prenotazioni. Non autorizza né implementa cambiamenti alla policy, al codice, alla demo o ai saldi. Nessuna lettura di credenziali o prezzi privati e nessuna chiamata a provider pagati.

Fonti locali: HEAD `255867e`, branch `feature/user-company-projects`, con implementazione billing corrente non pubblicata. Le osservazioni riguardano i file nel worktree, non soltanto il commit. Data della verifica esterna: 31 ottobre 2026.

## Risultati verificati

### Lo streaming non è contabilizzazione economica per token

In `apps/execution-plane/internal/orchestrator/openrouter.go:164` la contabilizzazione di ChatStream è differita alla conclusione della chiamata. I chunk aggiornano la risposta in memoria a riga 215; `provider_usage.go:54-94` registra l'osservazione e invoca Settle una volta. Non esiste un addebito al wallet per ogni delta di testo.

La [documentazione ufficiale sullo streaming OpenRouter](https://openrouter.ai/docs/api_reference/streaming) conferma che Chat Completions invia usage nel chunk finale, prima di DONE. Le API Responses riportano usage nell'evento response.completed. Non si può trattare un contatore stimato dei token come costo effettivo già comunicato dal provider.

### L'arresto locale non annulla sempre la spesa

La stessa fonte OpenRouter distingue i provider che interrompono elaborazione e fatturazione quando viene abortita una connessione streaming da quelli che non lo supportano. Per chiamate non streaming e provider non supportati può essere fatturata la risposta completa. Non è quindi corretto stimare il massimo rischio come pochi token prodotti dopo Stop.

### Non esiste un massimo globale numerico per azienda

`apps/execution-plane/internal/orchestrator/runtime.go:42,57-58` definisce 8 task background e 16 task foreground simultanei nel relativo stato di esecuzione. Sono limiti locali, non un massimo aziendale su tutte le chat, chiavi e operazioni con costo ancora ignoto. I locator e l'analizzatore non hanno trovato un limite aziendale aggregato a tali operazioni.

`apps/control-plane/app/Services/Billing/Internal/Quote/InvocationQuoteService.php:32-59` deriva il massimo di ogni chiamata dai metadati e dai prezzi del modello. Non c'è un importo massimo unico, valido per tutti i modelli e tutti gli strumenti. Non sono stati ispezionati prezzi live né assunti importi medi.

### La prenotazione attuale è conservativa

Il preventivo include il costo dell'intera context_length del modello per l'input, il massimo output consentito e l'eventuale prezzo per richiesta. Non usa soltanto i token effettivamente presenti nel messaggio. Questo può impegnare molto più del consumo finale.

`BillingReservationService::reserve` blocca il wallet e verifica capacità e tetti nella stessa transazione prima di aumentare il riservato. È questo controllo atomico a impedire che chiamate parallele spendano lo stesso residuo. Non è corretto dire che la concorrenza renda arbitrariamente illimitata l'ammissione anche con questo controllo attivo.

I parametri provider max_tokens e max_price sono attualmente applicati da `provider_usage.go:104-122` soltanto se esiste una reservation. Eliminare le prenotazioni non impone di eliminare questi vincoli, ma una futura modifica deve disaccoppiare esplicitamente il preventivo dal blocco del credito.

### Tetti di progetto e chiave non bastano senza controllo concorrente

La [direttiva sul credito](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md) richiede oggi copertura simultanea di wallet, progetto e chiave. L'[aspettativa sul credito](../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md) descrive i risultati di business ma non impone un numero massimo di richieste contemporanee o un rischio economico accettato.

Un semplice controllo del saldo o del tetto prima di partire non produce un massimo rigido se più richieste passano prima che il consumo sia registrato. Rimangono rilevanti anche strumenti pagati e media, non soltanto il testo generato dal modello.

## Analisi del massimo scoperto

Se N limita tutte le operazioni ammesse ma non ancora contabilizzate e C limita il costo finale completo di ciascuna, lo scoperto massimo da nuovo consumo è al più N × C. Il saldo positivo residuo può ridurre lo scoperto effettivo. Per costi massimi diversi si sommano i singoli massimi.

N deve comprendere anche operazioni già terminate con costo ignoto o contabilizzazione in ritardo, non soltanto connessioni HTTP ancora aperte. C deve comprendere input, output e tutte le categorie pagate pertinenti, con limiti rispettati dal provider. Refund, dispute e altri movimenti compensativi non sono inclusi in questa formula sul nuovo consumo.

Esempio esclusivamente ipotetico: se si consentono al massimo 10 operazioni non ancora contabilizzate, ciascuna con costo massimo completo di 0,02 EUR, il massimo scoperto è 0,20 EUR. Calcolo eseguito con calculator: 10 × 0,02 = 0,2. Questi importi non rappresentano prezzi misurati o limiti attuali di Envai.

Senza i due vincoli non è giustificabile promettere un massimo di pochi centesimi per azienda. Non si è misurata una perdita concreta: lo scoperto potenziale diventa perdita non recuperata se il cliente non lo copre con credito successivo.

## Alternative e stato decisionale

È possibile scegliere un modello senza prenotazione di credito, addebitando il costo effettivo appena disponibile e accettando uno scoperto controllato. Per garantire un massimo occorrono comunque un vincolo aziendale sulle operazioni non contabilizzate, limiti per operazione e gestione conservativa degli esiti ignoti. Vanno preservati i limiti tecnici provider e definite le conseguenze sui tetti di progetto e chiave.

Questa è un'alternativa da decidere, non un cambiamento approvato. Nascondere il riservato dalla console non equivale a eliminarne la logica. La direttiva corrente richiede ancora prenotazioni.

## Verifica

Quattro locator hanno coperto direttive, aspettative, tracce e codice. Un analizzatore indipendente ha verificato il flusso e corretto due deduzioni errate dei locator sui tetti senza prenotazione e sull'ammissione concorrente con prenotazioni. Il leader ha letto i metodi centrali e la fonte ufficiale OpenRouter. Test eseguibili e copertura N/A: sola ricerca documentale, nessuna modifica al comportamento.
