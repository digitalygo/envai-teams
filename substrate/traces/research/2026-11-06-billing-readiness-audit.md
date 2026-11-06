---
document_type: mycelium-research
status: completed
created_at: 2026-11-06
source_commit: f7a79066d4c2e87445fbb8d4aadc84f646bdfbfd
---

# Verifica dei blocchi di fatturazione residui

## Ambito e metodo

L'utente chiede se, dopo la modifica Mistral OCR senza prenotazione, tutte le funzioni siano utilizzabili o rimangano altri blocchi causati dalla fatturazione. Questa verifica distingue codice locale, codice effettivamente eseguito, prerequisiti operativi e rifiuti intenzionali per credito o limiti esauriti.

Il ramo `feature/user-company-projects` corrisponde al remoto al commit indicato; la modifica Mistral è ancora locale e non distribuita. Sono state preservate tutte le modifiche preesistenti. Quattro ricerche per dominio e analisi indipendenti hanno verificato i percorsi di quotazione e il contratto fra Go e Laravel. Il parent ha letto i punti critici e interrogato il runtime attraverso il Makefile root e il wrapper canonico, usando transazioni PostgreSQL con `transaction_read_only=on` e rollback finale.

Nessuna richiesta a provider o Stripe, nuovo messaggio, invocazione, prenotazione, addebito, migrazione, modifica di configurazione, test distruttivo o riavvio. Non sono stati esposti valori di credenziali: solamente presenza e confronto in memoria. Non sono stati avviati servizi temporanei. I test della modifica Mistral erano verifiche mirate, non una certificazione end-to-end di tutte le funzioni della piattaforma.

## Sintesi

Non è corretto dichiarare che tutto funzioni. Oltre al rilascio e ai prerequisiti Mistral, emergono due aree di problemi finanziari: il percorso Decisions della wiki ha un'incompatibilità certa del contratto di prenotazione e altri ostacoli di quotazione; il percorso immagini può trattenere credito quando una credenziale mancante viene rilevata soltanto dopo la prenotazione.

Chat ordinaria, Exa e Sprites non mostrano un ulteriore blocco di quotazione nelle verifiche effettuate. Il runtime Stripe ha l'SDK e supera i controlli locali di configurazione: gli undici errori di test precedenti riguardavano il vendor del test harness, non dimostrano un guasto dello Stripe installato nella demo.

## Risultati sul runtime

| Area | Evidenza verificata | Limite della conclusione |
| --- | --- | --- |
| Servizi principali | Gateway, control plane, queue e scheduler sono running e healthy | La salute del processo non dimostra una chiamata provider riuscita |
| Canale finanziario | Billing abilitato su PHP e Go; segreto del canale presente e uguale; URL del gateway rivolto al control plane | Non è stata inviata una nuova richiesta di prenotazione |
| Credito | Un wallet con credito disponibile positivo, nessun hold, nessun blocco di revisione finanziaria; un limite attivo su chiave non esaurito | Non è una garanzia che ogni futura prenotazione rientri nel residuo |
| Storico finanziario | 44 prenotazioni settled; nessun errore `billing%` nelle invocazioni degli ultimi tre giorni | Non dimostra la copertura di funzioni mai usate |
| Modelli chat | Catalogo di 470 righe; nessun modello disponibile fallisce la quotazione tecnica senza mutazioni; modelli assegnati e default verificati | È stato usato `quoteReplay` con importo sintetico in memoria, non una prenotazione né una ricostruzione della cache delle mediane |
| Exa | Credenziale nel gateway; quotazioni `search` e `contents` valide | Nessuna ricerca reale eseguita |
| Sprites | Token nel gateway; quotazioni `sprite_exec` e `sprite_session` valide | Nessuno Sprite creato o eseguito |
| Mistral OCR | Chiave presente, ma codice no-hold e migrazione assenti dal runtime | La modifica locale non è ancora attiva |
| Stripe | `Stripe\WebhookSignature` presente; configurazione pagamento, salvataggio metodo e webhook supera i controlli locali | Nessun pagamento o webhook esterno verificato |
| Immagini | Nessuna richiesta immagini nel database; credenziali dei provider immagini assenti nella configurazione PHP effettiva | Nessun credito immagini risulta oggi bloccato; il problema sotto è un rischio del percorso, non un danno già osservato |

