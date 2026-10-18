---
document_type: mycelium-research
status: completed
created_at: 2026-10-06
scope: Valutazione documentale di Mistral OCR e DeepSeek OCR self-hosted su Runpod prima del guardrail PII, senza deployment o benchmark eseguiti.
baseline_commit: d813b9beb004c08e8d2e5ba5ed4cbd4c18ba8be3
working_branch: fix/atp-event-conformance
rizzo_baseline_commit: 30d6f9c675e245bc8494df959adaeaa9d8de35c7
local_delta: Research sul registro PII e .ai-telemetry preesistenti; nessuna modifica applicativa prodotta da questa indagine.
---

# OCR privato prima del guardrail PII

## Ambito e risultato

L'utente chiede se convenga usare Mistral OCR o DeepSeek OCR su un'istanza gestita da noi, per esempio Runpod. La ricerca confronta disponibilità self-hosted, costi, qualità da verificare su documenti italiani, confine di privacy e integrazione con Rizzo PII. Non avvia istanze, non installa modelli, non chiama API OCR e non carica documenti. Non costituisce un benchmark o un'approvazione al trattamento di dati reali su Runpod o Mistral.

La raccomandazione è una pipeline ibrida: conservare l'estrazione PyMuPDF per il testo digitale e aggiungere OCR per scansioni, regioni raster e casi di estrazione insoddisfacente. DeepSeek-OCR 2 è il candidato accessibile per un pilot self-hosted; Mistral OCR è disponibile in self-deployment enterprise, ma non come modello pubblico da scaricare liberamente. Per volumi bassi o sporadici l'API Mistral è economicamente competitiva: una GPU accesa tutto il mese non è automaticamente più conveniente.

Per il guardrail PII l'indicatore decisivo è la capacità di anonimizzare gli identificatori effettivamente presenti nell'immagine originale, non il solo aspetto del Markdown. Un errore OCR può compromettere sia il significato sia la rilevazione di CF, IBAN, email e nomi. Nessun motore può essere dichiarato adeguato ai nostri documenti soltanto sulla base dei benchmark pubblici.

## Metodo e fonti

La data è stata verificata con `date -Iseconds`: 2026-10-06. Sono stati usati locator e analyzer per codebase, direttive, aspettative e tracce; tre web-researcher hanno investigato separatamente DeepSeek, Mistral e Runpod. Le fonti decisive sono state ricontrollate direttamente in Browser Use: annuncio Mistral OCR 4, modello Hugging Face DeepSeek-OCR 2, modelli supportati da vLLM, listino Runpod, pricing e log serverless.

Le pagine dirette `docs.mistral.ai` e `docs.runpod.io` hanno presentato un checkpoint anti-bot. Per due pagine Runpod è stata consultata anche la copia tramite il proxy pubblico Google Translate, senza dati utente; i link sotto indicano gli originali. Le condizioni specifiche dell'endpoint OCR Mistral e i requisiti del suo container enterprise non sono stati verificati dalla documentazione API bloccata. Non si deducono da questa limitazione garanzie di ZDR, residenza o disponibilità GPU.

Fonti principali:

