---
document_type: mycelium-plan
plan_id: 2026-12-04-ocr-first-protected-chat-documents
status: in-progress
created_at: 2026-12-04
planner: planner
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-12-04T11:38:20Z
last_updated_at: 2026-12-09
---

# OCR prima della pseudonimizzazione per i documenti di Din Din

## Current execution snapshot

- **Status:** passaggi Teams 1–3 integrati e verificati localmente; verifiche di compatibilità SDK e PII eseguite separatamente. Piano complessivo ancora in corso.
- **Baseline identity:** `2026-12-04-ocr-first-protected-chat-documents`, versione 1, 2026-12-04.
- **Execution baseline:** Teams `feature/pii-anonymization` a `41ecc96`, allineato al remoto, worktree pulito prima di questo record; solo lavoro locale in Teams nella prima fase.
- **Active phase:** fase 3, profilo OCR con provider reali pronto per il primo invio sintetico dell'utente sul locale abituale.
- **Last verified checkpoint:** `2026-12-09T14:12:35Z`, correzione del server HTTP locale verificata; il percorso reale resta da provare con un nuovo invio sintetico.
- **Last successful checks:** 608 test PHP, 3.797 asserzioni e Pint; quattro pacchetti Go con `-race` e `go vet`; modello OCR e prova tra i due piani con 92 asserzioni. Review qualità e sicurezza `PASS` per il codice, l'aggiornamento con le opzioni spente e la successiva rotazione locale.
- **Open blockers:** il download da parte di Mistral e il turno reale non sono stati verificati. Restano separati il `provider_error` CSV non riprodotto, il `429` PII sotto carico e l'ammissione OCR diretta dei formati fuori dall'eccezione.
- **Required approvals and gates:** prove a pagamento solo con autorizzazione e fixture sintetiche; nessuna migrazione o attivazione sullo stack condiviso. Prima di pubblicare verificare le dipendenze del renderer, incluso ReportLab e DejaVu nel job PHPUnit, e i controlli di pubblicazione.
- **Next action:** nuovo invio manuale di solo testo su Din Din, senza reinviare automaticamente quello rifiutato. Poi un file sintetico per turno per verificare OCR, pseudonimizzazione e contabilità. Il credito sintetico scade alle 18:00 CET.

## Planner baseline

### Problem statement

Sostituire il percorso PDF digitale diretto a Envai PII con OCR esplicito, poi PII, per PDF digitali e scansioni, DOCX, XLSX, CSV, TXT e Markdown. Mistral OCR può leggere l'originale; l'accesso del modello della chat è limitato al testo pseudonimizzato. Nessun OCR al caricamento né fallback sul file nativo. Audio, video, libreria e analisi contratti non sono parte di questa modifica.

### Research and evidence