Le verifiche tecniche dei modelli non hanno chiamato `medianFor`, scritto cache o creato invocazioni. `quoteReplay` è stato usato soltanto per verificare il catalogo e i limiti tecnici con un oggetto non persistito e un importo fittizio; non certifica un'admission finanziaria completa.

## Problemi della wiki e di Decisions

### Contratto di operazione incompatibile

Il [client Decisions](../../../apps/execution-plane/internal/decisions/openrouter.go) chiama `Reserve` con operazione fissa `decisions` alla riga 64. Il [ledger Go](../../../apps/execution-plane/internal/billing/ledger.go) la inoltra senza trasformarla. Il [binder Laravel](../../../apps/control-plane/app/Services/Billing/Internal/BillingInvocationBinder.php), righe 50-54, richiede invece `operation == invocation.phase ?? invocation.purpose`.

Il [classificatore wiki](../../../apps/execution-plane/internal/wiki/classifier.go) usa gli scopi `classification`, `reclassification` e `category_query`. Il [dominio wiki](../../../apps/execution-plane/internal/wiki/domain.go), righe 44-49, conserva la fase dell'attore. Per un inbox il valore atteso è quindi `inbox`; per una ricerca di categoria originata dal turno è `category_query`. Non sono `decisions`: la richiesta viene rifiutata con `billing_source_mismatch` prima di quotare o contattare il provider.

La normale chat, titolazione, compattazione, sintesi e i ruoli gestiti usano il percorso condiviso che sceglie fase o scopo. Exa e Sprites impostano invece gli scopi corrispondenti alle operazioni e sono raggiungibili nei turni senza fase. Non è stato trovato lo stesso disallineamento nei loro percorsi correnti.

### Modello Decisions predefinito assente dal catalogo

`WIKI_DECISIONS_MODEL` è vuoto nel gateway. Il [resolver della wiki](../../../apps/execution-plane/internal/gateway/wiki.go), righe 82-84, usa quindi `openai/gpt-6-luna-decisions`.

Quel modello non esiste nel catalogo live. Il parent ha invocato la sola quotazione tecnica sul runtime, dentro una transazione read-only, ottenendo `billing_quote_unavailable` con stato 503. Il [servizio di quotazione](../../../apps/control-plane/app/Services/Billing/Internal/Quote/InvocationQuoteService.php), righe 59-75, richiede una riga disponibile con limiti tecnici validi. Non si può inventare una riga o sostituire automaticamente il modello dedicato con uno chat: va verificata la corretta integrazione con l'endpoint Decisions.

Questo ostacolo seguirebbe quello di binding: correggere soltanto il nome dell'operazione non completa il percorso.

### Vecchio obbligo di prezzi nel client Decisions

`applyDecisionSpendBounds`, nello stesso client Decisions, rifiuta ancora `rates.Empty()`. Laravel può invece restituire `max_price: {}` quando i prezzi di catalogo mancano, pur mantenendo la prenotazione mediana o di fallback prevista. La chat condivisa gestisce questa assenza; il client Decisions no.

È un'incompatibilità verificata nel codice, condizionata all'assenza di prezzi utilizzabili, non un errore osservato su un nuovo turno live. Il file Decisions del repository e quello della sorgente Go congelata usata per il precedente rilascio hanno lo stesso SHA-256. La wiki è attualmente disabilitata, perciò questi difetti sono blocchi da risolvere prima dell'attivazione, non una spiegazione inventata di un errore chat attuale.

## Prenotazioni immagini prima della verifica delle credenziali

Il percorso pubblico OpenAI immagini offre un esempio concreto:

