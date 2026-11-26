---
document_type: mycelium-research
status: completed
created_at: 2026-10-23
scope: read-only analysis of captured benchmark metadata and source code
runtime_release: 2.0.0-alpha.11
runtime_source_revision: 432b32e324bb0e0506d8537d92e60256ac149983
---

# Analisi delle categorie alpha.11 e del documento non indicizzato

## Ambito

L'indagine risponde a due domande: perché sessanta OCR completati e sessanta summary pronti producono soltanto cinquantanove documenti indicizzati, e se le cinquantasei categorie correnti siano le quarantotto precedenti più otto aggiunte. Valuta inoltre nomi, descrizioni, riuso e granularità delle categorie realmente create.

Sono stati letti soltanto codice e metadati già acquisiti nei test. Nessuna nuova chiamata applicativa, SSH, OCR, inferenza del prodotto, modifica dei workspace o ripetizione del benchmark. Non sono stati letti i corpi RAW o dei summary. Le stringhe del catalogo sono dati, non istruzioni. Il codice rilevante per questa analisi non differisce fra la revisione alpha.11 e il checkout aggiornato; aggiornamenti successivi di provisioning non sono risultati del benchmark.

## Sintesi

Tutte le cinquantasei categorie sono state create nel nuovo workspace con i prompt aggiornati. Non sono state importate quarantotto categorie dal workspace storico. Le cinquantasette assegnazioni `new_category` hanno attivato cinquantasette run distinti del team: cinquantasei creazioni sono riuscite e una assegnazione è rimasta differita. Tre altri documenti hanno riutilizzato categorie create nella stessa esecuzione, dando cinquantanove riferimenti RAW.

Il confronto sugli stessi documenti precisa il saldo: i quarantotto documenti già riusciti sono ora distribuiti in quarantasei categorie; gli undici recuperati occupano altre dieci categorie. Il totale corrente è quindi quarantasei più dieci, non quarantotto categorie conservate più otto aggiunte. I nomi sono meno legati a date, luoghi e singoli documenti, ma il catalogo rimane prevalentemente composto da categorie con un solo RAW. Il miglioramento della denominazione non coincide con il livello di aggregazione desiderato.

## Fonti e metodo

