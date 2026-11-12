---
document_type: mycelium-plan
plan_id: 2026-11-06-wiki-classification-images-completion
status: in-progress
created_at: 2026-11-06
planner: planner
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-07T11:19:27Z
last_updated_at: 2026-11-12
---

# Piano di completamento per wiki, classificazione Decisions e generazione immagini (ENVAS-101)

## Current execution snapshot

- **Status:** In progress: release corrente pubblicata e verificata, console inclusa; configurazione e prove reali wiki/audio ancora incomplete. Il precedente riavvio env-only non aveva aggiornato immagini o frontend.
- **Baseline identity:** `2026-11-06-wiki-classification-images-completion`, versione baseline `1`, data `2026-11-06`.
- **Execution baseline:** HEAD `812e8119567e3f50e2a39dc9673011306441775f`, branch confermato `feature/user-company-projects`, sincronizzato dopo merge e `git pull --ff-only` senza ulteriori cambiamenti. Il cursore qualità parte da questo commit. I commit locali Mistral e quelli remoti sono antenati verificati; artefatti non tracciati preesistenti preservati.
- **Active phase:** Fasi 3 e 6 residue; promozione del sorgente della fase 5 completata sulla revisione `9117967221e433eea4ebabba23b7a2278ad6abc1`, senza modifica applicativa. Wiki e allegati restano disattivati; le attestazioni rimosse non sono state reintrodotte.
- **Last verified checkpoint:** Checkpoint 2026-11-12T03:51:35Z: corretto il blocco Apache sul login; resume e postflight reali PASS, tre PHP aggiornati, nove servizi preservati, CSRF pubblico e flusso browser verificati senza credenziali reali.
- **Last successful checks:** Release corrente: console lint/format/typecheck/build, 2.272 test unitari e 226 browser, coverage righe 97,05%; Go race/vet; suite PHP pertinenti con 1.045 test e 7.048 asserzioni, nessun fallimento; helper operativo 47 test, coverage righe 91% e combinata 89%. Gate qualità e sicurezza PASS, incluse correzioni recovery e ripristino owner-execute del helper. Apply e postflight reali PASS: dodici servizi healthy, sei immagini correnti, sei container non target preservati, 67 migrazioni e grant minimo. Confronto contabile completo in memoria sotto manutenzione prima della riapertura. Nessuna risorsa di test propria residua.
- **Open blockers:** S3 ed ElevenLabs API key sono caricati, ma non attestano accesso remoto o workflow completo. Mancano ancora account/webhook ElevenLabs, account Mistral, token e modelli wiki; nessun budget per inferenza reale. Restano integrazione S3/FFS, conversione, indicizzazione e retrieval reali prima della chiusura complessiva, non nuove build del frontend.
- **Required approvals and gates:** Branch, aggiornamento completo e rollout approvati ed eseguiti con backup, migrazioni incrementali e gate indipendenti PASS. Nessun reset, reseed, accredito o pubblicazione Git. L'attivazione dei sottosistemi incompleti resta condizionata ai loro input e alle verifiche; le prove AI a pagamento richiedono budget esplicito.
- **Next action:** Completare gli input residui e verificare storage/callback e integrazione reale prima di attivare wiki/allegati e autorizzare smoke a pagamento. Conservare la release e i profili privati correnti; non ripetere migrazioni, inferenza o rollout senza necessità.

## Planner baseline

### Problem statement

Il task `ENVAS-101` richiede di verificare cosa impedisce il funzionamento completo e sicuro a livello di addebito per tre flussi: ingestione e conversione documentale wiki con classificazione inbox/turno, chiamate a OpenRouter Decisions con `openai/gpt-6-luna-decisions` e generazione sincrona/asincrona di immagini. L'[audit di prontezza del billing](../research/2026-11-06-billing-readiness-audit.md) e il [piano di attivazione provider](2026-11-02-provider-billing-activation.md) (attualmente in stato `blocked`) mostrano che la slice sorgente no-hold per Mistral OCR è già presente nel repository, ma l'operatività end-to-end è bloccata da difetti puntuali di contratto nel codice sorgente per Decisions e immagini, da prerequisiti infrastrutturali non ancora forniti e da documentazione di guida non allineata.

In particolare: (1) l'adattatore Go di OpenRouter Decisions invia `operation: "decisions"` statico invece di `phase ?? purpose` atteso dal binder Laravel, rifiuta `max_price: {}` quando la prenotazione usa la mediana del modello o il fallback di `1 EUR` e dipende da un modello (`openai/gpt-6-luna-decisions`) assente dal catalogo interno secondo l'audit, con un filtro d'ingestione che esclude i modelli senza output `text` e una causa specifica da confermare sul payload upstream; (2) il flusso di generazione immagini prenota credito e marca `submitted_at` prima di verificare senza effetti collaterali che l'intera catena di provider autorizzati (primario e fallback) disponga delle credenziali e configurazioni necessarie; (3) mancano una suite ermetica cross-plane che provi il billing attivo tra Go e Laravel sulla pipeline wiki e una sequenza sicura di migrazione e attivazione che separi il codice dalla messa in esercizio.

### Research and evidence

L'analisi combina la verifica in sola lettura del codice al commit `e48ae06`, i risultati registrati nell'[audit di prontezza del billing](../research/2026-11-06-billing-readiness-audit.md) e nel [piano di attivazione provider](2026-11-02-provider-billing-activation.md), e la documentazione ufficiale OpenRouter consultata il `2026-11-06`:

- `apps/execution-plane/internal/decisions/openrouter.go` (riga 64) invoca `Reserve` passando il letterale `"decisions"`. In `apps/control-plane/app/Services/Billing/Internal/BillingInvocationBinder.php` (riga 50), la validazione della riga sorgente richiede invece il valore persistito `phase ?? purpose`: `inbox` quando la fase è presente, anche con scopo `classification` o `reclassification`, oppure `category_query` per la query senza fase originata da un turno. In `apps/execution-plane/internal/orchestrator/provider_usage.go` (riga 29) esiste già la funzione di derivazione basata su `intent.Scope.Phase` con fallback a `intent.Scope.Purpose`.
- `applyDecisionSpendBounds` in `apps/execution-plane/internal/decisions/openrouter.go` (riga 176) fallisce quando `rates.Empty()` è vero, mentre Laravel restituisce legittimamente `max_price: {}` quando trattiene la mediana di `requested_model` o il fallback di `1 EUR`.
- La pagina ufficiale [OpenAI GPT-6 Luna Decisions su OpenRouter](https://openrouter.ai/openai/gpt-6-luna-decisions) conferma che `openai/gpt-6-luna-decisions` usa l'endpoint dedicato `/api/alpha/decisions` con input `text` + `image` e output `decisions`. La [guida OpenRouter alle decisioni multimodali](https://openrouter.ai/docs/guides/community/multimodal-decisions) documenta la discovery tramite `/api/v1/models?output_modalities=decisions`.
- In `apps/control-plane/app/Services/ModelCatalog/ModelCatalogSnapshotFactory.php` (riga 38) il filtro mantiene solo i modelli con `text` in `output_modalities`, escludendo quindi i modelli con solo output `decisions`; l'audit rileva l'assenza della riga nel catalogo interno, ma la causa esatta nel payload JSON upstream corrente va validata senza inventare righe o prezzi.
- La [specifica OpenRouter per submit-a-decisions-request](https://openrouter.ai/docs/api/api-reference/alphadecisions/submit-a-decisions-request) documenta il body della richiesta senza un parametro top-level `max_tokens`. Il supporto sul wire non è quindi stabilito dalla documentazione pubblica, ma non vi è nemmeno prova che il provider lo rifiuti; va verificato contro lo schema/endpoint ufficiale prima di chiudere il disegno dell'adattatore.
- `apps/control-plane/app/Actions/v1/Image/Generate.php` (riga 169) prenota il credito prima dell'accodamento. Il job `apps/control-plane/app/Jobs/AI/SubmitSynchronousImageGeneration.php` scrive `submitted_at` prima di normalizzare/costruire la richiesta e invocare il driver, mentre il driver OpenAI valida la chiave solo dentro `submit()`. `apps/control-plane/app/Services/Billing/Internal/Quote/ImageGenerationQuoteService.php` calcola il preventivo sul provider primario e su ogni fallback, trattenendo la somma del prezzo del primario e del massimo prezzo dei fallback.
- In `apps/control-plane/app/Providers/AiServiceProvider.php` (riga 151) sono registrati sette driver (`Replicate`, `Vertex`, `Fal`, `OpenAI`, `BFL`, `Recraft`, `BytePlus`), mentre la [direttiva sui provider immagini richiesti](../../../apps/control-plane/substrate/directives/providers/DRC-required-image-providers.md) ne elenca nove includendo `OpenRouter` e `Runware`.
- `apps/control-plane/app/Services/Wiki/SourceUploadService.php` (`storage_disk`, `storage_key`, `storage_version_id`, hash originale) e `apps/control-plane/app/Services/Wiki/Conversion/ConversionCompletion.php` (`ffs_handle`, `ffs_revision`, `ffs_checksum` con mutazione stabile) implementano già la separazione tra originali privati su object storage e Markdown canonico su FFS (`http://ffs:8080` su entrambi i piani secondo l'audit attuale; il precedente sospetto di porta errata non è un blocco corrente).
- La slice sorgente no-hold di Mistral OCR (`0.000000000000` di hold con saldo disponibile e residui dei cap strettamente `> 0`, overage/saldo negativo ammessi sul costo reale per lavoro ammesso e hold positivi legacy invariati) è già nel codice ma richiede la migrazione incrementale sull'admission-mode prima del deploy. I documenti [docs/wiki.md](../../../docs/wiki.md) e [docs/wiki-conversion.md](../../../docs/wiki-conversion.md) citano ancora `mistral-ocr-latest` e descrivono il billing come inattivo.

### Hypotheses, decisions, and rationale

La sequenza in sei fasi isola prima le correzioni del codice sorgente (Fasi 1 e 2), raccoglie poi i prerequisiti esterni mantenendo i flag spenti (Fase 3), certifica l'integrazione in ambiente ermetico (Fase 4) e separa in due gate distinti e soggetti ad approvazione il rollout con migrazione (Fase 5) e lo smoke test reale a pagamento (Fase 6). Le Fasi 1 e 2 toccano domini disgiunti (Go Decisions + catalogo modelli + docs wiki da un lato; action, servizi e job PHP di generazione immagini dall'altro) e, una volta fissato il baseline di perimetro, possono essere affidate a due writer separati in parallelo senza conflitti sui file.

- Il client Go di Decisions deriverà `operation` da `intent.Scope.Phase` con fallback a `intent.Scope.Purpose`, lasciando rigoroso il controllo in `BillingInvocationBinder.php`. `applyDecisionSpendBounds` ometterà `provider.max_price` quando la struttura prezzi del preventivo è vuota (caso mediana o fallback `1 EUR`), continuando a fallire chiuso su tariffe parziali, negative o malformate senza copiare ciecamente il formato wire di Chat. Il regolamento finale resta ancorato al costo effettivo riportato dal provider; se il costo è assente o ambiguo resta `unknown` (mai convertito in zero) senza alcun replay automatico.
- Dopo aver verificato la forma esatta del JSON upstream OpenRouter per `output_modalities=decisions` (senza inventare righe o tariffe), estenderemo l'ingestione e la persistenza dei metadati di architettura usando le colonne esistenti, senza nuove migrazioni di schema per il catalogo. Prima di inserire righe `decisions` nel catalogo, tutti i selettori destinati alla chat (`IndexModelAction`, `AvailableCatalogModel`, `availableQuery`, default modelli e risoluzione dei ruoli nell'orchestrator Go) verranno filtrati esplicitamente per non esporre modelli Decisions come modelli chat selezionabili. La riconciliazione del sync combinerà i fetch in modo atomico così che un errore parziale non disattivi i modelli esistenti.
- Il contratto interno di quotazione `max_tokens` resta invariato e distinto dal payload wire inviato a `/api/alpha/decisions`. Non rimuoveremo alla cieca le guardie tecniche né assumeremo che `/api/alpha/decisions` accetti il contratto di Chat: se la verifica dello schema ufficiale mostra che il limite di output non è applicabile sul wire e richiede una modifica di policy o comportamento, l'esecuzione si fermerà chiedendo approvazione esplicita all'utente, senza sostituire silenziosamente il modello.
- Nelle immagini, il replay idempotente verrà valutato prima del nuovo controllo di prontezza, così che un'operazione già accettata continui a rispondere in replay anche se le credenziali vengono rimosse in seguito. Per le nuove richieste, `Generate.php`, job, dispatcher e catena di fallback eseguiranno una verifica side-effect-free di credenziali e webhook su tutti i provider della catena autorizzata prima di `reserve` e prima di scrivere `submitted_at` o aprire connessioni HTTP, rifiutando con errore tipizzato e sanitizzato qualsiasi catena incompleta senza saltare, riordinare o ridurre i candidati.
- Nel worker immagini, il controllo sul drift delle credenziali preserverà l'esclusione concorrente tra worker e le guardie di invio distinguendo il claim locale dalla prova di possibile chiamata esterna, senza spostare il marcatore dopo la chiamata HTTP. Solo una cancellazione iniziale con prova certa di mancato invio potrà rilasciare una volta la prenotazione tramite `SourceBindingValidator::assertReleaseProof` (`Cancelled request`, nessun tentativo inviato, nessun ID o prezzo); se un tentativo precedente è stato inviato, un fallimento sul fallback successivo non autorizza il rilascio integrale per mancata chiamata. Riconciliare i costi noti e conservare gli importi realmente incerti, senza trasformare un costo noto in `unknown`.
- La discrepanza tra i sette driver registrati in `AiServiceProvider` e i nove di `DRC-required-image-providers` viene inventariata senza espandere silenziosamente `ENVAS-101` a `OpenRouter` e `Runware` salvo richiesta esplicita dell'utente.
- Per la wiki non verrà creato alcun secondo store per il Markdown; i file originali restano privati su S3 con URL HTTPS temporanei per l'OCR e non subiscono il TTL di 2 ore né lo stato volatile Redis riservati alle immagini generate. Il gap su webhook e retry di ElevenLabs resta fuori dal perimetro di prontezza (nessuna pretesa su MP3/MP4). Nessun test o rollout eseguirà reset, reseed, accrediti gratuiti o modifiche manuali ai dati; la migrazione dell'admission-mode precederà sempre il nuovo codice sorgente dopo il backup di entrambi i database (applicazione e FFS).

### Planned phases

#### Phase 1: allineamento sorgente per OpenRouter Decisions, catalogo modelli e documentazione wiki

- **Objective:** Correggere il contratto di ammissione e catalogo per OpenRouter Decisions su entrambi i piani e allineare la documentazione wiki al codice sorgente attuale, senza esporre modelli Decisions nei selettori chat.
- **Planner predictions:** Modifiche previste in `apps/execution-plane/internal/decisions/openrouter.go` (e relativi test), `apps/execution-plane/internal/orchestrator/` (selettori `availableQuery`, default modelli e risoluzione ruoli), `apps/control-plane/app/Services/ModelCatalog/ModelCatalogSnapshotFactory.php`, servizio di sync/riconciliazione catalogo, `apps/control-plane/app/Rules/AvailableCatalogModel.php`, `apps/control-plane/app/Actions/v1/Model/IndexModelAction.php`, `docs/wiki.md` e `docs/wiki-conversion.md`. Nessuna migrazione database è prevista per il catalogo modelli.
- **Proposed steps:**
  1. Verificare il payload ufficiale di `/api/v1/models?output_modalities=decisions` e lo schema di `/api/alpha/decisions` per accertare la struttura dei metadati di `openai/gpt-6-luna-decisions` e il supporto dei campi di limite output; se l'assenza di enforcement di `max_tokens` sul wire impone un cambio di policy, registrare il blocco e chiedere approvazione prima di alterare le guardie.
  2. Aggiornare prima tutti i selettori chat-only (`IndexModelAction`, `AvailableCatalogModel`, query e default dell'orchestrator Go) affinché richiedano esplicitamente la capacità chat/text e ignorino i modelli con solo output `decisions`.
  3. Estendere `ModelCatalogSnapshotFactory` e il reconciler del catalogo per ingerire in modo atomico i modelli `decisions` nello schema esistente, preservando la disponibilità in caso di errore su uno dei fetch.
  4. Allineare `apps/execution-plane/internal/decisions/openrouter.go` per derivare `operation` da `intent.Scope.Phase` con fallback a `intent.Scope.Purpose` (coprendo `classification`, `reclassification` e `category_query`) e per accettare `max_price: {}` omettendo il vincolo wire quando le tariffe del preventivo sono vuote ma rifiutando tariffe parziali o invalide.
  5. Aggiornare `docs/wiki.md` e `docs/wiki-conversion.md` sostituendo i riferimenti obsoleti a `mistral-ocr-latest` e allo stato disabilitato del billing con il comportamento del codice attuale, senza dichiarare verifiche live non eseguite.
- **Predicted verification:** Test unitari Go su `internal/decisions` e `internal/orchestrator`, test Pest su `ReserveBillingActionTest`, factory/reconciler del catalogo e `IndexModelActionTest`, più `markdownlint` e controllo link sui documenti aggiornati.
- **Completion criterion:** Il client Decisions prenota con `operation` conforme a `BillingInvocationBinder`, gestisce correttamente `max_price: {}` con hold mediano o `1 EUR`, mantiene `openai/gpt-6-luna-decisions` fuori dalle liste chat e la sincronizzazione del catalogo è atomica.

#### Phase 2: prontezza provider, idempotenza e sicurezza finanziaria per la generazione immagini

- **Objective:** Impedire prenotazioni di credito o marcature `submitted_at` su catene di provider immagini non configurate, garantendo la precedenza del replay idempotente e il rilascio sicuro solo su cancellazione accertata prima dell'invio.
- **Planner predictions:** Modifiche previste in `apps/control-plane/app/Actions/v1/Image/Generate.php`, `apps/control-plane/app/Services/Billing/Internal/Quote/ImageGenerationQuoteService.php`, `apps/control-plane/app/Services/Media/ImageGenerationIdempotency.php`, `apps/control-plane/app/Jobs/AI/SubmitSynchronousImageGeneration.php`, dispatcher, fallback orchestrator e contratto/driver registrati in `apps/control-plane/app/Providers/AiServiceProvider.php`. Riutilizzare le prove di `SourceBindingValidator` senza indebolirle; non sono previste modifiche al loro criterio di sicurezza. Questa fase può essere eseguita da un writer dedicato in parallelo alla Fase 1.
- **Proposed steps:**
  1. Verificare e mantenere l'esecuzione del replay idempotente prima di qualsiasi controllo di prontezza o quotazione, così che le richieste già accettate rispondano in replay anche dopo un'eventuale perdita di configurazione del provider.
  2. Introdurre un controllo di prontezza condiviso e privo di effetti collaterali (chiavi API, credenziali e configurazione webhook per ciascun driver) sull'intera catena autorizzata (primario e tutti i fallback) prima di invocare `reserve`, rifiutando l'operazione con errore tipizzato e sanitizzato senza saltare, riordinare o ridurre silenziosamente la lista di fallback.
  3. Ripetere la verifica di prontezza e di drift delle credenziali nel job e nel dispatcher prima di scrivere `submitted_at` e prima del trasporto HTTP, mantenendo intatte l'esclusione concorrente del worker e le guardie di invio e senza spostare il marcatore di invio dopo la chiamata HTTP.
  4. Consentire il rilascio singolo dell'hold tramite `SourceBindingValidator::assertReleaseProof` esclusivamente quando la richiesta viene annullata prima di qualsiasi invio esterno (`Cancelled request`, nessun tentativo sottomesso, nessun ID o prezzo provider); non liberare l'intera prenotazione come mancato invio se esiste un tentativo precedente inviato, regolando i costi noti e conservando gli esiti `unknown` reali quando fallisce un fallback successivo, mantenendo invariati il TTL di 2 ore, lo stato volatile Redis e la contabilità aggregata.
  5. Documentare l'inventario dei sette driver registrati rispetto ai nove elencati in `DRC-required-image-providers` (`OpenRouter` e `Runware` assenti in `AiServiceProvider`), chiedendo conferma esplicita all'utente prima di qualsiasi eventuale implementazione dei due driver mancanti.
- **Predicted verification:** Suite Pest mirate su ammissione billing immagini, dispatcher, fallback, idempotenza, quote e contabilità/purge media su snapshot isolata e database `testing`.
- **Completion criterion:** Nessuna richiesta immagine può trattenere credito o scrivere `submitted_at` con catena provider incompleta, il replay idempotente funziona anche a credenziali rimosse, le cancellazioni iniziali pre-chiamata rilasciano una sola volta, i fallimenti ambigui conservano lo stato `unknown` e i costi noti dei tentativi inviati restano riconciliabili.

#### Phase 3: preparazione dei prerequisiti operativi e allineamento della configurazione (flag disattivati)

- **Objective:** Predisporre e validare fuori linea tutti i prerequisiti infrastrutturali, di storage e di configurazione per wiki, OCR Mistral, Decisions e immagini, lasciando spenti i flag wiki/allegati e preservando lo stato esistente del billing. L'audit rileva il billing già attivo su entrambi i piani: non va disabilitato.
- **Planner predictions:** Verifica e preparazione del runbook e dei parametri per `config/wiki_conversion.php`, configurazione S3 privata per `SourceUploadService`, endpoint FFS `http://ffs:8080` su entrambi i piani, token scoped interni e Dockerfile/immagine del control-plane per gli strumenti PDF, senza mutare i container attivi né esporre segreti nel repository.
- **Proposed steps:**
  1. Acquisire e verificare il target S3 compatibile e le relative credenziali per gli originali privati della wiki, confermando la generazione di URL HTTPS temporanei leggibili da Mistral OCR e la totale separazione dal job di purge a 2 ore dei media generati.
  2. Acquisire l'identità dell'account Mistral, verificare i limiti effettivi e la corrispondenza con la tariffa versionata già presente in `apps/control-plane/config/wiki_conversion.php` per il modello fissato `mistral-ocr-4-1`, mantenendo escluso ElevenLabs (nessuna abilitazione per MP3/MP4).
  3. Verificare la presenza dei binari `pdfinfo` e `qpdf` nell'immagine effettiva del control-plane preservando i controlli di integrità, password e completezza del PDF, senza pre-conteggio pagine per il billing e senza introdurre nuovi renderer, LibreOffice o Pandoc.
  4. Controllare l'allineamento dell'URL base FFS a `http://ffs:8080` sia per Laravel sia per il gateway Go, la presenza dei token scoped per wiki, retrieval, outbox e FFS e la configurazione dei modelli per supervisor, subagent, proposer di categoria e riassunto (`scaledown/summarize`).
- **Predicted verification:** Controlli statici di configurazione, ispezione dei binari `pdfinfo` e `qpdf` nell'immagine di build e verifica sintattica senza attivare i flag o contattare provider a pagamento.
- **Completion criterion:** Tutti gli input esterni e i parametri di configurazione sono presenti e verificati (oppure i singoli blocchi residui sono documentati con precisione), con wiki/allegati ancora disattivati e lo stato di billing preesistente invariato.

#### Phase 4: verifica ermetica cross-plane e gate di qualità e sicurezza

- **Objective:** Dimostrare in un ambiente ermetico isolato che l'intero flusso tra Go, Laravel, PostgreSQL `testing`, S3 emulato e FFS rispetta i contratti di ammissione, prenotazione, regolamento e sicurezza prima di qualsiasi promozione runtime.
- **Planner predictions:** Aggiornamento ed esecuzione di `scripts/wiki-integration/run.sh`, `apps/execution-plane/internal/wiki/cross_runtime_integration_test.go` e delle suite di test Go e Pest su una copia/snapshot privata del sorgente, così da non interferire con i container locali che montano il repository.
- **Proposed steps:**
  1. Eseguire i controlli preflight sul database dedicato `testing` (`DB_URL` non impostato, assenza di `bootstrap/cache/config.php`, connessione risolta su `testing`) utilizzando i target del `Makefile` principale (preferendo Podman se compatibile o Docker come fallback) senza alcuna chiave reale dei provider.
  2. Usare i target root `make go ARGS="vet ./..."` e `make go ARGS="test -race -count=1 ./internal/decisions ./internal/wiki ./internal/billing ./internal/orchestrator ./internal/gateway"` sui pacchetti `internal/decisions`, `internal/wiki`, `internal/billing`, `internal/orchestrator` e `internal/gateway`.
  3. Lanciare le suite Pest `ReserveBillingActionTest`, sync/factory/reconciler del catalogo modelli, guardie di selezione/default modelli, `BillingImageAdmissionTest`, `SubmitSynchronousImageGenerationTest`, `ProviderDispatcherTest`, `ProvidersAndFallbackTest`, `ImageGenerationIdempotencyTest`, `ImageGenerationQuoteTest`, suite di contabilità/purge media e tutte le suite upstream di Wiki Conversion che verificano l'ammissione no-hold.
  4. Estendere `scripts/wiki-integration/run.sh` e `internal/wiki/cross_runtime_integration_test.go` (tramite `make wiki-smoke` o harness protetto equivalente) per eseguire vere richieste HTTP firmate HMAC dal gateway Go verso Laravel con identità sorgente persistita, billing esplicitamente abilitato, hold mediano/senza prezzo per Decisions e no-hold per OCR contro provider finti, emulatore S3 privato e FFS.
  5. Coprire esplicitamente i casi limite: fondi o cap insufficienti, ammissione no-hold con saldo `> 0`, costo reale superiore all'hold (overage su lavoro ammesso), esito `unknown`, claim obsoleto e replay idempotente, richieste duplicate, configurazione mancante o persa dopo l'accettazione, fallback non quotabile e mancata esposizione dei modelli Decisions in Chat; congelare poi il pacchetto ed eseguire i gate obbligatori di qualità e sicurezza.
- **Predicted verification:** Passaggio completo dei test Go (`-race`, `vet`), delle suite Pest e dell'harness cross-plane `wiki-smoke` con billing attivo; coverage tra 80% e 100% sulle righe eseguibili del delta (>=90% per ogni suite Action); verdetto PASS sui gate di qualità e sicurezza e pulizia di ogni risorsa effimera di test.
- **Completion criterion:** Tutte le suite delta e upstream passano in isolamento ermetico, la copertura soddisfa le soglie obbligatorie e i revisori di qualità e sicurezza hanno approvato il pacchetto congelato.

#### Phase 5: backup, migrazione incrementale e rollout runtime controllato (gate soggetto ad approvazione separata)

- **Objective:** Applicare in sicurezza le migrazioni database pendenti e promuovere il codice verificato sul runtime target, attivando wiki e allegati per ultimi solo dopo la verifica dei prerequisiti, senza disabilitare o modificare le politiche del billing già attivo.
- **Planner predictions:** Questa fase non è autorizzata dal presente piano e richiede un'approvazione esplicita e separata dell'utente dopo il completamento delle Fasi 1-4. Coinvolge i database esistenti (applicazione PostgreSQL e FFS) e i container runtime di PHP, queue, scheduler e gateway Go.
- **Proposed steps:**
  1. Verificare l'assenza di turni, job di conversione o generazioni immagini attive, registrare i metadati prima dell'intervento (conteggi tabelle, stato migrazioni, hash immagini e commit) ed eseguire un backup completo e verificato sia del database applicativo sia del database FFS.
  2. Inventariare tutte le migrazioni pendenti effettive sull'ambiente target (inclusa la migrazione per `error_message` sulla wiki e la migrazione incrementale sull'admission-mode del billing) e verificare che siano solo di schema, valutando la compatibilità del rollback applicativo. La migrazione no-hold vieta il rollback distruttivo in presenza di record a zero: non presumere che un `down` sia sempre eseguibile. Procedere senza usare mai `migrate:fresh`, `db:seed`, accrediti gratuiti o modifiche manuali ai dati.
  3. Applicare la migrazione incrementale sull'admission-mode prima di promuovere il nuovo codice sorgente, verificando l'integrità dei metadati dopo la migrazione.
  4. Promuovere i pacchetti con hash e provenienza verificati per control-plane, worker queue, scheduler e gateway Go preservando i gate billing esistenti e lasciando wiki/allegati inizialmente disattivati; verificare le sonde di salute (`/up`, `/health`) e i controlli tecnici privi di chiamate esterne.
  5. Attivare per ultimi wiki e allegati con una sequenza coordinata e verificata su PHP, queue, scheduler e gateway Go, senza promettere atomicità tra processi e mantenendo coerenti i gate billing, verificando che gli hold positivi legacy restino intatti e registrando lo stato post-rollout.
- **Predicted verification:** Verifica dei file di backup dei due database, output di `migrate:status` prima e dopo, confronto degli hash dei pacchetti distribuiti, sonde di salute dei container e invarianza dei saldi e dei dati esistenti.
- **Completion criterion:** Migrazioni applicate nell'ordine corretto, servizi allineati alla stessa versione sorgente verificata, flag attivi in modo coerente e nessun degrado o perdita di dati sui database esistenti.

#### Phase 6: verifica end-to-end reale a costo limitato (gate soggetto ad approvazione separata)

- **Objective:** Eseguire uno smoke test reale strettamente limitato nei costi per certificare sul campo la catena completa wiki/Decisions e la generazione immagini sui soli provider autorizzati.
- **Planner predictions:** Questa fase non è autorizzata ora e richiede un'ulteriore approvazione esplicita dell'utente con budget massimo di spesa e numero massimo di richieste fissati prima dell'avvio, arresto immediato al primo errore e divieto assoluto di retry automatici a pagamento.
- **Proposed steps:**
  1. Con tetto rigido di richieste e costo configurato, eseguire un singolo flusso documentale reale: upload del file sorgente -> conversione Mistral OCR (`mistral-ocr-4-1`) -> scrittura in inbox su FFS -> classificazione tramite OpenRouter Decisions (`openai/gpt-6-luna-decisions`) -> aggiornamento catalogo -> query di retrieval. Usare un catalogo non vuoto per esercitare Decisions: a catalogo vuoto il codice assegna `new_category` senza chiamarlo, poi il team gestito crea la categoria. Contabilizzare nel budget tutte le chiamate di riassunto, leader, proposer, Decisions e retrieval, non solo l'OCR. Verificare separatamente gli stati di conversione completata e indicizzazione completata: il completamento OCR non emette da solo l'evento wiki di file processato.
  2. Eseguire una singola richiesta di generazione immagine su ciascun provider esplicitamente autorizzato per lo smoke test, verificando la pre-validazione della catena e la registrazione del ciclo di vita del job.
  3. Ispezionare le righe di contabilità e le transazioni di credito per confermare che l'OCR abbia usato l'ammissione no-hold (`0.000000000000`) seguita dall'addebito del costo effettivo, che Decisions e immagini abbiano regolato il costo reale (o marcato `unknown` in caso di mancato ritorno del costo dal provider, mai zero) e che nessuna risposta ottenuta da `quoteReplay` o replay idempotente venga contabilizzata come nuovo addebito o usata come prova di chiamata live.
- **Predicted verification:** Evidenza delle righe di prenotazione e regolamento nel database applicativo, stato delle revisioni su FFS, log privi di segreti e rispetto rigoroso del tetto di spesa autorizzato.
- **Completion criterion:** Flusso end-to-end wiki/Decisions e smoke immagini completati entro il budget autorizzato, con prova contabile distinta per conversione, indicizzazione e generazione e senza addebiti spuri su replay.

## Execution ledger

### Ledger rules

Solo l'orchestrator aggiorna lo snapshot di esecuzione, i checkpoint e lo stato del piano dopo l'approvazione. La baseline del planner resta immutabile; eventuali deviazioni di perimetro o di contratto emerse durante il lavoro vanno registrate nel Plan-variation ledger con le relative evidenze e approvazioni.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-07T11:19:27Z: autorizzazione ricevuta e sincronizzazione bloccata

- **Event:** Inizio del coordinamento, implementazione non avviata.
- **Planner prediction:** Baseline `e48ae06`, precedentemente avanti di cinque commit e senza commit remoti mancanti; attivazione e smoke a pagamento separati.
- **Subagent claims:** None.
- **Orchestrator finding:** L'utente autorizza il lavoro e conferma il branch corrente; dichiara una nuova installazione senza dati. Il piano conserva la sua baseline immutabile e le sezioni di ledger richieste.
- **Independently verified facts:** `chezmoi update --force` ha successo. `git remote show origin` conferma default `alpha` e branch corrente diverso ma autorizzato. `git pull --ff-only` acquisisce quattro nuovi commit remoti e rifiuta la sincronizzazione perché ci sono cinque commit locali distinti; worktree e indice restano senza modifiche tracciate. I tre percorsi non tracciati preesistenti sono preservati.
- **Decision and impact:** Non usare reset, rebase o sovrascritture per forzare il fast-forward. Richiedere conferma per integrare le due storie. Nessun deployment, test distruttivo, migrazione o chiamata provider eseguito.
- **Next action:** Conferma utente sul merge, poi verifica della baseline sincronizzata e delle autorità aggiornate. Il budget per smoke reali resta non autorizzato.

#### Checkpoint 2026-11-07T11:22:29Z: merge autorizzato e baseline sincronizzata

- **Event:** Rimosso il blocco Git senza scartare modifiche locali o remote.
- **Planner prediction:** Ricerca basata su `e48ae06`; sincronizzazione prima dell'implementazione.
- **Subagent claims:** None.
- **Orchestrator finding:** Il merge integra i cambiamenti remoti console/onboarding senza alterare la slice locale no-hold Mistral. Le autorità aggiornate rimuovono l'obbligo di issue per endpoint, mantenendo il generatore e i gate di verifica.
- **Independently verified facts:** Merge `ort` senza conflitti, `git pull --ff-only` riporta repository aggiornato; `origin/feature/user-company-projects` e `3f2dc27` sono antenati di HEAD `812e811`. Indice e file tracciati puliti, artefatti preesistenti invariati.
- **Decision and impact:** Inizio dell'implementazione a partire dalla nuova baseline `812e811`. Le slice sono separate per ownership; nessuna nuova migrazione prevista, nessuna race necessaria per le correzioni vincolate da root cause già verificate. Preparare un harness privato prima dei test PHP.
- **Next action:** Writer dedicati per correzioni e harness, quindi verifica indipendente del delta e gate qualità/sicurezza.

#### Checkpoint 2026-11-07T16:52:26Z: Decisions e catalogo verificati

- **Event:** Fase 1 completata sul sorgente, senza attivazione runtime.
- **Planner prediction:** Operazione conforme a fase/scopo, prezzi opzionali, catalogo Decisions senza esposizione come Chat.
- **Subagent claims:** Writer distinti hanno proposto il client e il catalogo; i risultati sono stati ispezionati e corretti prima dell'accettazione.
- **Orchestrator finding:** Operazione derivata dall'intent persistito; modello approvato e provider policy invariati; `max_price` opzionale con stringhe decimali esatte; cap nel campo documentato `provider.options`, senza `max_tokens` top-level. Il catalogo autenticato richiede esplicitamente tutte le modalità e conserva localmente text/decisions. Chat, default e ruoli wiki escludono Decisions-only preservando le precedenti semantiche dei default text e dei metadati legacy.
- **Independently verified facts:** Parent ha letto schema OpenRouter e metadati pubblici senza autenticazione o inferenza. Suite Go race/vet, test PHP catalogo/selezione/prenotazione e chiamate HMAC reali verso Laravel passano. I casi negativi non invocano il provider finto né creano hold.
- **Decision and impact:** Nessuna riga di catalogo inventata, nuova tabella, migrazione o sostituzione del modello. L'enforcement effettivo del cap lato provider rimane non dimostrato senza smoke autorizzato.
- **Next action:** Completare la configurazione operativa prima dell'attivazione.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-07T16:52:26Z: immagini verificate con annullamento atomico

- **Event:** Fase 2 completata sul sorgente.
- **Planner prediction:** Readiness prima dell'hold e dell'invio, replay invariato, nessun rimborso indiscriminato degli unknown.
- **Subagent claims:** La prima consegna è stata corretta dopo l'ispezione del parent per atomicità, concorrenza, guardia nei driver e fixture di test; i primi risultati su un harness diverso non sono stati accettati come prova finale.
- **Orchestrator finding:** Guardia condivisa sull'intera catena, sul job, dispatcher, fallback e tutti i sette driver registrati. Annullamento iniziale, rilascio, aggregati e obbligo di notifica condividono la transazione; notifica post-commit. Un worker obsoleto non sovrascrive un tentativo corrente già claimed; un fallback mai inviato non libera i costi di tentativi precedenti. La normalizzazione della valuta conserva unknown reali, senza indebolire le prove di rilascio.
- **Independently verified facts:** Parent ha eseguito regressioni su credito insufficiente, config mancante/persa, replay, duplicati, errore durante il release, notifica fallita dopo commit, claim concorrente e tentativi precedenti noti/unknown. Test delta/upstream verdi, soglie di copertura rispettate, gate indipendenti finali PASS.
- **Decision and impact:** Conservati tenancy, retention di due ore, idempotenza e contabilità per contributi. Nessun nuovo driver OpenRouter/Runware, nessuna credenziale inventata o chiamata reale.
- **Next action:** Ricevere configurazione dei provider che l'utente intende attivare.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-07T16:52:26Z: prerequisiti esterni mancanti

- **Event:** Fase 3 bloccata sugli input operativi; documentazione corrente allineata.
- **Planner prediction:** Storage privato, mapping originale/FFS, strumenti PDF, account e limiti Mistral, token scoped e modelli pronti prima dei flag.
- **Subagent claims:** L'inventario ausiliario ha usato evidenze precedenti e ha esplicitato il proprio limite di accesso; non è stato trattato come un nuovo audit runtime.
- **Orchestrator finding:** Il mapping storage/record/handle FFS esiste già e non richiede un secondo store Markdown. Il campo pubblico wiki `billing.status=inactive` resta il contratto di telemetria, distinto dall'enforcement finanziario interno. Nuova installazione e assenza di dati importanti non sostituiscono storage e account provider.
- **Independently verified facts:** Parent ha verificato solo presenza/assenza delle configurazioni, senza emettere segreti; gli input S3, account/limiti Mistral, token/modelli wiki e provider immagini elencati nello snapshot risultano assenti. L'harness isolato dispone degli strumenti PDF, ma non certifica l'immagine futura di deployment.
- **Decision and impact:** Nessuna modifica ai segreti, flag runtime, immagini attive o database demo. ElevenLabs resta fuori ambito.
- **Next action:** Ricevere storage e account configurati, poi preparare e verificare il pacchetto operativo sul target esplicito.

#### Checkpoint 2026-11-08T10:42:10Z: attestazioni manuali eliminate

- **Event:** Variazione V-003 completata, nessuna attivazione.
- **Planner prediction:** Il prerequisito manuale di verifica limiti nella baseline è superato dalla nuova richiesta esplicita dell'utente per configurazione open source essenziale.
- **Subagent claims:** Writer backend e documentazione separati hanno rimosso i due flag; il parent ha respinto la prima descrizione che inventava base URL HTTPS configurabili e delegato una correzione limitata alle frasi nuove.
- **Orchestrator finding:** Esistono solo due env runtime di questa classe. Entrambi eliminati da config, adattatori e template, senza chiavi residue, default, rinomine o sostituti. I requisiti reali di account/tariffa, API key, webhook, HTTPS del documento, dimensione/durata, no-hold e unknown restano intatti. I sette test PHP precedenti conservano i propri casi; la sola asserzione obsoleta sul flag viene riscritta secondo il comportamento approvato, mantenendo i contatori di nessun retry ambiguo.
- **Independently verified facts:** Parent ha confrontato i 16 file con la baseline privata del worktree, preservando i 67 file precedentemente recensiti non sovrapposti e tutte le altre modifiche preesistenti. Root Make con override dell'harness: source sync/manifest/vendor e 34 preflight PASS, migrazioni sul solo `testing` usa-e-getta, 203 test PHP / 1.076 asserzioni senza errori/fallimenti/skip. `python3 -m unittest discover -s .github/scripts/tests -v`: 276 PASS; modulo delta strumentato: 13 PASS. Pint dieci file, lint/link quattro guide e whitespace PASS. Nessun nuovo env di attestazione risulta dichiarato nel runtime PHP o Go.
- **Coverage evidence:** Unica riga PHP di produzione aggiunta/modificata coperta 1/1 (100%), Mistral complessivo 23/23 (100%). ElevenLabs è sola eliminazione di rami senza nuove righe eseguibili; classe residua 44/50 (88%) e guardie credenziali esercitate dai casi negativi. Python delta 10/10 (100%), modulo 114/116 (98,28%). Template/config/doc non aggiungono righe eseguibili e hanno test espliciti di assenza delle vecchie chiavi.
- **Gate evidence:** `quality-gate-a` PASS e `security-review-specialist-a` PASS, strict read-only e response-only. Manifest sorgente `2380a6220e790cd01a3549e320d0c76d5f0eef910035b8e9f82b94e38bca8cdf`; elenco hash dei 16 file `cddef332ced958407c5a009c2c739811ad24919880685861a4c3426ae8af6f06`; diff `857fdac7a81356046d64983fbe8162b9204803c9cf5c28595ed9a7c392b73865`. Il cursore qualità avanza a questo delta senza reinterpretare le prove precedenti.
- **Decision and impact:** Nessuna modifica a schema, credenziali, feature toggle effettivi o opt-in di test; nessun commit, push, deploy o HTTP provider reale. Rimossi quattro container di test, rete e volume; il parent ha verificato preservati i 22 container preesistenti con immagini e mount invariati. Evidenze precedenti conservate separatamente.
- **Next action:** Completare soltanto i prerequisiti operativi effettivi. Le precedenti frasi su un flag di limiti verificati come blocco corrente sono superate da questo checkpoint.

### Phase 4 execution checkpoints

#### Checkpoint 2026-11-07T16:52:26Z: verifica finanziaria e gate chiusi

- **Event:** Slice di verifica del delta e gate completata; integrazione wiki completa FFS/S3 non eseguita e non dichiarata conclusa.
- **Planner prediction:** Test delta/upstream, canale HTTP reale fra piani, copertura e gate indipendenti prima del rollout.
- **Subagent claims:** Harness privato e test aggiunti da writer dedicati; il parent ha ispezionato i file ed eseguito personalmente i comandi finali.
- **Orchestrator finding:** Snapshot immutabile, vendor completo allineato al lock, database `testing` isolato, quattro servizi senza porte pubblicate su rete interna, Redis senza persistenza, nessun segreto provider reale. Corrette le fixture e il cablaggio del ledger nel test cross-plane senza indebolire guardie di produzione o assertion.
- **Independently verified facts:** Root Make con harness privato: 2.142 test PHP / 10.830 asserzioni, poi 41 test / 871 asserzioni per strumentazione bootstrap e 63 test / 332 asserzioni dopo correzioni di review, sempre senza errori, fallimenti o skip. Suite Go completa con race, coverage e vet PASS. HMAC Go → Laravel reale con ledger abilitato, provider locale finto, errori di tenant/owner/fence/fase/lease, overage, unknown, duplicati, release e replay PASS. Pint su 49 file, Markdown/link, shell e contratti OpenAPI identici PASS.
- **Coverage evidence:** PHP 491/511 righe eseguibili del delta (96,09%), Go 55/59 (93,22%), runner Bash 197/234 (84,2%) da tracce di sole righe e denominatore AST. Entrambe le Action modificate hanno delta al 100% e copertura complessiva oltre il 90%. Le righe della factory sono state rivalutate dopo la rimozione del docblock, senza usare offset obsoleti.
- **Gate evidence:** Primo quality gate FAIL per un nuovo PHPDoc e un import globale inefficace; delegata la sola rimozione e ripetuti deterministico e judgment. Esiti finali `quality-gate-a` PASS e `security-review-specialist-a` PASS. Manifest sorgente finale `cd90781e489c36fad6f8207fa549e19aa0f51090e1ac0ed91bc3edb6c3e4ce72`; hash dell'elenco SHA-256 dei 70 file `bacda714d9c3cf6fc822f41838d0fbda0333a25e93fecb0b022262a85ad8bc9b`; diff `0f2902e394573fba8408f0720aff45e80b40562812d46437b2c722f1303d8d28`. I reviewer hanno verificato continuità e assenza di drift; il cursore qualità avanza a questo pacchetto.
- **Decision and impact:** Prova finanziaria cross-plane reale, non una certificazione di provider o del ciclo completo upload/OCR/FFS/catalogo/retrieval. Nessun test eliminato o saltato per ottenere verde. Rimossi i quattro container temporanei, rete e volume; il parent ha verificato preservati i 22 container preesistenti con immagini e mount invariati.
- **Next action:** Riprendere dalla Fase 3 quando gli input esterni sono disponibili; rivalidare il pacchetto operativo e completare le prove di flusso richieste senza inferenze a pagamento implicite.

### Phase 5 execution checkpoints

#### Checkpoint 2026-11-11T17:51:30Z: ripresa sulla revisione corrente e console inclusa

- **Event:** L'utente segnala il frontend obsoleto e autorizza a continuare dopo avere fornito S3 ed ElevenLabs.
- **Planner prediction:** Aggiornamento coordinato dei consumer prima dell'attivazione, preservando dati e contratti.
- **Subagent claims:** Locator distinti hanno individuato autorità, aspettative, precedenti gate e percorsi di build; nessun risultato precedente certifica questo nuovo HEAD.
- **Orchestrator finding:** Il precedente intervento del 2026-11-11 era env-only: non ricompilava console, PHP o Go. La nuova richiesta autorizza una release coerente del sorgente attuale, non una nuova funzionalità, un reset o una prova AI a pagamento.
- **Independently verified facts:** HEAD `9117967221e433eea4ebabba23b7a2278ad6abc1`, branch già autorizzato, worktree tracciato e indice puliti, nessun merge in corso; fetch e pull fast-forward senza cambiamenti. I dodici servizi attuali sono healthy. Verifica di sola presenza conferma S3 ed ElevenLabs correttamente nominati e gli account/token/modelli residui mancanti. Root `.env` non modificato.
- **Decision and impact:** Congelare la revisione per tutte le build. Preparare console e backend/edge con ownership disgiunta, senza applicare prima dei gate; backup prima delle sole migrazioni incrementali. Nessuna promozione del worktree mutabile, nessuna attivazione silenziosa dei sottosistemi incompleti.
- **Next action:** Build e test dai sorgenti congelati, confronto del pacchetto col live, approvazione del rollout dopo qualità e sicurezza.

#### Checkpoint 2026-11-11T22:34:51Z: release corrente applicata e frontend verificato

- **Event:** Completata la variazione V-004 dopo il gate sul pacchetto esatto; nessuna modifica applicativa richiesta.
- **Actual changed files:** Solo artefatti privati sotto `~/.cache/envai-current-release-20261111-9117967/`, immagini costruite dalla revisione congelata, quattro entrypoint privati e questo ledger. Rimossi dal candidato i vecchi mount sorgente/vendor; immagine PHP adattata a UID/GID storage esistenti senza cambiare permessi host o byte applicativi.
- **Verification before apply:** Parent ha riprodotto console lint/format/typecheck/build, 2.272 unitari e 226 browser (coverage righe 97,05%), Go race/vet, contratti edge e suite PHP pertinenti (1.045 test, 7.048 asserzioni). L'avviso preesistente sull'import globale `Closure` non è stato soppresso. Helper: 47 test, 91% righe e 89% combinata; smoke Apache/storage e manutenzione renderizzata verificati. Manifest statico `3eb943108cb62ef33452d4b84ca48c9420899bca39a7defae77e406eac9a2062`; quality e security PASS dopo due correzioni recovery.
- **Actual apply:** Manutenzione renderizzata, consumer fermati e zero lavoro; backup applicazione/FFS esclusivi 0600 con verifica archivio; nessun backup/restore Redis. Applicate solo le due migrazioni pendenti per detached journal kind e admission mode. Concesso solo `SELECT (workspace_id, type, target_id)` su `wiki_category_entries` a `scenario_gateway`, senza privilegi wallet/DDL/DELETE. Ricreati control plane, queue, scheduler, gateway, edge e console con immagini fissate. Confronti completi di contabilità e configurazione protetta in memoria, prove scritte prima della riapertura finale.
- **Orchestrator finding and correction:** La normale invocazione del helper falliva prima di Artisan perché il file era rimasto 0600, mentre apply/post usavano `python3`. Delegato esclusivamente il ripristino 0700 owner-only, con byte e pin invariati; verificati root Make, CLI e quattro passthrough reali. Quality e security focalizzati PASS sulla correzione, senza ulteriori ricreazioni.
- **Independently verified facts:** Parent postflight reale PASS: dodici healthy, sei immagini esatte della revisione, sei ID non target invariati, nessun mount che mascheri il codice e 67 migrazioni. Tutti i 180 file console esposti via edge coincidono con l'export fissato. Browser fresco apre login funzionante; login/register e health 200, endpoint autenticati anonimi 401, legacy/internal/dotenv 404. Root `.env`, APP_KEY, KEK, SMTP, DB e preparazione preservati.
- **Catalog follow-up:** Un solo sync account-scoped non fatturato tramite root Make ha creato 76 modelli, aggiornato 395 e marcato 75 non disponibili; totale 546, inclusi 37 Decisions-only. Parent SELECT conferma il modello Decisions canonico disponibile con limiti token positivi, escluso da Chat; nessun prezzo o modello inventato, nessuna inferenza o chiave progetto usata.
- **Limitations:** Credenziali presenti non provano S3, callback o inferenza. Billing resta attivo, wiki/allegati disattivati; nessuna chiamata AI a pagamento, messaggio, nuova credenziale, seed, reset, credito gratuito, push o intervento su altre installazioni. I servizi richiesti restano attivi; container di verifica propri rimossi.
- **Artifacts:** `runtime/evidence/apply-phase.json`, `runtime/evidence/postflight.json`, `runtime/evidence/parent-independent-live-post.log` e `runtime/evidence/parent-owner-exec-continuity.md` nella directory privata della release. Nessun valore o fingerprint di credenziali nelle prove riportate.
- **Next action:** Risolvere gli input esterni restanti e ottenere il budget prima dei workflow wiki/audio e degli smoke reali. La pubblicazione della release corrente non è più un blocco.

#### Checkpoint 2026-11-12T03:51:35Z: corretto il blocco login Apache dopo il rilascio

- **Event:** L'utente non riesce ad accedere, pur avendo il database preservato. Rendering della pagina e rifiuto anonimo non erano una prova sufficiente di login positivo.
- **Independently verified cause:** Il wildcard `SetEnvIf Authorization "(.*)"` nel nuovo Apache sintetizza un header vuoto anche se assente. Il guard umano lo rifiuta correttamente. Scartato il regex non vuoto perché perde gli header esplicitamente vuoti; usato `CGIPassAuth On`, senza modificare middleware o password.
- **Actual files:** `apps/control-plane/docker/production/apache-laravel.conf`, nuovo test `apps/control-plane/tests/Unit/Docker/ApacheAuthorizationHeaderTest.php` e pacchetto privato `~/.cache/envai-auth-repair-20261111/`. Nessuna modifica applicativa finanziaria o di schema.
- **Verification:** Parent prova Apache/Laravel reale su PostgreSQL `testing` isolato, seeder locale protetto, login sintetico completo, scope progetto, logout, header vuoto/bearer/basic/malformato e CSRF; Pint e suite auth/company/project PASS. Fixture curl nativa senza segreti in argv. Helper finale: 76 test, righe 93%, combinata 91%, delta eseguibile 84,38%; configurazione Apache coverage N/A con prova server reale.
- **Rollout and failure history:** Primo apply bloccato da restart concorrenti di worker in un altro progetto; vecchie immagini e alias ripristinati ma manutenzione mantenuta perché la continuità non era interamente verificata. Evidenze storiche conservate. Corretto il guard: solo lifecycle esterno osservato, identità/configurazioni esterne e nove servizi propri ancora protetti, nessuna operazione sull'altro progetto. Resume a nuova approvazione, baseline/prove distinte e fence prima dell'ultima riapertura; nessun rollback o scrittura di servizio dopo ammissione possibile.
- **Gate and actual result:** Quality `quality-gate-b` e security `security-review-specialist-a` PASS sul manifest `732d6f845f69b32b3dceecf5aa4ed65330e932806442433ad6f34458be0c0bc5`. Resume reale e post separato exit 0; dodici healthy, soli tre PHP su immagine derivata `614954fb822b94fc0e2db9f70b62ab6604c5dc061efbce93bad7b9758ea35fa6`, nove non target e quattro alias verificati. Tutti i dati restano: 2 utenti, 6 progetti, 15 chat, 15 chiavi, 44 reservation, 67 migrazioni. Contabilità, segreti e un vecchio esito unknown preservati in memoria sotto manutenzione, senza replay o accrediti.
- **Public verification and limit:** Browser fresco: CSRF 200 con cookie/token, flusso effettivo `X-CSRF-TOKEN` raggiunge il controllo credenziali e non il precedente rifiuto bearer; header esplicitamente vuoto ancora 401. Prova live negativa su identità inesistente, non password dell'utente. Conferma finale di accesso al suo account affidata al suo nuovo tentativo.
- **Next action:** Nessuna nuova azione automatica sul login. Conservare hotfix e alias; proseguire separatamente gli input wiki/audio e le prove autorizzate residue. Nessun reset, seed live, modifica password, nuova chiave, chiamata AI, attivazione wiki/allegati o push. Container/reti di test propri rimossi; volumi anonimi di provenienza ambigua non cancellati.

#### Checkpoint 2026-11-07T16:52:26Z: rollout non eseguito

- **Event:** Fase 5 bloccata dai prerequisiti, non da una necessità di reset dei dati.
- **Orchestrator finding:** L'utente richiede l'attivazione sulla nuova installazione, ma non sono disponibili storage/account/credenziali verificati né un target aggiornato da confondere con la demo congelata.
- **Independently verified facts:** Nessuna migrazione, reseed, accredito, installazione del sorgente o ricreazione dei servizi applicativi è stata effettuata sul runtime. Solo database usa-e-getta di test sono stati migrati.
- **Decision and impact:** Il no-hold Mistral resta da installare applicando prima la sua migrazione incrementale e controllando tutte le altre migrazioni effettivamente pendenti.
- **Next action:** Completare readiness e target, poi procedura operativa verificata senza reset.

### Phase 6 execution checkpoints

#### Checkpoint 2026-11-07T16:52:26Z: smoke reale non autorizzato

- **Event:** Fase 6 bloccata finché mancano budget e prerequisiti.
- **Independently verified facts:** Nessuna chiamata a pagamento, upload reale, replay di messaggi o generazione provider è stata inviata. Le risposte dei test sono sintetiche e locali.
- **Decision and impact:** Nessuna equivalenza fra test sintetici, quotazione tecnica e successo provider reale. Restano distinti conversione e indicizzazione.
- **Next action:** Richiedere budget e numero massimo di richieste dopo l'attivazione verificata.

## Plan-variation ledger

### Variation V-001: discovery e wire Decisions verificati sul contratto ufficiale

- **Baseline reference:** Fase 1, verifica discovery e supporto dei limiti tecnici.
- **Discovered evidence:** Parent ha letto lo schema OpenAPI e i metadati pubblici: anche `/models/user` filtra text per default; `provider.options` è documentato, `max_tokens` top-level no; le tariffe di routing sono stringhe decimali.
- **Decision:** Un unico fetch autenticato `output_modalities=all`, paginazione completa e filtro locale text/decisions, senza seconda tabella o dati inventati; adattatore Decisions separato da Chat.
- **Scope and downstream impact:** Nessun cambio di modello, prezzo, policy finanziaria, schema o provider consentito. Test di contratto dedicati e validazione dei selettori Chat prima della pubblicazione delle nuove righe.
- **Approval:** Entro l'allineamento di contratto approvato; non viene dichiarato enforcement runtime non provato.
- **Resolution:** Fase 1 verificata, test e gate finali PASS.

### Variation V-002: evidenza cross-plane finanziaria distinta dal ciclo wiki completo

- **Baseline reference:** Fase 4, harness wiki cross-runtime e flusso con S3/FFS.
- **Discovered evidence:** Il delta modifica binding Decisions, discovery/eligibility e readiness immagini, non il trasporto FFS; il canale finanziario necessitava una prova diretta indipendente dai mock isolati.
- **Decision:** Aggiunto un harness focalizzato con Go e Laravel reali, PostgreSQL e fake provider locale, oltre alle suite Wiki Conversion upstream. Non viene chiamato equivalente a una prova completa upload/OCR/FFS/retrieval.
- **Scope and downstream impact:** Fixture soltanto tramite seeder con guardie rigide e output privato, nessuna DDL Go o credenziale reale. L'integrazione wiki completa resta esplicitamente non eseguita e richiesta prima della chiusura complessiva.
- **Approval:** Nessun nuovo comportamento prodotto; limita le affermazioni di verifica, non elimina i criteri finali.
- **Resolution:** Slice sorgente e gate chiusi; piano complessivo bloccato sui passaggi operativi e sulle prove residue.

### Variation V-003: rimuovere attestazioni manuali dalla configurazione open source

- **Baseline reference:** Fase 3 e checkpoint del 2026-11-07 che citano i limiti verificati come prerequisito runtime.
- **Discovered evidence:** L'utente richiede esplicitamente di eliminare gli env di tutela inutili in produzione, senza mantenerli neppure con un default, in vista del rilascio open source. Inventario runtime e analisi indipendente trovano solo due attestazioni manuali equivalenti: i flag Mistral ed ElevenLabs. Nessuna direttiva o aspettativa ne impone l'esistenza.
- **Decision:** Rimuovere interamente i due env, le corrispondenti chiavi config e i rami di attestazione; nessun default `true`, rinomina, nuovo flag o sostituto in codice. Conservare controlli reali di credenziali, account e tariffa congelata, webhook, HTTPS, dimensione/durata, no-hold e contabilità. Rimuovere anche le istruzioni correnti che chiedono di impostare tali flag.
- **Scope and downstream impact:** Config provider, due adattatori, fixture/test PHP e test statico della configurazione, `.env.example` e quattro guide correnti. Le sole asserzioni di rifiuto per flag `false` saranno riscritte secondo il nuovo comportamento approvato, mantenendo la prova di nessun retry ambiguo e aggiungendo i casi di credenziali mancanti. Nessun cambio di schema o workflow ElevenLabs, nessun nuovo driver e nessuna attivazione.
- **Approval:** Approvazione esplicita dell'utente il 2026-11-08 per la rimozione, non per rimuovere autenticazione, contabilità, feature toggle effettivi o opt-in dei test distruttivi. Branch già confermato; nessuna variazione di branch.
- **Resolution:** Completata e verificata nel checkpoint 2026-11-08T10:42:10Z. Il parent ha preservato la baseline precedente e misurato il nuovo delta separatamente. Le affermazioni storiche sui flag restano evidenza dell'epoca, superata da questa variazione e non riscritta retroattivamente.

### Variation V-004: aggiornare l'intero runtime corrente, console inclusa

- **Baseline reference:** Fasi 3 e 5, completamento dei prerequisiti e promozione del sorgente verificato.
- **Discovered evidence:** Il riavvio env-only preservava intenzionalmente le immagini precedenti; il frontend in esecuzione risale ancora al rilascio precedente. Il repository ora contiene nuovi merge committati e puliti alla revisione `9117967`.
- **Decision:** L'utente richiede esplicitamente di continuare e vedere il frontend corrente. Includere console e gli altri componenti monorepo necessari nella release coordinata, con provenienza e test della stessa revisione; non confondere questo con l'attivazione automatica di wiki/audio ancora incompleti.
- **Scope and downstream impact:** Artefatti privati di build e rollout, nuove immagini dai Dockerfile correnti, backup dei database, sole migrazioni effettivamente pendenti e grants minimi richiesti. Nessuna modifica applicativa, dipendenza o altro repository prevista.
- **Approval:** Richiesta utente di aggiornamento allo stato corrente e prosecuzione dopo aggiunta delle credenziali. Restano vincolanti conservazione dei dati, gate, esclusione di reset/reseed e autorizzazione separata per inferenza a pagamento.
- **Resolution:** Completata al checkpoint 2026-11-11T22:34:51Z: release corrente pubblicata, migrazioni/grant minimi, catalogo aggiornato e frontend verificato HTTP/browser. Baseline originaria preservata; attivazione wiki/allegati e prove a pagamento restano distinte.

## Closure evidence

### Final outcome

Il follow-up del 2026-11-08 elimina anche entrambe le attestazioni manuali di configurazione, senza default o sostituti; 16 file verificati e gate PASS, dettagli nel checkpoint V-003. Il rilascio open source non richiede più quelle dichiarazioni manuali.

Correzioni sorgente completate e verificate per Decisions/catalogo e readiness immagini, preservando il no-hold Mistral. Il 2026-11-11 è stata pubblicata la release corrente `9117967` con console, PHP, gateway ed edge coerenti, due migrazioni incrementali, grant minimo e catalogo reale aggiornato senza inferenza. Il task complessivo resta aperto per configurazione esterna e dimostrazione wiki completa, non per il frontend o un rollout ancora da eseguire. Nessun reset, reseed, accredito, chiamata AI a pagamento o push.

### Quality and security evidence

Pacchetto di 70 file verificato indipendentemente, test e coperture riportati nel checkpoint della Fase 4, quality e security finali PASS dopo correzione dei due rilievi non comportamentali. Evidence privata conservata nell'harness `envai-env101-20261107`; tutti i suoi servizi, rete e volume temporanei rimossi. Le modifiche a questo ledger restano fuori dal pacchetto di codice congelato.

### Operation record

Aggiornamenti fino al 2026-11-11 in [Internal team test chat](../operations/2026-10-24-console-team-test-chat.md), mantenendo le evidenze storiche e distinguendo sorgente, release realmente pubblicata e attivazione wiki residua.