1. L'azione [Generate](../../../apps/control-plane/app/Actions/v1/Image/Generate.php) prenota il credito prima di accodare il lavoro.
2. [SubmitSynchronousImageGeneration](../../../apps/control-plane/app/Jobs/AI/SubmitSynchronousImageGeneration.php) verifica la prenotazione e marca il tentativo come submitted prima di invocare il driver.
3. [OpenAIProviderDriver](../../../apps/control-plane/app/Services/AI/Providers/OpenAI/OpenAIProviderDriver.php) rileva la chiave mancante in `validateConfig` e lancia `ProviderTransportException` prima della richiesta HTTP.
4. Il tentativo non ha un prezzo osservato, ma risulta submitted. Il [validatore delle evidenze](../../../apps/control-plane/app/Services/Billing/SourceBindingValidator.php) lo tratta come costo media sconosciuto; il [ledger](../../../apps/control-plane/app/Services/Billing/BillingReservationService.php) mantiene il hold. La prova di mancata chiamata richiesta per rilasciarlo non passa perché `submitted_at` è già valorizzato. Il purge conserva gli importi sconosciuti e non rimborsa automaticamente.

Quindi una configurazione assente può ridurre il credito disponibile anche senza una chiamata a pagamento. Non va risolto azzerando indiscriminatamente gli esiti sconosciuti: la disponibilità delle credenziali deve essere stabilita prima della prenotazione o della marcatura di invio, distinguendo una mancata chiamata provata da un vero timeout ambiguo.

Il parent ha verificato che il codice del job, del driver OpenAI e del quotatore immagini coincide con quello effettivamente montato nel control plane; la chiave OpenAI è assente. Non ci sono richieste immagini né hold nel database al momento del controllo: non si afferma che il problema abbia già trattenuto denaro dell'utente.

L'audit non ha confermato un blocco generalizzato del prezzo per tutti i modelli immagini: i driver pubblici quotano a partire dalla richiesta. Restano i vincoli noti di input, per esempio la misura delle immagini in ingresso per Replicate Flux2Max, e il fatto che un candidato di fallback non quotabile può impedire la prenotazione dell'intera catena.

## Prerequisiti non finanziari ancora mancanti

- Control plane, queue e scheduler montano la sorgente PHP congelata del precedente rilascio. `admitMistralOcr` non è installato e `2026_11_05_000001_add_admission_mode_to_billing_reservations` non è applicata. Il rilascio va trattato separatamente dal lavoro locale già verificato.
- Mistral ha la chiave ma manca `WIKI_MISTRAL_ACCOUNT_ID` e `limits_verified` è false. Il controllo effettivo ritorna `mistral_configuration_unverified`.
- Wiki e allegati sono disabilitati nel runtime; mancano bucket/credenziali storage e strumenti PDF/audio. Non è stato contattato un servizio di storage.
- Mancano token wiki/scoped filesystem e modelli supervisor/subagent. L'URL FFS effettivo su entrambi i piani è invece `http://ffs:8080`: non si ripete come attuale il precedente sospetto di porta errata.
- ElevenLabs resta rinviato dall'utente: chiave, account, webhook e verifica limiti non sono configurati. La lacuna `webhook_error` resta nota; nessun nuovo retry è stato introdotto.

## Conclusione e priorità

Prima di dichiarare completo il prodotto vanno risolti insieme il percorso finanziario Decisions e la verifica preventiva delle credenziali immagini, poi completati i prerequisiti e il rilascio Mistral/wiki. Una verifica end-to-end a pagamento rimane un'attività distinta da autorizzare e delimitare: questo audit non l'ha eseguita.

Non emergono nuovi blocchi di quotazione per chat ordinaria, Exa e Sprites nei percorsi controllati. Restano intenzionali i rifiuti per credito disponibile insufficiente, limiti esauriti, chiavi revocate o esiti finanziari realmente sconosciuti. La rivalidazione di catalogo e tariffe su `quoteReplay` può rifiutare un vecchio intento se il modello viene rimosso o la tariffa resa indisponibile: è una limitazione di replay annotata, non un ulteriore blocco di prima esecuzione osservato oggi.

Test eseguibili e copertura del delta: N/A, solo analisi e documentazione. La verifica comprende ispezione del sorgente, confronto con il codice congelato/montato, letture runtime protette, controlli puri di configurazione e quotazione e revisione indipendente. Non sono stati modificati codice, configurazione o dati applicativi.