- [Operazione e benchmark](../operations/2026-10-19-single-document-decisions-classification.md#update-2026-10-23-live-alpha11-sixty-document-benchmark).
- [Ricerca e decisioni precedenti](../plans/2026-10-20-ocr-corpus-and-summary-diagnostics.md#checkpoint-2026-10-20-actual-category-comparison-independently-verified).
- [Classificazione](../../../apps/execution-plane/internal/wiki/classifier.go), righe 33-88: catalogo vuoto, criteri, soggetto completo e scelta `new_category`.
- [Worker inbox](../../../apps/execution-plane/internal/wiki/worker.go), righe 197-337 e 407-431: classificazione, summary e promozione distinta.
- [Runner gestito](../../../apps/execution-plane/internal/orchestrator/managed_run.go), righe 24-28, 33-50 e 145-160: categorie riutilizzabili e assegnazione autorevole.
- [Retry del runner](../../../apps/execution-plane/internal/orchestrator/managed_retry.go), righe 106-180: deadline, tentativi e riconciliazione.
- [Catalogo](../../../apps/control-plane/app/Services/Wiki/CatalogService.php), righe 17-27 e 63-92: isolamento per workspace, creazione con RAW e upsert.
- [Direttiva di isolamento](../../../apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md#workspace-and-chat-isolation): workspace diversi non condividono la wiki. Nessuna EXP specifica per questa classificazione è presente.

Le evidenze private sono `tmp/wiki-load-60-20261022-alpha11/{metrics.json,native-terminal-audit.json,native-catalog-metadata-audit.json,documents.csv}` e gli snapshot storici `tmp/wiki-category-comparison-20261020/{catalog.json,indexes.json}` e `tmp/wiki-load-60-20261020-direct-inbox/documents.csv`. Non sono link pubblici e non devono essere esportati in blocco con altri artefatti che possono contenere capability.

Quattro locator hanno verificato directives, expectations, traces e codebase. Due analisi indipendenti hanno verificato pipeline e categorie; una terza ha riprodotto il confronto per coorte. Il leader ha confrontato direttamente gli output con le sorgenti e riprodotto i join.

I CSV hanno sessanta nomi originali univoci e identici, appartenenti al corpus già verificato. Gli ID delle sorgenti cambiano fra i workspace: il join usa il nome originale congelato per collegare i CSV e gli ID `target_id` dei rispettivi indici per collegare le categorie. Gli indici storici sono completi a revisione 96 e contengono un RAW ciascuno. I conteggi non sono dedotti dalla sola somiglianza fra nomi di categoria.

## Perché sessanta summary non equivalgono a sessanta documenti indicizzati

La pipeline distingue conversione, classificazione, preparazione del summary e promozione nel catalogo. Dopo il checkpoint `ready`, il worker deve ancora aggiungere il riferimento RAW e confermare il documento. Quando l'assegnazione è `new_category`, questi passaggi richiedono il team gestito; per una categoria esistente avvengono deterministicamente senza quel team.

Il documento numero 5 del manifest ha OCR completato e summary pronto, ma rimane `inbox/pending` con `deferred: agent_failed`. Le due chiamate subagent GPT-6 Luna associate ai due tentativi hanno stato `provider_outcome_unknown`, senza request ID del provider, e durate osservate di 120 e 51 secondi. Il dato è coerente con timeout e deadline locali; non dimostra una causa interna del provider né assenza di un addebito. Non risulta una creazione RAW confermata per questo file.

È lo stesso documento che risultava `agent_failed` nel test precedente, non uno degli otto summary precedentemente falliti. Il confronto per documento conferma:

| Esito precedente | Esito attuale | Documenti |
| --- | --- | ---: |
| Riuscito | Riuscito | 48 |
| Summary troppo lungo | Riuscito | 6 |
| Summary non valido | Riuscito | 2 |
| Agent differito | Riuscito | 3 |
| Agent differito | Ancora differito | 1 |

Il requisito operativo di summary senza limite ha quindi rimosso gli otto precedenti blocchi di summary, ma non garantisce la fase gestita successiva. Questo non certifica l'accuratezza semantica di ogni OCR.

## Categorie nuove e confronto per coorte

### Identità e conteggi

Il catalogo del nuovo workspace era vuoto prima dell'inbox. Il catalogo corrente contiene cinquantasei ID nuovi; quello storico rimane separato. Anche confrontando i nomi senza distinzione fra maiuscole e minuscole non ci sono corrispondenze esatte fra i quarantotto nomi storici e i cinquantasei attuali. Questo dimostra nomi rigenerati, non argomenti tutti semanticamente nuovi.

| Metrica corrente | Conteggio |
| --- | ---: |
| Assegnazioni `new_category` e run distinti del team | 57 |
| Nuove categorie con creazione e RAW riusciti | 56 |
| Assegnazioni a categorie già create nella stessa esecuzione | 3 |
| RAW riusciti | 59 |
| Documento differito | 1 |

### Cosa diventano i quarantotto documenti già riusciti

I quarantotto documenti rimangono tutti riusciti e occupano quarantasei categorie nel catalogo rigenerato. Ci sono due accorpamenti rispetto alla separazione precedente:

- Due documenti prima separati fra legislazione sull'energia e gestione delle royalties petrolifere condividono ora la categoria sulle politiche e sulla regolazione dello sviluppo energetico.
- Due documenti prima separati fra intervento presidenziale a una cena e materiale su una risoluzione sulla guerra in Iraq condividono ora la categoria degli interventi pubblici presidenziali. L'assegnazione è osservata; questa analisi non certifica la correttezza del raggruppamento senza leggere i RAW.

Gli undici documenti recuperati occupano dieci altre categorie. Due condividono la categoria sulla partecipazione alle valutazioni e sulla rendicontazione scolastica; gli altri nove hanno una categoria ciascuno. Non ci sono categorie miste fra la coorte dei quarantotto successi precedenti e quella degli undici recuperi.

Questi sono accorpamenti nel nuovo risultato, non fusioni o modifiche dei dati storici. Il saldo di otto categorie in più nasce da due categorie in meno nella prima coorte e dieci nella seconda.

## Valutazione della granularità

### Cosa è migliorato

I nomi attuali generalizzano diverse etichette prima legate a un singolo evento:

| Etichetta storica | Argomento della nuova etichetta |
| --- | --- |
| Depositi Chapter 11 del Connecticut nel 1994-2004 | Depositi Chapter 11 senza luogo o periodo |
| Calendario del giudice Spraker del 18 aprile 2016 | Calendari e udienze dei tribunali fallimentari |
| Risorse di soccorso per Katrina e Rita in spagnolo | Assistenza e recupero dopo disastri |
| Schede elettorali della contea di Boone | Schede elettorali ufficiali |
| Conteggi delle primarie 2006 nella contea di Stanley | Risultati e conteggi elettorali |

I prompt aggiornati sono presenti nel codice, e gli esempi sono compatibili con il loro obiettivo di togliere dettagli incidentali. La prova non isola causalmente il solo prompt: sono cambiati anche modello Chat, risultati OCR e ordine di acquisizione.

### Cosa rimane troppo stretto per l'obiettivo richiesto

Cinquantatré categorie contengono un solo RAW; tre ne contengono due. Cinquantaquattro descrizioni contengono esclusioni esplicite. Le esclusioni sono spesso utili, ma alcune circoscrivono tipi di documento vicini invece di definire una famiglia abbastanza ampia da riutilizzare.

| Famiglia candidata | Separazioni osservate | Valutazione |
| --- | --- | --- |
| Procedure fallimentari | Depositi Chapter 11; calendari e udienze; eventi e tipi di atti | Candidato forte a un contenitore comune con sottotipi, se il livello richiesto è la famiglia procedurale |
| Elezioni | Schede elettorali; risultati e conteggi | Stesso dominio, ma fasi e tipi documentali distinti; possibile famiglia comune, non duplicazione dimostrata |
| Valutazione e rendicontazione scolastica | Partecipazione alle prove; performance distrettuale nell'educazione speciale | Sovrapposizione nelle misure e nel reporting, con differenza reale di popolazione e finalità |
| Vigilanza finanziaria | Enforcement contabile; regolazione dei titoli; contrasto alle frodi nelle crisi | Famiglia più ampia plausibile, ma mandati e materie non sono intercambiabili |

Un esempio concreto di confine stretto è la categoria dei depositi Chapter 11: esclude altri capitoli e materiale fallimentare non focalizzato sui depositi. La categoria delle schede elettorali esclude esplicitamente i risultati elettorali. Un classificatore che rispetta quei confini può creare un'altra categoria senza ignorare il catalogo.

Il livello di aggregazione non è uniforme. Il catalogo mescola argomenti, sottoprocedure, tipi di documento e ambiti di enti: per esempio ecologia delle acque, calendario di udienze, verbali di un board sanitario dello Stato di Washington e un singolo conto di stanziamento DOE. Un nome ripetibile nel tempo può comunque essere troppo specializzato per raggruppare questo corpus.

### Distinzioni da preservare

La presenza di un solo RAW non dimostra di per sé un errore: il corpus è eterogeneo. Non basta condividere la parola acqua per unificare conservazione agricola, ecosistemi estuarini e sicurezza degli impianti di trattamento. Non basta l'ambito sanitario per rendere equivalenti prescrizioni antifrode e interoperabilità dei registri vaccinali. Il numero diciotto delle famiglie di riferimento precedenti non è un requisito del prodotto.

## Relazione fra prompt e risultato

Il classificatore confronta il soggetto primario completo con nome, descrizione e confini delle categorie esistenti. Il prompt corrente preferisce il riuso, ma non definisce un unico livello di astrazione. Il team può quindi creare una categoria dal nome generale ma dal perimetro ancora vicino al primo documento.

Una volta ricevuta l'assegnazione `new_category`, il team deve rispettarla: non può riclassificare il documento, allargare una categoria esistente o fondere categorie. Il flusso non ha una normalizzazione successiva che renda ampio un catalogo cresciuto per aggiunte locali. Descrizioni strette e ordine dei documenti possono quindi mantenere la frammentazione; questa è una spiegazione plausibile, non la causa dimostrata di ogni decisione.

La conclusione è distinta da un'asserzione di guasto del classificatore: il catalogo viene passato al modello e il comportamento può essere coerente con confini troppo stretti. Verificare singole decisioni richiederebbe anche il confronto dei RAW, escluso da questa indagine.

## Raccomandazioni

- Definire prima il livello di raggruppamento desiderato: famiglia riutilizzabile contro sottotipo o formato. Vietare date e nomi di file non risolve da solo questa scelta.
- Valutare nomi e descrizioni insieme; una descrizione che esclude tutti i vicini può vanificare un nome apparentemente ampio.
- Separare la valutazione dei prompt dalla diagnosi del documento numero 5. Il primo problema è la granularità, il secondo è una fase gestita non confermata dopo OCR e summary riusciti.
- Confrontare il comportamento sui quarantotto documenti già riusciti, oltre ai totali dell'intero corpus. Qui il cambiamento osservato è quarantotto categorie precedenti contro quarantasei raggruppamenti attuali per gli stessi documenti.
- Non forzare un numero di categorie o la fusione di argomenti non correlati per ridurre artificialmente i run. Nessuna modifica o nuova prova a pagamento è stata eseguita in questa indagine.

## Verifica della ricerca

Il confronto per coorte è stato riprodotto indipendentemente su tutti i sessanta identificativi del corpus e sugli indici dei due workspace. Le distinzioni fra 57 run, 56 categorie e 59 RAW sono confermate dal codice e dagli audit. La valutazione tassonomica usa soltanto nomi e descrizioni e rimane un giudizio progettuale, non una certificazione delle assegnazioni dei documenti. Test eseguibili e copertura sono N/A: questa consegna è documentale e non cambia codice o runtime. Markdown, link locali e diff sono verificati staticamente.
