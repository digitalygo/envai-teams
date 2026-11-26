---
document_type: mycelium-research
status: completed
created_at: 2026-11-05
source_commit: 5289b692ce0600eba3ba939c0ec477e37b2e4b8a
---

# Pandoc e conteggio delle pagine per OCR

## Ambito

Confronto richiesto dall'utente fra Pandoc e LibreOffice per contare le pagine prima di inviare documenti a Mistral. La domanda riguarda una scelta tecnica, non autorizza l'implementazione del servizio. L'utente ha inoltre rinviato le modifiche ElevenLabs: nessun nuovo retry viene implementato o configurato.

Il checkout e il ramo remoto corrispondono a `5289b69`. Le modifiche preesistenti a piano, operazione e ricerca sui provider restano preservate. Non sono stati modificati codice, configurazioni, credenziali, container o dati; nessuna conversione o chiamata a un provider AI è stata eseguita.

## Risultati verificati

### Pandoc conserva soprattutto la struttura, non l'impaginazione

Il [manuale ufficiale Pandoc](https://pandoc.org/MANUAL.html) descrive una rappresentazione intermedia meno espressiva di diversi formati di ingresso: mantiene elementi strutturali, non necessariamente dettagli come i margini, e può perdere informazioni in elementi complessi, per esempio alcune tabelle. Il supporto DOCX permette quindi conversioni in Markdown, ma non dimostra una conservazione completa del documento o della sua resa visiva.

Nella [discussione sul conteggio delle pagine DOCX](https://github.com/jgm/pandoc/discussions/9535), il manutentore spiega che Pandoc non ricostruisce la paginazione di Word: essa deriva dal rendering. Eventuali informazioni di pagina salvate nel documento non sostituiscono un conteggio affidabile del risultato impaginato.

### Generare un PDF con Pandoc richiede un altro motore

La [sezione ufficiale sulla creazione di PDF](https://pandoc.org/MANUAL.html#creating-a-pdf) indica LaTeX come percorso predefinito e documenta altri motori selezionabili. Pandoc non è da solo un sostituto del motore di impaginazione.

Pandoc con un motore PDF può produrre un file di cui contare le pagine. Quel numero descrive però il nuovo PDF, non garantisce la stessa paginazione del DOCX aperto in Word. Non sono stati eseguiti benchmark: non viene affermato un vantaggio misurato di dimensione, tempo o memoria rispetto a LibreOffice.

### LibreOffice è più adatto al percorso di rendering Office proposto

La [conversione LibreOffice di Gotenberg](https://gotenberg.dev/docs/convert-with-libreoffice/convert-to-pdf) supporta DOCX e segnala l'importanza dei font installati per layout e interruzioni di pagina. Anche questo percorso può differire da Word; non promette identità visiva o numerica con una diversa installazione Office.

Per il problema finanziario conta l'identità fra il PDF misurato e quello inviato a Mistral. Qualunque motore venga scelto, contare un PDF e poi inviare il DOCX originale riapre il problema della diversa impaginazione. L'originale deve restare conservato senza modifiche. La prenotazione usa il conteggio verificato; il consuntivo resta basato sulle unità restituite dal provider e sulla tariffa applicabile.

### Risorse e concorrenza di LibreOffice

Nel seguito l'utente chiede se LibreOffice sia troppo pesante. La proposta precedente riguarda la fedeltà del rendering Office, non una dimostrazione di leggerezza. Nessun benchmark locale è stato eseguito e non sono disponibili misure del consumo dei documenti di questo progetto.

La [configurazione ufficiale Gotenberg](https://gotenberg.dev/docs/configuration) descrive un processo LibreOffice mantenuto fra conversioni e protetto da un lock: una singola istanza non esegue conversioni Office in parallelo. Le richieste si accodano. `LIBREOFFICE_MAX_QUEUE_SIZE` permette di limitare la coda; il valore predefinito zero non impone quel limite. Sono configurabili timeout API, avvio al primo utilizzo, arresto del processo dopo inattività e riavvio dopo un numero di conversioni, predefinito a dieci. Per maggiore capacità si aggiungono istanze, aumentando anche le risorse necessarie.

La [guida di installazione](https://gotenberg.dev/docs/getting-started/installation) indica almeno `512Mi` di memoria e `0.2 CPU` nella sezione Kubernetes, e almeno `1Gi` di memoria per Cloud Run. Sono indicazioni di allocazione per quei contesti, non consumi medi, limiti superiori o prove che documenti grandi e complessi rientrino in tali risorse. La variante `gotenberg/gotenberg:8-libreoffice` include LibreOffice e motori PDF senza Chromium. La riduzione di dimensione dell'immagine indicata nella guida non equivale a una pari riduzione di RAM.

Per contenere il costo operativo, un eventuale servizio dovrebbe essere separato dai worker applicativi, interno, con coda limitata, limiti di CPU/memoria e timeout, e con gestione esplicita dei lavori che superano i limiti. Il percorso Office servirebbe ai DOCX, non al semplice conteggio dei PDF già disponibili. Il PDF preparato andrebbe riutilizzato per conteggio e OCR, senza conversioni ripetute. L'avvio su richiesta e lo spegnimento dopo inattività riducono il lavoro residente al prezzo della latenza di avvio; non equivalgono allo spegnimento automatico dell'intero container o host.

L'estrazione DOCX verso Markdown con Pandoc evita il lavoro di impaginazione. Pandoc seguito da un motore PDF, invece, lo reintroduce. La prima alternativa può eliminare OCR per documenti compatibili, ma richiede una modifica esplicita del flusso e prove di completezza: non è un rimpiazzo trasparente per ogni documento accettato.

## Applicazione al repository

Il [selettore dei formati](../../../apps/control-plane/app/Services/Wiki/Conversion/SourceFormatInspector.php) instrada PDF e DOCX verso Mistral, MD/TXT/CSV/XLSX verso convertitori locali e MP3/MP4 verso la trascrizione audio. Il [contatore PDF](../../../apps/control-plane/app/Services/Wiki/Conversion/PdfPageInspector.php) usa già `pdfinfo`. Questi percorsi sono stati letti direttamente e localizzati anche da un analista indipendente; non sono stati modificati.

La [direttiva sul credito](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md) richiede prenotazioni verificabili per il lavoro OCR e non consente di trasformare costi sconosciuti in zero. La scelta del convertitore non elimina questa regola. Il [blocco DOCX già documentato](2026-11-04-provider-credentials-and-remaining-work.md) rimane aperto finché non esiste un percorso misurabile e verificato.

## Raccomandazione

- Per mantenere OCR sui DOCX e prepararne un PDF misurabile, preferire il percorso LibreOffice/Gotenberg già proposto, verificando font, completezza e isolamento. La ragione è l'obiettivo di rendering Office, non un benchmark prestazionale.
- Per estrarre direttamente contenuto strutturato da DOCX testuali, valutare Pandoc verso Markdown come percorso distinto che può evitare l'OCR. Richiede però prove di completezza sui documenti supportati e una gestione esplicita di scansioni, immagini e strutture non rappresentabili; Pandoc da solo non legge il testo dentro immagini tramite OCR.
- Pandoc con un motore PDF resta un'alternativa tecnicamente possibile se si accetta una diversa impaginazione, ma non risolve il conteggio delle pagine originali né elimina il motore PDF e la verifica della fedeltà.
- ElevenLabs resta invariato su richiesta dell'utente. La lacuna di gestione `webhook_error` è nota e non viene presentata come risolta.

Test applicativi e copertura: N/A, ricerca e documentazione soltanto. Verifica tramite sorgenti, documentazione ufficiale e controlli statici del Markdown; nessuna misura prestazionale o riuscita end-to-end è dichiarata.