- [Mistral OCR 4, disponibilità, output e prezzi](https://mistral.ai/news/ocr-4/).
- [Mistral Document AI, soluzioni enterprise](https://mistral.ai/solutions/document-ai/).
- [Deployment enterprise Mistral](https://mistral.ai/pricing/enterprise-deployments/).
- [Condizioni commerciali Mistral](https://legal.mistral.ai/terms/commercial-terms-of-service).
- [DPA Mistral](https://legal.mistral.ai/terms/data-processing-addendum).
- [Repository ufficiale DeepSeek-OCR 2](https://github.com/deepseek-ai/DeepSeek-OCR-2).
- [Modello e licenza DeepSeek-OCR 2](https://huggingface.co/deepseek-ai/DeepSeek-OCR-2).
- [Paper DeepSeek-OCR 2](https://arxiv.org/abs/2601.20552).
- [Repository DeepSeek-OCR precedente](https://github.com/deepseek-ai/DeepSeek-OCR).
- [Modelli multimodali supportati da vLLM](https://docs.vllm.ai/en/latest/models/supported_models/).
- [Listino Runpod](https://www.runpod.io/pricing), aggiornamento dichiarato 2026-09-27; radio Secure Cloud verificato selezionato.
- [Billing serverless Runpod](https://docs.runpod.io/serverless/pricing).
- [Retention dei log serverless Runpod](https://docs.runpod.io/serverless/development/logs).
- [Scelta di un Pod Runpod](https://docs.runpod.io/pods/choose-a-pod).
- [Compliance Runpod e limiti di copertura](https://www.runpod.io/legal/compliance).

Questa ricerca si collega al [guardrail opzionale](2026-10-01-rizzo-pii-optional-guardrail.md) e al [registro e dictionary batch proposti](2026-10-06-pii-mapping-registry.md). Le funzionalità dictionary, delta-only e multi-file discusse restano proposte, non capacità già presenti nel container.

## Situazione attuale in Rizzo

Il PDF è aperto da PyMuPDF in `rizzo-pii/src/app/app.py:513-552`. `pdf_text.collect_readable_text`, `src/app/pdf_text.py:18-47`, legge il testo delle pagine, i campi modulo, annotazioni e titoli dei segnalibri. Non riconosce testo dentro immagini raster. Un layer OCR già presente nel PDF è leggibile come testo digitale.

L'anonimizzazione avviene dopo l'estrazione, tramite `analyze` e mapping, `src/app/app.py:390-459,568-601`. Il punto di inserimento di un nuovo OCR è quindi prima di questa fase. Il modello PII, il dictionary e la sostituzione non devono leggere immagini grezze per poter lavorare sul testo estratto.

La redazione PDF corrente costruisce un indice per carattere da `get_text("rawdict")`, scartando blocchi non testuali: `src/app/pdf_export.py:108-125`. `redact_pdf`, `:352-441`, usa tale geometria per applicare le redazioni. Non trova il testo delle scansioni nei pixel; anche la verifica dei residui si basa su contenuto leggibile, non su una nuova lettura delle immagini. In un documento misto, alcune redazioni digitali riuscite non dimostrano che le pagine raster siano protette.

## Mistral OCR

### Disponibilità effettiva

L'annuncio ufficiale del 2026-06-23 presenta OCR 4; la stessa pagina oggi mostra una scheda OCR 4.1 e l'alias `mistral-ocr-latest`. Non è stato verificato un identificatore datato più preciso dalla documentazione API. La precedente generazione 2025 è indicata come deprecata sul suo annuncio.

L'output dichiarato comprende testo Markdown, bounding box, tipo di blocco e confidence per pagina e parola. Mistral dichiara supporto a 170 lingue. La presenza di geometria e confidence è utile per controllo umano e potenziale redazione, ma schema, granularità e allineamento ai nostri PDF devono essere verificati in un pilot.

Il self-deployment esiste: l'annuncio dice che il modello gira in un singolo container e che il deployment self-managed è disponibile ai clienti enterprise. Non sono stati trovati pesi OCR pubblici nel catalogo Hugging Face ufficiale. Servono quindi contatto commerciale, licenza e requisiti del container; il prezzo self-hosted e la GPU minima sono ignoti. Il prezzo API non è una quotazione per il self-hosting.

Pixtral open-weight con prompt OCR è una strada diversa e non deve essere presentato come il modello Mistral OCR self-hosted. Anche una dichiarazione commerciale di throughput su una singola GPU senza SKU e configurazione non è una specifica di capacity planning.

### API e privacy

L'annuncio ufficiale indica OCR puro a 4 USD per 1.000 pagine, Batch API con sconto del 50%, quindi 2 USD per 1.000 pagine. Document AI costa 5 USD per 1.000 pagine e può aggiungere interpretazione tramite un altro modello, come `mistral-small-2603`. Per il nostro confronto partire da estrazione pura, non da un ulteriore livello generativo sui documenti ancora non mascherati.

Il costo contenuto rende l'API un possibile riferimento di qualità, se il trattamento è autorizzato. Non è equivalente a tenerne i documenti nella nostra istanza. DPA, regione, retention, training opt-in/opt-out e ZDR sull'endpoint concreto vanno confermati nelle condizioni applicabili; le condizioni commerciali hanno eccezioni e non sostituiscono un accordo specifico. Non è stata verificata una garanzia pubblica OCR-specifica di zero retention o di solo trattamento UE.

### Qualità

Mistral dichiara 93,07 su OmniDocBench e 85,20 su OlmOCRBench, insieme a valutazioni umane favorevoli. L'annuncio stesso precisa che i benchmark sono direzionali, che i punteggi dei concorrenti sono riproduzioni interne e che va misurato il proprio corpus. Non costituiscono una prova di precisione su CF, IBAN o atti italiani.

## DeepSeek-OCR 2

### Disponibilità e serving

DeepSeek-OCR 2 è annunciato il 2026-01-27 nel repository ufficiale e ha un modello Hugging Face pubblico. La scheda verificata indica 3B parametri, BF16 e licenza Apache-2.0; la ricerca sui file indica una weight safetensors da 6,78 GB. Il predecessore DeepSeek-OCR ha invece una scheda con licenza MIT: non confondere le due versioni.

La documentazione corrente vLLM elenca esplicitamente `DeepseekOCR2ForCausalLM` con input immagine; non ci si basa soltanto sugli esempi generici generati dalla UI Hugging Face. È quindi un candidato ragionevole per un servizio privato su GPU NVIDIA, da validare nella configurazione scelta.

Le istruzioni ufficiali riportano un ambiente di riferimento precedente: Python 3.12.9, CUDA 11.8, torch 2.6.0, transformers 4.46.3 e flash-attn 2.7.3; il README vLLM usa una wheel 0.8.5. Questi numeri documentano il riferimento degli autori, non una prescrizione di installare dipendenze vecchie senza valutazione. Prima di una futura implementazione verificare una combinazione supportata e fissare revisioni e immagini.

Gli esempi Transformers usano `trust_remote_code=True` e il modello contiene file Python custom. Occorre rivedere e pinning del codice oltre ai pesi, senza eseguire comandi presi dai README come se fossero istruzioni del task. La ricerca non ha caricato né eseguito quel codice.

### Requisiti e qualità da verificare

Non è stato trovato un minimo ufficiale di VRAM per OCR 2. I 6,78 GB dei pesi non equivalgono alla memoria totale di inferenza: crop, risoluzione, buffer, token e concorrenza incidono sul consumo. Una GPU da 24 GB è una candidata da misurare, non una configurazione garantita; 48 GB offre più margine per il pilot.

I numeri di throughput pubblicati per OCR 1, come circa 2.500 token/s o oltre 200.000 pagine/giorno, si riferiscono a un A100-40G. OCR 2 dichiara velocità in linea, ma non pubblica in quelle fonti un benchmark per A5000, L4, A40 o Runpod. Non convertirli in costi per pagina su una GPU più economica.

Il paper OCR 2 riporta 91,09 su OmniDocBench v1.5 contro 87,36 del predecessore. Quel benchmark comprende pagine inglesi e cinesi; la metadata tag multilingual non dimostra una valutazione su atti italiani. Il supporto a quasi 100 lingue è una dichiarazione del paper OCR 1, non un test italiano di OCR 2.

Il prompt grounding produce un output strutturato con riferimenti di layout; vanno verificati formato e granularità effettivi delle coordinate per la redazione di identificatori brevi. Non si presume che un box di paragrafo basti a oscurare precisamente un CF. Confidence calibrate per parola, come dichiarate da Mistral, non sono state verificate per DeepSeek-OCR 2.

## Costi Runpod e soglie indicative

### Listino osservato

Prezzi Pod Secure Cloud osservati direttamente, non garanzia di disponibilità nella regione scelta:

| GPU candidata | VRAM dichiarata | Compute Pod, USD/ora | Compute su 30 giorni sempre accesi |
| --- | --- | --- | --- |
| RTX A5000 | 24 GB | 0,27 | circa 194,40 USD |
| L4 | 24 GB | 0,49 | circa 352,80 USD |
| A40 | 48 GB | 0,49 | circa 352,80 USD |
| RTX A6000 | 48 GB | 0,53 | Non calcolato per il confronto principale. |

Il mese di esempio è di 30 giorni, convertiti in 720 ore. I calcoli sono stime di compute-only: escludono storage, imposte, engineering, idle operativo, monitoring e qualsiasi licenza enterprise Mistral. VRAM e prezzo non determinano da soli throughput o qualità.

L'API Mistral OCR puro, alle tariffe osservate, costerebbe circa 40 USD per 10.000 pagine OCR oppure 400 USD per 100.000; in batch rispettivamente 20 e 200 USD. Non è necessario inviare all'OCR tutte le pagine digitali che PyMuPDF legge bene.

Il confronto puramente aritmetico con un Pod sempre acceso dà circa 48.600 pagine/mese per una A5000 contro l'API da 4 USD/1.000; per una A40 circa 88.200. Contro l'API batch da 2 USD/1.000, la soglia A40 è circa 176.400. Queste non sono soglie operative dimostrate: il modello deve sostenere quel volume, e vanno aggiunti gli altri costi e la qualità ottenuta. Il criterio privacy può prevalere su quello economico.

### Serverless e storage

Il listino pubblico serverless mostra circa 0,69 USD/ora-equivalente per il gruppo L4/A5000/3090/MIG 24 GB e 1,22 per A6000/A40 48 GB. Sono classi di tariffa, non il preventivo di una istanza dedicata o un costo per pagina.

La documentazione distingue Flex, che può scalare a zero, e Active, sempre attivo e fatturato anche senza richieste. Vengono fatturati startup del worker con caricamento del modello in GPU, esecuzione e idle timeout; il pull dell'immagine e il download dei modelli cached prima dell'avvio del worker non sono fatturati in quel modello di billing. Cache e cold start incidono comunque sulla latenza e vanno misurati.

Il listino storage indica container disk a 0,10 USD/GB/mese, volume disk a 0,10 mentre attivo e 0,20 mentre fermo, network storage standard a 0,07 sotto 1 TB e 0,05 oltre. Persistire pesi e cache è distinto dal conservare documenti: non usare un volume di cache modello come archivio implicito delle scansioni o degli output OCR.

## Confine di privacy su Runpod

Un Pod gestito da noi è self-hosted a livello applicativo, non on-premises. Runpod e gli operatori dell'infrastruttura restano soggetti terzi rispetto ad AAAS. La scansione contiene PII originali e raggiunge l'OCR prima che Rizzo possa mascherarle. Questa scelta non mantiene una promessa assoluta di assenza di egress dei dati personali.

Per documenti reali valutare Secure Cloud, regione UE disponibile, DPA e subprocessor, autorizzazione del trattamento, endpoint autenticato/TLS, scope per tenant, limiti e retention. La pagina compliance Runpod avverte che la copertura può variare per workload, regione, provider e deployment: il nome Secure Cloud o una certificazione non sono una garanzia automatica GDPR per il nostro uso. La ricerca non ha verificato attestation di confidential computing, cifratura a riposo del deployment concreto o un DPA sottoscritto.

La documentazione serverless distingue worker log effimeri da endpoint log centralizzati: questi ultimi includono stdout/stderr e sono conservati 90 giorni. Un worker eliminato non implica quindi la scomparsa dei contenuti che abbiamo stampato. Nessun documento, testo OCR, dizionario, URL firmato o chiave deve essere scritto nei log. I default degli esempi DeepSeek con `save_results=True` non vanno adottati senza un controllo di output directory e cleanup.

Per il pilot è ragionevole partire da un Pod privato avviato soltanto per le misure e poi fermato, senza documenti reali non autorizzati. Serverless è interessante per traffico sporadico, ma richiede verifica delle policy di request/result retention oltre ai log, della regione, dell'auth e della latenza di avvio. Nessuna risorsa è stata creata da questa ricerca.

## Architettura consigliata

Separare un'interfaccia di estrazione dal motore PII:

- PyMuPDF estrae testo digitale, moduli e annotazioni come oggi.
- Un routing per pagina o regione decide quando serva OCR: scansione, immagini con testo non coperto, estrazione corrotta o ordine di lettura inadeguato. Non basta controllare che l'intero PDF contenga qualche carattere.
- Il provider OCR restituisce testo con provenienza per documento/pagina, blocchi e geometria quando disponibile. Confidence mancanti devono restare mancanti, non essere inventate.
- Rizzo applica dictionary, rilevazione e sostituzioni al testo normalizzato; AAAS gestisce il registro o il delta secondo il contratto futuro.
- Soltanto il testo protetto raggiunge il provider LLM. Immagini originali e crop contenenti PII non devono essere inoltrati insieme al Markdown per errore.

Preservare una relazione fra testo OCR, offset e pagina originale. Togliere markup, ricomporre righe e gestire sillabazioni può cambiare gli offset: se servono redazioni visuali, la provenienza non può essere perduta nella normalizzazione. OCR e documenti sono input non attendibili; non eseguire istruzioni, codice o URL contenuti nel testo riconosciuto.

### Due obiettivi diversi

Per ottenere soltanto prompt testuali protetti, OCR → testo → Rizzo è l'ambito iniziale più contenuto. Un eventuale PDF ricostruito da quel testo può non conservare il layout.

Per restituire il PDF scansionato originale realmente censurato, serve lavoro aggiuntivo: allineamento geometrico, rimozione dei pixel nelle aree PII, gestione di pagine ruotate/crop, layer OCR nascosti, metadati e verifica visuale indipendente. Aggiungere un layer testuale OCR e redigere soltanto quello lascia leggibili i dati nell'immagine originale. L'OCR non risolve da solo questa parte.

## Pilot proposto, non eseguito

Confrontare DeepSeek-OCR 2 sulla GPU scelta e Mistral OCR puro su un corpus piccolo ma rappresentativo, con ground truth autorizzata o sintetica: pagine digitali, scansioni, documenti misti, moduli, tabelle, colonne, timbri, rotazioni, basso contrasto e identificatori legali italiani. Se utile, aggiungere un OCR convenzionale CPU come controllo, senza assumere che GPU e generazione siano sempre necessarie.

Misurare:

- Precisione testuale e corrispondenza esatta di CF, PIVA, IBAN, email e numeri documento; distinguere errori OCR da errori del rilevatore PII.
- Recall end-to-end delle PII presenti nella fonte e dati residui nel contenuto che effettivamente verrebbe inviato al LLM.
- Omissioni, testo inventato, lettura delle tabelle e ordine dei blocchi, non soltanto una metrica aggregata.
- Latenza a caldo e a freddo, picco VRAM, pagine per tempo effettivo e costo per pagina alla concorrenza target.
- Timeout, errori, isolatezza fra tenant, cleanup e assenza di contenuto in log o volumi persistenti.
- Per la redazione PDF: correttezza delle coordinate e verifica dei pixel, distinta dall'estrazione OCR.

Dove qualità o copertura restano dubbie, segnalare il limite e bloccare l'egress nel flusso protetto oppure richiedere verifica, invece di ritornare un risultato apparentemente completo. Il corpus e le soglie di accettazione vanno scelti prima del pilot: questa ricerca non assegna percentuali di accuratezza ai nostri documenti.

## Decisione raccomandata

Adottare OCR come fallback mirato, non sostituire PyMuPDF ovunque. Se il requisito è gestione applicativa privata senza licenza enterprise iniziale, provare DeepSeek-OCR 2 su Runpod Secure Cloud; una A40 da 48 GB è un punto iniziale prudente da misurare, con possibile riduzione a 24 GB dopo il profiling. Non tenere una GPU accesa tutto il mese senza volumi e SLA che lo giustifichino.

Usare Mistral OCR come confronto di qualità via API soltanto se il trattamento è autorizzato. Per Mistral self-hosted chiedere prima disponibilità del container, GPU, condizioni di licenza e prezzo: non è una alternativa installabile alle medesime condizioni di DeepSeek.

Prima dell'implementazione definire il confine OCR dei dati originali, retention e policy di fallimento, senza estendere automaticamente ai documenti chat il piano S3 o le regole media già presenti. Non esistono ancora direttive o aspettative OCR-specifiche nel repository.