- [Contratto allegati Teams](../../../docs/guides/chat-attachments.md), [policy PII](../../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md) e [billing](../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md) distinguono l'OCR dal modello della chat e il pagamento dal semplice caricamento.
- `ConversionRunner` converte localmente XLSX, CSV, Markdown e TXT; serve un ramo distinto per portarli sempre a Mistral. `MistralOcrRenderer` incorpora immagini per l'uso Wiki, quindi il risultato Wiki non è il payload da usare direttamente in chat. La base diretta PDF e i suoi controlli riutilizzabili sono in [operazione PII](../operations/2026-10-18-durable-pii-anonymization.md#update-2026-12-03-protected-text-attachments-for-digital-pdfs).
- La [documentazione Mistral OCR](https://docs.mistral.ai/studio/document-processing/basic-ocr) elenca XLSX, CSV e TXT fra i formati accettati, oltre a PDF/DOCX; Markdown non è esplicitamente elencato. Questa è evidenza di contratto generale, non di completezza né di accettazione nella configurazione Teams. Preferire gli originali supportati e un adattamento deterministico, senza cambiare struttura o silenziosamente perdere contenuto, dove serve.
- L'SDK PHP v1.7.0 in uso dispone del preflight generico e del contratto `anonymize` più `attachment_ids`; l'upload richiede `chat_attachment_originals`, capability da mantenere solo dove il comportamento nativo è effettivamente supportato. La PR SDK #23 è chiusa, il ramo rimosso.

### Hypotheses, decisions, and rationale

- Solo il flag `anonymize: true` nel messaggio seleziona il percorso OCR protetto. L'upload resta privato, senza chiamate OCR, senza nuovo campo pubblico `mode` e senza attivare Wiki.
- L'esecuzione deve associare la scelta al turno e alla revisione, verificare credito e permessi prima di Mistral, recuperare risultati validi senza un secondo invio o addebito e fermarsi davanti a esiti ambigui. Riutilizzare progetti, lease, cifratura della preparazione e dizionario. Qualunque payload di OCR grezzo da conservare resta cifrato, limitato, temporaneo e fuori da log ed eventi.
- Titolo solo dalla domanda pseudonimizzata. La proiezione testuale di tutti gli allegati e la coerenza del dizionario vanno verificate prima di ogni chiamata al modello, incluse titolo e contesto. Un errore iniziale non produce alcuna chiamata al modello.
- Pulizia selettiva di `protected_text`, multipart binario da Teams a PII, flags e test obsoleti solo quando il sostituto copre il comportamento. Nessun revert integrale: mantenere `protected_payload` e patch alle dipendenze; non riscrivere migrazioni già applicate né rilasciare contenuto in scope con marker di pin ancora in uso.

### Planned phases

#### Phase 1: isolare la proiezione OCR per la chat

- **Objective:** rendere verificabile il risultato di Mistral come input testuale, senza alterare la via Wiki.
- **Planner predictions:** cambi in PHP nel connettore esistente e nella proiezione privata; nessun avvio dell'OCR da un endpoint, nessuna dipendenza o migrazione necessaria per isolare il componente.
- **Proposed steps:** riusare l'adapter Mistral, disabilitare immagini incorporate nel nuovo percorso, mantenere tabelle inline, verificare schema e pagine e proiettare solo contenuto testuale. Fallire per output non valido o oltre i limiti.
- **Predicted verification:** fake HTTP esplicito, fixture sintetiche di pagine, testo, tabelle, allegati grafici senza payload grafico, output incompleto e compatibilità Wiki; Pint e copertura del delta.
- **Completion criterion:** componente esercitato dai test senza contatto con Mistral, nessun accesso dalla chat finché la fase 2 non è completa.

#### Phase 2: integrare i due piani Teams

- **Objective:** invio protetto e non invio di binari al modello per tutti i formati concordati, con riconnessione che non ripete OCR.
- **Planner predictions:** preparazione allegati e jobs nel control plane, gateway Go pre-LLM, contratti ATP v3 e capability dedicata. Verificare anche la correttezza dell'addebito, l'attesa fino alla disponibilità OCR, la cancellazione e i limiti della PII testuale.
- **Proposed steps:** congelare il manifest del turno; collegare la conversione prima della pseudonimizzazione ma dopo l'ammissione; rendere durevole l'esito con chiave forte di revisione/tenant; legare il recupero a turno e lease; aggiornare contratti; ritirare il ramo diretto PDF senza rimuovere lettori o colonne usate.
- **Predicted verification:** integrazione PostgreSQL isolata, Mistral/LLM simulati e servizio PII su fixture, test GO con race, controllo effettivo del payload e zero inferenze nei rifiuti; migrazioni solo in database di prova.
- **Completion criterion:** tutti i formati attraversano l'OCR; cache/replay/imprevisti non avviano una seconda chiamata; titolo e risposta non ricevono originali; percorso nativo non protetto invariato.

#### Phase 3: verifica SDK/PII e integrazione BudgetMind

- **Objective:** abilitare l'esperienza Din Din sul contratto verificato.
- **Planner predictions:** nessuna modifica in `envai-pii` o nell'SDK se restano compatibili. Modifiche in BudgetMind BE a formati, preflight, upload/ACK e prevenzione di conversioni Wiki parallele; FE a selettore, attesa/errori e distinzione fra caricato ed elaborazione.
- **Proposed steps:** verificare la v1.7.0 sul contratto Teams e l'analizzatore testuale; solo se necessario separare il delta SDK; integrare BE e FE preservando le modifiche locali ai titoli; collaudare in sandbox coordinato.
- **Predicted verification:** test BE e browser, accessibilità, prove con dati sintetici per formato e con errori, controllo del payload e degli addebiti; conferma operativa prima di usare servizi a pagamento.
- **Completion criterion:** chat completata per ogni fixture, successo e fallimento osservabili in UI, PII senza originali per il modello, nessun uso involontario di dati reali.

## Execution ledger

### Ledger rules

Registro append-only: completamento solo dopo verifica indipendente; note senza contenuti originali o credenziali.

### Phase 1 execution checkpoints

#### Checkpoint 2026-12-04T11:38:20Z: baseline Teams verificata

- **Event:** l'utente ha confermato il ramo e ha autorizzato di procedere con il nuovo piano.
- **Planner prediction:** prima separare il testo OCR dal payload Wiki, poi integrare il turno.
- **Subagent claims:** precedenti analisi di contratto; nessuna implementazione a questo checkpoint.
- **Orchestrator finding:** il ramo attuale contiene ancora il percorso PDF diretto a PII e il renderer Wiki che incorpora immagini.
- **Independently verified facts:** `git pull --ff-only` non ha aggiornato `feature/pii-anonymization` a `41ecc96`; nessun delta pre-esistente in Teams. Fonte ufficiale Mistral include XLSX e CSV ma nessun collaudo live eseguito.
- **Decision and impact:** procedere dal componente testuale in Teams. Nessun cambio SDK o BudgetMind nella prima fase.
- **Next action:** implementare e verificare la proiezione solo testuale con fixture.

#### Checkpoint 2026-12-04T12:13:58Z: componente OCR testuale verificato

- **Event:** completata la verifica locale della fase 1, senza collegare il componente al percorso chat.
- **Planner prediction:** un'opzione separata nel connettore riusa il trasporto Mistral senza alterare Wiki; il risultato text-only è validato senza invocazioni reali.
- **Subagent claims:** condiviso il trasporto, mantenute le ricevute per il conteggio e isolata la proiezione in memoria. Corrette le ambiguità nella validazione dei riferimenti dopo il riesame difensivo.
- **Orchestrator finding:** il connettore e i nuovi `MistralTextOnlyOcrProjection.php` e `TextOnlyOcrTest.php` sono gli unici tre file applicativi modificati. La proiezione non memorizza il testo in un temporaneo e non è ancora pseudonimizzazione. Nessun chiamante runtime nuovo; Wiki resta sul ramo con immagini.
- **Independently verified facts:** `make test-laravel` su PostgreSQL isolato con `TextOnlyOcrTest` e `ProviderAdaptersTest`: 99 pass, 385 asserzioni; Pint: 3 file passati. Il Clover riporta 3/3 istruzioni cambiate nel connettore e 120/128 nella proiezione. Evidenza privata `envai-verify-ocr.PZUcEr`; PASS finali dei reviewer qualità e sicurezza. Pulizia dei container, del volume e della rete verificata.
- **Decision and impact:** fase 1 chiusa; modifica solo locale. Nessuna chiamata a Mistral, nessun invio al modello, nessun deploy o aggiornamento SDK/BudgetMind.
- **Next action:** risolvere la regola applicabile all'ammissione OCR a pagamento dei formati aggiuntivi prima di completare il job integrato.

### Phase 2 execution checkpoints

#### Checkpoint 2026-12-04T12:14:00Z: perimetro di spesa da decidere

- **Event:** verifica della direttiva durante la preparazione del collegamento al worker OCR.
- **Planner prediction:** riusare i controlli di credito e tariffa del connettore esistente per il nuovo percorso.
- **Subagent claims:** il job deve partire dopo l'accettazione durevole del turno; il riuso della conversione richiede autorizzazione legata alla revisione e gestione separata dell'output privato.
- **Orchestrator finding:** il ramo `mistral` + `ocr` del servizio di billing non distingue i formati a quel livello. Riutilizzarlo direttamente per i nuovi formati estenderebbe la politica monetaria, non solo il formato di input.
- **Independently verified facts:** la [direttiva di credito e limiti di spesa](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md) limita espressamente la regola senza prenotazione monetaria a PDF e DOCX. L'[aspettativa di billing](../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md) documenta lo stesso perimetro.
- **Decision and impact:** non estendere implicitamente l'eccezione. La pipeline resta invariata finché non è stabilito il trattamento dei nuovi formati.
- **Next action:** chiedere se applicare anche ai nuovi formati la stessa ammissione di PDF e DOCX, con credito/capienza positivi, tariffa congelata e addebito a consuntivo che può superare il residuo.

#### Checkpoint 2026-12-04T13:06:21Z: rappresentazione preventiva limitata ai tabellari

- **Event:** l'utente precisa che solo XLSX e CSV richiedono una rappresentazione completa prima dell'OCR, senza perdita di fogli, righe o colonne.
- **Planner prediction:** adattare i formati non accettati direttamente dall'OCR quando necessario.
- **Subagent claims:** nessuno a questo checkpoint.
- **Orchestrator finding:** l'eventuale accettazione diretta dei tabellari da parte del provider non sostituisce la rappresentazione richiesta. Gli altri formati ammessi direttamente non richiedono rendering; non introdurre un convertitore generico per gli altri non accettati. L'OCR resta obbligatorio per i file usati nel turno protetto.
- **Independently verified facts:** `git status` mostra ancora solo il delta locale della fase 1 e questo piano. La direttiva di spesa distingue PDF/DOCX dagli altri input; nessuna conferma nuova su addebito o collaudo live.
- **Decision and impact:** fissare il perimetro di rendering, senza modifiche applicative o estensione implicita della regola di spesa.
- **Next action:** verificare una rappresentazione completa dei tabellari, per esempio PDF paginato, e decidere separatamente l'ammissione alla spesa.

#### Checkpoint 2026-12-04T13:08:21Z: regola PDF approvata per la rappresentazione tabellare

- **Event:** l'utente conferma che l'OCR del PDF generato da XLSX o CSV segue la regola dei PDF.
- **Planner prediction:** riusare i controlli di credito e tariffa del percorso Mistral esistente.
- **Subagent claims:** decisione registrata nella direttiva di billing esistente, senza modificare l'aspettativa sul comportamento dei PDF e DOCX.
- **Orchestrator finding:** il perimetro è il PDF completo generato e verificato da Teams, non l'estensione o il MIME dichiarati dal client.
- **Independently verified facts:** `feature/pii-anonymization` è allineato al remoto a `41ecc96`; il delta locale della fase 1 resta presente. L'approvazione riguarda solo la rappresentazione PDF di XLSX/CSV.
- **Decision and impact:** nessun accantonamento, ma credito e capienza positivi, tariffa congelata, addebito idempotente sulle pagine effettive e nessun reinvio cieco. La decisione non estende l'eccezione a file tabellari inviati direttamente, TXT, Markdown o altri input.
- **Next action:** isolare la conservazione cifrata del risultato OCR e proseguire con la rappresentazione tabellare verificabile e il job post-ammissione.

#### Checkpoint 2026-12-04T13:25:25Z: ricevuta OCR cifrabile e regola di spesa registrata

- **Event:** verificato il primo componente della fase 2, senza collegarlo al job. La direttiva billing ora include i PDF tabellari ammissibili; l'aspettativa esistente non è stata modificata.
- **Planner prediction:** proteggere l'OCR grezzo prima di conservarlo per il recupero e tenere le ricevute utili all'addebito.
- **Subagent claims:** il nuovo codec riusa la cifratura autenticata Laravel e convalida il contesto completo del documento e del tentativo, il formato e le dimensioni. I test sintetici coprono anche la conservazione dei dati di conteggio e l'integrità della ricevuta.
- **Orchestrator finding:** in `ProtectedOcrReceipt.php` non ci sono scritture, dipendenze aggiunte o accessi al provider. La conservazione, l'autorizzazione, la scadenza e le procedure di pulizia sono a carico del futuro chiamante; nessuna di queste è provata dal codec.
- **Independently verified facts:** `make test-laravel` su PostgreSQL isolato, `ProtectedOcrReceiptTest`, `TextOnlyOcrTest` e `ProviderAdaptersTest`: 114 pass, 502 asserzioni. Pint PASS su 5 file; Clover codec 93/101 istruzioni. Evidenza privata `envai-verify-ocr.VAHFTn`; hash del codec `9b96f400c2dbb59ffd02d19681a6657866b25239d4aa57bc8507f603f57d768e`, del test `e263cb1717788b6c2dae18ff71c057f6e68fe646e16663ac98148f7e5ad356b4`. Review indipendente qualità e difensiva PASS sul codec; validazione statica e review qualità PASS sulla direttiva.
- **Decision and impact:** delta locale, nessuna chiamata a Mistral, nessun addebito, nessuna attivazione, commit o push. Il checkpoint non chiude la fase 2.
- **Next action:** rappresentazione XLSX/CSV e successiva integrazione con storage privato, ammissione e worker.

#### Checkpoint 2026-12-04T14:22:21Z: preparazione dei PDF tabellari verificata

- **Event:** implementati e verificati il preparatore `SpreadsheetOcrPreparer.php`, il renderer `SpreadsheetPdfRenderer.php` e il helper `spreadsheet_pdf_renderer.py` in `apps/control-plane/app/Services/ChatAttachments/`, con due suite Pest dedicate e dichiarazione dei pacchetti di sistema nei due Dockerfile del control plane.
- **Planner prediction:** rappresentare XLSX e CSV prima dell'OCR senza omettere fogli, righe o colonne; verificare il lavoro localmente prima del collegamento a Mistral.
- **Subagent claims:** uso dei lettori già presenti, rendering locale di sole stringhe con ReportLab, verifica di paginazione ed estrazione e rifiuto del documento intero se non rappresentabile.
- **Orchestrator finding:** il preparatore verifica dimensione e SHA-256 dello snapshot, il renderer gestisce righe larghe con continuazioni e richiede parità tra testo atteso ed estratto da Poppler. Formule trattate come testo; foglio nascosto e celle sparse rappresentati nelle fixture. Non è un render dell'impaginazione originale. Caratteri fuori dal repertorio del font o superamento dei limiti fanno fallire la preparazione, senza risultato parziale. Autorizzazione, conservazione e addebito appartengono ancora all'integrazione.
- **Independently verified facts:** `make test-laravel` su PostgreSQL isolato con ReportLab 4.1.0, Poppler 24.02 e font DejaVu: 210 test, 1.059 asserzioni, zero skip. Pint sui quattro file PHP del delta. Clover 291/341 e 42/47 istruzioni, trace Python 84/97 righe d'inizio istruzione più CLI reale nelle prove Pest. Manifest verificato byte per byte (`envai-verify-spreadsheet.01G0SA`, trace `envai-verify-spreadsheet.zBGhaW`). Review qualità e sicurezza PASS sul delta locale. Risorse temporanee rimosse e nessuna chiamata a Mistral o al modello. Verifica del container di test, non build o scansione dell'immagine di rilascio.
- **Decision and impact:** parte tabellare locale verificata, fase 2 ancora aperta. Nessuna modifica runtime a Teams o BudgetMind, commit, push o attivazione.
- **Next action:** job dopo l'accettazione del turno, ricevuta cifrata con scadenza e proiezione Envai PII prima di ogni chiamata al modello.

#### Checkpoint 2026-12-04T15:19:53Z: stato durevole e pulizia delle ricevute OCR

- **Event:** ripresa sul ramo confermato `feature/pii-anonymization` a `41ecc96`. I componenti OCR, ricevuta e rendering del checkpoint precedente corrispondevano al manifest verificato. Aggiunti migrazione, servizio e prove per i tentativi e collegata la scadenza a `chat-attachments:cleanup`.
- **Planner prediction:** un tentativo è autorizzabile solo dopo l'accettazione del turno e deve conservare l'esito cifrato senza permettere un secondo invio ambiguo.
- **Subagent claims:** un solo record per input accettato e allegato; autorizzazione alla chiamata consumabile una sola volta; lettura del grezzo solo con prova di turno attivo; riacquisizione idempotente senza leggere il grezzo fuori turno; pulizia del cifrato alla scadenza.
- **Orchestrator finding:** ispezionati `ProtectedOcrAttemptService.php`, `2026_11_08_000001_create_chat_protected_ocr_attempts.php`, `ProtectedOcrAttemptServiceTest.php` e `CleanupChatAttachments.php`. Il servizio vincola progetto, chat, input e revisione ai dati accettati. L'autorizzazione dipende da chiave e turno validi; la pulizia pianificata elimina il cifrato ma non il record che impedisce la duplicazione. La migrazione non è applicata allo stack condiviso e il servizio non ha un chiamante che invia a Mistral.
- **Independently verified facts:** `make test-laravel` su PostgreSQL isolato, suite del servizio, codec e allegati HTTP: 156 pass, 1.307 asserzioni. Pint PASS su 4 file; Clover 483/543 istruzioni nel servizio, 2/4 istruzioni cambiate nel comando, totale 485/547. Il manifest `envai-verify-ocr-attempt.U3BGIT/input.sha256` coincide con i file di lavoro. Review qualità e sicurezza PASS sul delta finale. Risorse temporanee rimosse; nessuna chiamata a Mistral o al modello, nessun addebito.
- **Decision and impact:** stato e pulizia verificati localmente; fase 2 ancora aperta, senza commit, push o deploy. La singola autorizzazione nel database non è ancora una prova end-to-end di una singola chiamata o di un singolo addebito.
- **Next action:** collegare il worker e il billing dopo l'accettazione, poi il gateway e PII; verificare il flusso prima di dismettere `protected_text`.

#### Checkpoint 2026-12-04T16:57:39Z: ammissione contabile del turno protetto

- **Event:** ripresa su `feature/pii-anonymization` a `41ecc96`. Fast-forward senza aggiornamenti; corrispondenti i manifest verificati di tentativi e renderer.
- **Planner prediction:** riusare i controlli di spesa dopo l'accettazione. L'OCR non dipende dalla chiave usata al caricamento.
- **Subagent claims:** il percorso preesistente delle conversioni attribuiva la spesa alla chiave di upload; il percorso protetto nuovo riusa wallet, limiti e tariffa, ma verifica la provenienza del turno e rifiuta l'ammissione generica o una prenotazione inattesa.
- **Orchestrator finding:** ispezionati `BillingLedger`, `BillingReservationService`, `SourceBindingValidator`, `TenantLocks`, `ProtectedOcrAttemptService`, migrazione `2026_11_09` e test correlati. La transazione unica ammette l'OCR senza accantonamento, fissa la tariffa e consuma il diritto di invio. L'identità è del turno accettato, non dell'upload. Questo taglio verifica metadati di sorgente ammissibili per PDF e DOCX, non ancora l'artefatto effettivo o il caricamento DOCX nella chat protetta. L'ammissione del PDF generato da XLSX/CSV deve ancora usare la prova dell'artefatto prodotto da Teams.
- **Independently verified facts:** `make test-laravel` su PostgreSQL isolato, suite di billing OCR, allegati HTTP, ricevute e stato dei tentativi: 230 pass e 1.935 asserzioni. Pint PASS su 12 file. Manifest `envai-verify-ocr-billing.OCtvxl/input.sha256` corrispondente; review qualità e sicurezza PASS. Due osservazioni della stessa spesa sintetica hanno generato un solo addebito. Nessuna chiamata a Mistral o al modello; nessuna migrazione sullo stack condiviso.
- **Decision and impact:** l'addebito usa la chiave di chi ha inviato il turno secondo la direttiva di tenancy. Il percorso nativo e Wiki non cambiano. Fase 2 ancora aperta, senza commit o pubblicazione.
- **Next action:** collegare la preparazione verificata della sorgente e il worker, quindi gateway e PII.

#### Checkpoint 2026-12-04T17:21:00Z: preparazione verificata dallo snapshot privato

- **Event:** aggiunta una preparazione interna che usa solo la copia privata del turno accettato, senza collegarla all'invio a Mistral.
- **Planner prediction:** controllare permessi e revisione, conservare il file PDF o DOCX ammesso direttamente e renderizzare solo XLSX e CSV prima dell'OCR.
- **Subagent claims:** uso della versione S3 quando presente, lettura in streaming con limite, controllo di dimensione e checksum, verifica PDF e DOCX, rendering di XLSX e CSV e pulizia dei temporanei.
- **Orchestrator finding:** ispezionati `ProtectedOcrInputPreparer.php`, `snapshotLocatorForReservedAttempt` in `ProtectedOcrAttemptService.php` e le prove aggiunte. Il preparatore non emette URL, non chiama il provider e non autorizza la spesa. La sola estensione non determina il formato; l'artefatto temporaneo porta hash, dimensioni e revisione. La preparazione è ancora scollegata dal worker e dall'ammissione contabile del PDF tabellare.
- **Independently verified facts:** `make test-laravel` su PostgreSQL isolato con ReportLab e Poppler, prove di preparazione, rendering, allegati HTTP, OCR simulato e billing: 410 pass e 2.950 asserzioni. Pint PASS su 20 file; Clover 243/301 istruzioni del delta. Review qualità e sicurezza PASS sul manifest esatto `envai-verify-ocr-input.d71MPy/input.sha256`. S3 simulato; nessun accesso a oggetti reali, nessuna chiamata a Mistral o al modello, nessun addebito esterno.
- **Decision and impact:** fase 2 aperta; nessuna attivazione, commit o pubblicazione. Wiki e percorso nativo non sono stati ricollegati a questo preparatore.
- **Next action:** richiedere la prova dell'artefatto per il diritto di invio, poi integrare il worker, OCR e PII nel turno. Le prove del preparatore non sostituiscono il collaudo del contenuto risultante da Mistral.

#### Checkpoint 2026-12-07T08:13:12Z: ripresa dei passaggi Teams

- **Event:** l'utente ha richiesto il completamento dei soli passaggi 1–3 su Envai Teams. SDK, Envai PII e BudgetMind non vengono modificati.
- **Planner prediction:** collegare ammissione sull'artefatto, elaborazione OCR durevole e preflight PII prima del modello.
- **Subagent claims:** identificate la coda Laravel, la preparazione interna esistente e la funzione di privacy Go che precede l'inferenza.
- **Orchestrator finding:** il nuovo flusso non è cablato al checkpoint di ripresa. La verifica formale è richiesta per i passaggi tra ammissione, invio, recupero e preflight.
- **Independently verified facts:** `git pull --ff-only` senza aggiornamenti a `41ecc96`; il manifest `envai-verify-ocr-input.d71MPy` coincide con i file di lavoro.
- **Decision and impact:** solo lavoro locale e prove isolate con OCR e LLM simulati, senza migrazioni sullo stack condiviso o chiamate a pagamento.
- **Next action:** collegare i due piani mantenendo un contratto interno ristretto e provare i fallimenti senza inferenza, il recupero e l'addebito singolo.

#### Checkpoint 2026-12-07T10:09:41Z: completamento locale del percorso Teams

- **Event:** collegati prova del file, addebito sul turno e coda Laravel `protected-ocr`, risoluzione interna e protezione Go prima del modello, con schema ATP v3 aggiornato.
- **Planner prediction:** il caricamento non spende; l'invio accettato usa OCR, poi PII, senza doppie richieste o addebiti e senza fallback al file originale.
- **Subagent claims:** l'artefatto privato è vincolato a turno e revisione, le ricevute scadono e la pulizia del padre comprende tutte le copie OCR. Gli esiti incerti non sono reinviati.
- **Orchestrator finding:** ispezionati `ProtectedOcrWork`, `ProtectedOcrProviderInput`, `ProtectedOcrBillingAdmission`, le migrazioni additive, la coda dedicata e le routine di pulizia, il resolver e il preflight Go. Solo XLSX/CSV sono renderizzati in PDF prima di Mistral. Il nuovo percorso richiede `anonymize: true` e pubblicizza `chat_attachment_ocr_pii` quando configurato; il vecchio `protected_text` è deprecato e disabilitato con il nuovo flag acceso. L'autorizzazione e la spesa seguono la chiave del turno, non dell'upload.
- **Independently verified facts:** `make test-laravel` su PostgreSQL isolato: 647 test e 6.175 asserzioni, Pint 42 file e copertura applicativa 2.136/2.429. `make test-protected-ocr-conformance`: 92 asserzioni, Laravel reale, `Runtime.AcceptTurn` Go sullo stesso PostgreSQL, Redis e coda reale; Mistral simulato. Zero invii prima dell'accettazione, un solo OCR e un solo addebito dopo i replay. Go race/vet e test del payload hanno verificato il testo pseudonimizzato nel modello simulato e zero chiamate su errore, titolo incluso. Il modello limitato ha esplorato 13.996 stati e 531.848 transizioni senza violazioni. Manifest verificati `envai-verify-ocr-final.VHALpR` e `envai-verify-ocr-conformance.SKeU7J`; giudizi indipendenti qualità e sicurezza PASS.
- **Decision and impact:** passaggi 1–3 completati localmente. La prova tra i piani copre PDF e replay sequenziale, non S3, Mistral, PII o LLM reali. Lo stack condiviso, gli altri repository e il remoto non sono stati modificati. Compatibilità legacy solo a flag OCR spento; nessun rollback distruttivo.
- **Next action:** fase 3 separata, verificare SDK e servizio PII, poi integrare BudgetMind. Il rilascio Teams richiede le migrazioni additive e il worker dedicato; nessun collaudo a pagamento è stato autorizzato.

### Phase 3 execution checkpoints

#### Checkpoint 2026-12-07T10:40:26Z: compatibilità SDK e analizzatore verificata in isolamento

- **Event:** l'utente ha autorizzato solo il punto 1. Le prove hanno usato dati sintetici e ambienti temporanei separati.
- **Planner prediction:** riutilizzare SDK PHP v1.7.0 e servizio Envai PII senza modifiche se il contratto resta compatibile.
- **Subagent claims:** il gateway Teams di produzione, il control plane migrato e la coda OCR hanno accettato il turno SDK; in un secondo ambiente, Envai PII con modello locale ha riusato il segnaposto tra domanda e testo OCR.
- **Orchestrator finding:** l'upload ordinario resta compatibile con le capability che l'SDK richiede. La prova SDK conferma l'accettazione HTTP, non il completamento del turno: il modello della chat era un simulatore configurato per fallire. La prova Envai PII usa il servizio e il client Teams effettivi, con un dizionario in memoria e non PostgreSQL.
- **Independently verified facts:** `composer.lock`, pacchetto installato e tag SDK coincidono a `296567dc`. Ispezionati gli artefatti della prova SDK: `chat_attachment_ocr_pii` e `chat_attachment_originals` presenti; due upload senza `mode` pronti, conferma con `anonymize: true` e i due ID nello stesso ordine; due OCR simulati completati e due soli addebiti, uno per allegato. La prova separata Envai PII è stata rilanciata con codice `2411a58`, modello locale versione `1.5.0`, rete interna senza porte pubblicate e nessun provider esterno: due risposte, un solo `[EMAIL_1]` riutilizzato, nessuna email originale nei testi restituiti. Le risorse temporanee sono state rimosse e il manifest applicativo Teams è invariato.
- **Decision and impact:** nessun aggiornamento SDK o PII necessario per i contratti provati. Nessun commit, push o migrazione sullo stack condiviso. Prova unica di tutta la catena, SSE da BudgetMind e Mistral e S3 reali non verificati in questo passaggio.
- **Next action:** punto 2, integrazione BudgetMind BE e FE, da eseguire separatamente.

#### Checkpoint 2026-12-07T18:26:37Z: completamento XLSX e CSV in turni separati

- **Event:** l'utente ha approvato la correzione del falso rifiuto XLSX e la diagnosi CSV, sul ramo Teams già approvato.
- **Planner prediction:** un documento che rientra nella finestra del modello deve raggiungere il modello senza omissioni; il collaudo con provider simulati deve distinguere i fallimenti prima e dopo il modello.
- **Subagent claims:** l'Execution Plane stima in token gli input degli allegati e conserva i margini e il limite del modello. Nel sandbox, un CSV inviato dopo il completamento dell'XLSX ha mostrato la risposta del modello simulato.
- **Orchestrator finding:** il primo errore CSV era successivo all'avvio dello stream e non è attribuibile con certezza a uno stadio. Nel secondo giro, un CSV avviato mentre l'XLSX era ancora in corso si è fermato con `pii_preflight_failed`; nei log dello stesso intervallo Envai PII ha restituito `429`. Non è il medesimo errore del primo giro. Non è stato applicato alcun tracciamento temporaneo.
- **Independently verified facts:** Go 1.26.10, `go test -race -count=1` per `orchestrator`, `chat`, `gateway` e `protectedocrformal`, oltre a `go vet`; lo stimatore ha copertura 100% delle istruzioni. Il modello immutato ha esplorato 13.996 stati e 531.848 transizioni senza violazioni; `make test-protected-ocr-conformance` ha passato 92 asserzioni. I giudizi indipendenti sul delta Go sono positivi. Nei journal di Teams e BudgetMind, XLSX e CSV isolato sono `completed`, con un OCR, un titolo, una risposta e un evento testuale finale ciascuno. Nessun reinvio automatico dopo ricarica. Il gateway aggiornato e gli altri servizi del sandbox OCR rispondono in loopback.
- **Decision and impact:** finestra di 32.768 token invariata, nessun taglio silenzioso, nessuna modifica a OCR, PII o contabilità. La stima non è un conteggio del tokenizer del provider. Non si dichiara risolto il primo errore CSV intermittente. Nessun provider reale o pubblicazione.
- **Next action:** per la prova manuale inviare un documento alla volta. Se l'errore intermittente riappare, verificare gli stadi dello stream; trattare separatamente il `429` sotto carico.

#### Checkpoint 2026-12-08T11:33:44Z: compatibilità con gli artefatti di alpha

- **Event:** autorizzati la correzione di compatibilità durante il merge locale di `alpha` e il push alla PR #50, non il merge della PR.
- **Planner prediction:** mantenere gli originali fuori dai payload e conservare la risoluzione dei soli riferimenti interni autorizzati.
- **Subagent claims:** l'instradamento delle scritture usa il percorso interno risolto, ma eventi, contenuto e risultati restano pseudonimizzati. Le ricevute continuano a essere validate sul percorso effettivo.
- **Orchestrator finding:** confermati i due confini e preservati il ramo degli strumenti client e il payload di mutazione; il percorso pubblicato rispetta lo schema anche quando il segnaposto copre l'intero percorso. Nessuna modifica al flusso OCR o agli algoritmi PII.
- **Independently verified facts:** Go 1.26.10, test con `-race` su nove pacchetti: 3.215 casi passati, 160 skip preesistenti, zero fallimenti. `go vet`, formattazione, modello OCR e prova d'integrazione con 92 asserzioni passati. Review qualità e sicurezza `PASS` sul candidato finale; Trivy senza rilievi alti o critici correggibili e senza segreti nel sorgente verificato.
- **Decision and impact:** il candidato integra `alpha` a `9a4cbab` senza cambiare limiti, contabilità o ambienti. La diagnosi CSV resta separata e non richiede una modifica al codice del turno.
- **Next action:** verificare la testa remota e pubblicare soltanto sul ramo della PR #50. Non eseguire merge della PR, release o deploy.

#### Checkpoint 2026-12-09T12:22:31Z: separazione degli originali approvata

- **Event:** l'utente ha approvato una modifica limitata a Teams per conservare gli originali senza attivare Wiki gestita.
- **Planner prediction:** upload senza conversione Wiki, con capability verificata prima dell'invio.
- **Subagent claims:** il servizio originale non crea lavori di conversione; sia l'autorizzazione HTTP sia l'annuncio ATP dipendono oggi da `WIKI_ENABLED`.
- **Orchestrator finding:** confermati il ramo `processing=original`, i due upload BudgetMind, il gate HTTP e l'avvio del worker Go accoppiato al flag Wiki. Il fix non deve toccare worker OCR, accounting, PII o SDK.
- **Independently verified facts:** Teams `feature/pii-anonymization` a `f59b470`, allineato al riferimento remoto locale; due documenti billing modificati dall'utente e un'operazione non tracciata, da preservare. Nessuna migrazione prevista; verifica mirata in ambiente isolato. L'originale non deve essere scaricabile con un nuovo percorso già nella fase di staging.
- **Decision and impact:** aggiungere un'opzione separata e spenta per default. Solo upload esplicito originale e lettura dei relativi metadati con autorizzazione esistente; nessun avvio di gestione Wiki o servizio esterno. Nessun push o test a pagamento autorizzato qui.
- **Next action:** implementare e verificare la configurazione nei due piani e il gate di accesso; rieseguire la verifica formale e la conformità OCR già esistenti.

#### Checkpoint 2026-12-09T13:18:39Z: originale indipendente, runtime locale aggiornato

- **Event:** implementato il salvataggio dei soli originali e aggiornato il gateway del Teams locale abituale; nessuna attivazione.
- **Planner prediction:** upload senza conversione Wiki, con capability verificata prima dell'invio.
- **Subagent claims:** l'opzione `WIKI_ORIGINAL_SOURCES_ENABLED` è spenta per default; quando abilitata da sola consente upload esplicito originale e lettura dei soli metadati degli originali accettati nel workspace autorizzato.
- **Orchestrator finding:** dopo una prima review bloccante, GET e replay dell'upload applicano la stessa verifica di visibilità; entrambi i piani accettano solo il valore letterale `true`. Il download e il worker Wiki non sono stati estesi.
- **Independently verified facts:** Pest su PostgreSQL isolato 608 test e 3.797 asserzioni, copertura 100% per le Action, Request, Resource e i servizi interessati, Pint 40 file. Go 1.26.10, quattro suite mirate con `-race`, vet e copertura del delta 100%. Modello invariato: 13.996 stati, 531.848 transizioni, zero violazioni. `make test-protected-ocr-conformance`: 92 asserzioni. Review indipendenti `PASS` sul delta corretto. Quattro probe locali `200`; il preflight autenticato da BudgetMind conferma ATP v3, testo protetto e quattro capability allegati spente. Il nuovo gateway è healthy e la sola modifica al profilo locale è il riferimento alla nuova immagine.
- **Decision and impact:** nessuna migrazione, upload reale, generazione, spesa o pubblicazione. Conservata l'immagine precedente per rollback. La chiave Teams esposta resta un blocco all'abilitazione del bucket scrivibile o dei provider.
- **Next action:** autorizzare la rotazione della sola chiave dedicata, verificare la revoca, poi verificare le capability con il profilo previsto senza inviare turni.

#### Checkpoint 2026-12-09T13:28:56Z: chiave locale sostituita e revoca verificata

- **Event:** l'utente ha autorizzato la sostituzione della sola chiave dedicata esposta.
- **Planner prediction:** preflight autenticato con il progetto di collaudo prima di qualsiasi invio.
- **Subagent claims:** la chiave sostitutiva è accettata; la precedente restituisce `401` su control plane, gateway ed edge. Solo i cinque processi backend consumatori sono stati ricaricati.
- **Orchestrator finding:** la rotazione non richiede modifiche lato browser o alle credenziali dei provider.
- **Independently verified facts:** un solo progetto di destinazione con una chiave attiva e una revocata, marcatore di revoca Redis presente, handoff privati `0600`, probe locali `200`, ATP v3 e manifest sincronizzato. Zero turni e tentativi OCR. Entrambe le review `PASS` per la rotazione.
- **Decision and impact:** chiuso il blocco della chiave esposta. Allegati, fatturazione e provider non sono stati attivati.
- **Next action:** verificare il profilo di attivazione degli allegati e ripetere il preflight prima del primo invio sintetico.

#### Checkpoint 2026-12-09T13:48:02Z: attivazione del locale abituale

- **Event:** l'utente ha chiesto di completare la preparazione, riservandosi il collaudo dal browser.
- **Planner prediction:** upload privato senza elaborazione Wiki e preflight BudgetMind prima di ogni invio protetto.
- **Subagent claims:** ricreati solo control plane, gateway e worker OCR del Teams locale; Wiki gestita e pagamenti Stripe spenti, salvataggio degli originali e OCR protetto attivi. Nessun invio eseguito.
- **Orchestrator finding:** il profilo Compose locale abilita gli originali in entrambe le componenti, senza modifiche a porte, volumi, reti o codice sorgente in questo passaggio. Review qualità e sicurezza `PASS` per questa attivazione.
- **Independently verified facts:** `check-runtime.php` con `DIN_DIN_EXPECT_OCR=1` restituisce ATP v3, entrambe le verifiche BudgetMind positive e tutte e quattro le capability allegati attive; quattro endpoint locali `200`. In PostgreSQL zero turni, tentativi OCR, operazioni Wiki e movimenti contabili. Saldo disponibile 10 EUR e timer attivo per le 18:00 CET.
- **Decision and impact:** il profilo è pronto per il primo invio manuale; OCR e risposta reali non sono ancora provati. Nessun push, pagamento o invio dell'assistente.
- **Next action:** l'utente prova il PDF sintetico dal frontend su 3021 e condivide l'esito senza riportare credenziali o URL firmati.

#### Checkpoint 2026-12-09T14:12:35Z: correzione del server HTTP locale

- **Event:** il primo invio manuale di solo testo è stato rifiutato con `403` prima dell'ammissione. L'utente ha autorizzato la correzione del launcher locale.
- **Planner prediction:** il preflight deve precedere il primo turno con provider reali, senza ripieghi o reinvii impliciti.
- **Subagent claims:** ricreato solo il control plane con `--no-reload`; gateway e worker OCR invariati.
- **Orchestrator finding:** in modalità reload, il processo HTTP di Laravel perdeva le variabili Compose necessarie alla preparazione del messaggio; la verifica CLI precedente non osservava questa differenza.
- **Independently verified facts:** cinque probe locali `200`; il resolver interno, con credenziale valida e richiesta vuota, raggiunge la validazione (`422`, non `403`). Preflight autenticato BudgetMind ATP v3 con entrambe le verifiche positive. Zero input preparati, turni ammessi, invocazioni, OCR, job e movimenti. Review qualità e sicurezza `PASS` per la modifica locale.
- **Decision and impact:** nessun cambio al protocollo, all'autorizzazione o ai provider. Nessun replay o invio dell'operatore.
- **Next action:** l'utente prova un nuovo turno testuale sintetico, poi passa agli allegati se ottiene una risposta.

## Plan-variation ledger

### Variation V-001: la regola di ammissione non vale ancora per tutti i formati

- **Baseline reference:** fase 2, previsione di riuso del billing OCR esistente.
- **Discovered evidence:** la DRC limita l'eccezione monetaria a PDF/DOCX nonostante il controllo nel servizio sia sul provider e sullo scopo.
- **Decision:** in attesa; nessuna modifica al billing effettuata.
- **Scope and downstream impact:** job OCR di XLSX, CSV, TXT e Markdown; invariati PDF/DOCX, OCR Wiki, idempotenza e protezione prima del modello.
- **Approval:** richiesta al developer per estendere l'eccezione oppure scegliere una prenotazione preventiva per i nuovi formati.
- **Resolution:** aperta al checkpoint di fase 2.

### Variation V-002: rappresentazione preventiva solo per XLSX e CSV

- **Baseline reference:** fase 2 e sezione di ricerca, adattamento dei formati OCR dove necessario.
- **Discovered evidence:** l'utente richiede una rappresentazione completa esplicita solo per i tabellari. Il contratto generale Mistral che li elenca come formati accettati non cambia il requisito.
- **Decision:** Teams prepara XLSX e CSV senza omettere fogli, righe o colonne e invia la rappresentazione a Mistral. Nessuna conversione preventiva generica per altri formati.
- **Scope and downstream impact:** gli altri formati ammessi da Mistral vanno direttamente all'OCR; quelli non accettati non entrano nel flusso protetto e non vengono ignorati in silenzio. Invariati l'OCR obbligatorio per gli allegati usati e la proiezione PII prima del modello.
- **Approval:** perimetro di preparazione confermato dall'utente; la decisione di spesa V-001 resta aperta.
- **Resolution:** checkpoint di fase 2 del `2026-12-04T13:06:21Z`.

### Variation V-003: chiusura parziale di V-001 per i PDF generati da Teams

- **Baseline reference:** fase 2, riuso della regola Mistral esistente; V-001 e V-002.
- **Discovered evidence:** l'utente approva la stessa regola dei PDF per la rappresentazione di XLSX e CSV realmente inviata come PDF a Mistral.
- **Decision:** applicare l'eccezione solo all'artefatto PDF verificato e legato alla revisione selezionata e all'invio autorizzato.
- **Scope and downstream impact:** nessuna estensione ai formati OCR diretti fuori dal perimetro esistente; nessun cambio al percorso Wiki. I formati non quotabili restano bloccati.
- **Approval:** confermata dall'utente, esclusi attivazione e test a pagamento.
- **Resolution:** checkpoint di fase 2 del `2026-12-04T13:08:21Z`.

### Variation V-004: salvataggio originali senza worker Wiki

- **Baseline reference:** fase 3, compatibilità BudgetMind e nessuna conversione Wiki parallela.
- **Discovered evidence:** BudgetMind richiede sia l'allegato chat sia l'originale privato nel workspace; il flag Wiki globale legava il secondo percorso al worker gestito.
- **Decision:** aggiungere un'opzione separata, spenta per default, per il solo salvataggio e la lettura dei metadati autorizzati.
- **Scope and downstream impact:** Teams PHP, Go e Compose. Nessun nuovo endpoint, accesso al binario, workflow Wiki, modifica SDK, contabilizzazione o elaborazione al caricamento.
- **Approval:** confermata dall'utente per la modifica mirata; prova a pagamento e pubblicazione separate.
- **Resolution:** checkpoint del 9 dicembre, codice verificato e runtime locale aggiornato con funzioni spente.

## Closure evidence

### Final outcome

### Quality and security evidence

### Operation record
