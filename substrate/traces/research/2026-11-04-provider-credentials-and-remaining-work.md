---
document_type: mycelium-research
status: completed
created_at: 2026-11-04
source_commit: 6f61fe03b4b547034cdea4768a99db3623baa289
runtime_verified_at: 2026-11-04
---

# Credenziali dei provider e attività ancora mancanti

## Ambito e sintesi

Questo documento indica dove preparare le credenziali, distingue le conversioni wiki dagli allegati chat e raccoglie le attività ancora necessarie. È una verifica documentale con controlli in sola lettura della demo: non modifica configurazioni, non attiva funzionalità e non esegue chiamate a pagamento.

Le tariffe dei provider discussi sono già implementate. OpenRouter usa la mediana storica, oppure 1 EUR senza storico, per la prenotazione e il costo restituito dal provider per il consuntivo. Exa ha tariffazione e chiave collegate alla demo. Sprites ha il calcolo provvisorio concordato e il token ora collegato al gateway. La chiave Mistral è ora collegata ai tre processi PHP della demo. Mistral OCR ed ElevenLabs hanno le tariffe, ma non la configurazione operativa completa.

**Preparare una chiave, collegarla al servizio e abilitare una funzione sono tre operazioni distinte.** La demo non legge automaticamente il `.env` del checkout.

## Dove inserire le chiavi

Usare il `.env` già esistente nella radice del repository:

```text
/home/lorenzo/Documents/github-digitalygo/1-1-5-envai-aaas/.env
```

Il file risulta escluso da Git e ha permessi `0600`. Aggiungere o aggiornare soltanto le voci necessarie, senza sostituire il file e senza cancellare credenziali già presenti. Non creare copie nei sottoprogetti PHP o Go e non inserire valori in `.env.example`.

Questo è il contenuto da preparare, sostituendo i segnaposto con i valori reali:

```dotenv
SPRITES_TOKEN="<token Sprites>"
MISTRAL_API_KEY="<chiave API Mistral>"
ELEVENLABS_API_KEY="<chiave API ElevenLabs>"
WIKI_ELEVENLABS_WEBHOOK_SECRET="<segreto di firma del webhook ElevenLabs>"
```

| Variabile | A cosa serve | Servizio che deve riceverla |
| --- | --- | --- |
| `SPRITES_TOKEN` | Autorizza l'esecuzione su Sprites | Gateway Go |
| `MISTRAL_API_KEY` | Autorizza Mistral OCR | Control plane e processi Laravel di conversione |
| `ELEVENLABS_API_KEY` | Autorizza Scribe v2 | Control plane e processi Laravel di conversione |
| `WIKI_ELEVENLABS_WEBHOOK_SECRET` | Verifica la firma delle trascrizioni ricevute | Control plane Laravel |

Il segreto del webhook ElevenLabs **non è la chiave API**. Se il webhook non è ancora stato registrato, questa voce si completa dopo la sua configurazione; non usare la chiave API al suo posto.

La chiave Mistral esiste già nel file privato `/home/lorenzo/Documents/.secrets/mistral-key`: si può riutilizzare, senza generarne un'altra. Exa è già collegato; il suo nome canonico è `EXA_API_KEY`, ma non occorre cambiarlo per sbloccare gli altri provider. Non rigenerare chiavi OpenRouter, segreti di fatturazione, credenziali database o token interni per questa attività.

Non incollare segreti in chat, documenti, comandi con valori inline o output diagnostici.

### Come creare il segreto webhook ElevenLabs

Il segreto viene restituito da ElevenLabs quando si crea un webhook HMAC: non è una password da inventare e non coincide con la chiave API.

Secondo la documentazione ufficiale verificata il 4 novembre 2026:

1. Nel pannello ElevenLabs aprire `Developers` > `Webhooks` > `Create webhook`.
2. Assegnare un nome riconoscibile, per esempio `Envai trascrizioni`.
3. Impostare il callback sul dominio HTTPS pubblico effettivo dell'applicazione, con percorso `/api/v1/wiki/providers/elevenlabs/callback`.
4. Scegliere `HMAC` come metodo di autenticazione. Il nostro verificatore non implementa l'alternativa OAuth offerta dalla piattaforma.
5. Selezionare l'evento `Transcription completed`.
6. Salvare il webhook e conservare il segreto restituito come `WIKI_ELEVENLABS_WEBHOOK_SECRET` nel `.env` radice. Annotare anche l'ID del webhook, da configurare successivamente come `WIKI_ELEVENLABS_WEBHOOK_ID` nel profilo runtime, non nel file dei segreti.

L'API ufficiale di creazione restituisce `webhook_id` e `webhook_secret`. Le fonti consultate non garantiscono che il segreto sia mostrato una sola volta: conservarlo subito è una precauzione, non un'affermazione sul comportamento dell'interfaccia.

**Prerequisito ancora aperto per la demo:** occorre predisporre un callback HTTPS raggiungibile da ElevenLabs. Il suo indirizzo VPN non è adatto. Non usare un dominio segnaposto né esporre l'intera demo o l'admin della posta per completare questo passaggio. Finché il callback non è predisposto, si può preparare la sola `ELEVENLABS_API_KEY` e lasciare da completare la nuova voce del segreto webhook, senza cancellare eventuali valori già esistenti.

Fonti: [guida ElevenLabs alle trascrizioni asincrone](https://elevenlabs.io/docs/eleven-api/guides/how-to/speech-to-text/batch/webhooks) e [API di creazione dei webhook workspace](https://elevenlabs.io/docs/api-reference/webhooks/create). Procedura verificata sulle fonti pubbliche, senza accesso al pannello dell'utente o creazione di webhook.

### Perché questo non attiva subito la demo

Il [Compose standard](../../../compose.yaml) monta il `.env` radice in Laravel e passa esplicitamente `SPRITES_TOKEN` ed `EXA_API_KEY` al gateway. La demo attiva usa invece il wrapper privato:

```text
/home/lorenzo/.cache/envai-demo-billing-20261030/compose
```

Questo wrapper carica file di segreti privati espliciti. I tre processi PHP della demo montano attualmente `/home/lorenzo/.cache/envai-console-demo-20261022/laravel.env.empty`, non il `.env` del repository. Serve quindi un collegamento esplicito delle credenziali ai servizi interessati, preservando tutte le impostazioni esistenti. Il 4 novembre sono stati collegati `SPRITES_TOKEN` e `MISTRAL_API_KEY` tramite il nuovo overlay privato in `/home/lorenzo/.cache/envai-provider-credentials-20261104`. La copia runtime contiene soltanto queste due chiavi; il `.env` radice non viene modificato né riletto automaticamente dai container dopo successive modifiche.

**Non aggiungere le nuove variabili a** `/home/lorenzo/.cache/envai-provider-billing-20261102/runtime/credentials.env`: il controllo attuale di quel file accetta una sola riga `EXA_API_KEY`. Aggiungerne altre farebbe rifiutare il wrapper.

Non modificare neppure il file `laravel.env.empty` o gli snapshot immutabili della demo. Un semplice riavvio, senza correggere il collegamento delle variabili, non risolve l'assenza delle chiavi.

### Impostazioni che non sono segreti

Secondo le [regole di contribuzione](../../../.github/CONTRIBUTING.md), il `.env` contiene soltanto segreti. Questi valori vanno definiti nella configurazione versionata o nelle variabili esplicite del profilo runtime, non aggiunti al file delle chiavi:

- `WIKI_MISTRAL_ACCOUNT_ID` e `WIKI_ELEVENLABS_ACCOUNT_ID`: identificano gli account usati per attribuire consumi e applicare la tariffa corretta; non sono chiavi API.
- `WIKI_ELEVENLABS_WEBHOOK_ID`: identifica il webhook registrato; è distinto dal suo segreto.
- `WIKI_MISTRAL_LIMITS_VERIFIED` e `WIKI_ELEVENLABS_LIMITS_VERIFIED`: dichiarano che limiti e configurazione dell'account sono stati verificati. Non vanno impostati a `true` soltanto per aggirare il controllo.
- `WIKI_ENABLED`, `CHAT_ATTACHMENTS_ENABLED`, URL dei servizi, dischi, soglie e limiti: sono impostazioni operative.

I controlli effettivi sono in [configurazione conversioni](../../../apps/control-plane/config/wiki_conversion.php), [provider Mistral](../../../apps/control-plane/app/Services/Wiki/Conversion/MistralOcrProvider.php) e [provider ElevenLabs](../../../apps/control-plane/app/Services/Wiki/Conversion/ElevenLabsProvider.php).

## Cosa significa il punto 4: wiki, conversioni e allegati

Il precedente riepilogo accorpava funzioni diverse. Abilitare gli allegati chat **non** significa attivare automaticamente Mistral o ElevenLabs.

### Wiki e conversione dei documenti

`WIKI_ENABLED` abilita le API e il flusso wiki del workspace. Per l'upload di una fonte ci sono due modalità:

| Modalità | Comportamento |
| --- | --- |
| `processing=convert`, anche quando il campo è omesso | Crea il lavoro di conversione. PDF/DOCX sono instradati verso Mistral; MP3 e traccia audio di MP4 verso ElevenLabs; MD/TXT/CSV/XLSX usano convertitori locali. |
| `processing=original` | Conserva l'originale senza creare un lavoro di conversione, senza OCR o trascrizione e senza avviare automaticamente un'analisi. |

Una conversione completata porta la fonte in inbox: **non avvia da sola l'indicizzazione wiki o una chat**. L'elaborazione wiki richiede una successiva operazione esplicita. La conversione MP4 tratta l'audio, non analizza i fotogrammi.

Fonti: [upload delle fonti](../../../apps/control-plane/app/Services/Wiki/SourceUploadService.php), [instradamento dei formati](../../../apps/control-plane/app/Services/Wiki/Conversion/SourceFormatInspector.php) e [runner delle conversioni](../../../apps/control-plane/app/Services/Wiki/Conversion/ConversionRunner.php).

### Allegati nelle chat

`CHAT_ATTACHMENTS_ENABLED` abilita il caricamento e l'uso di allegati nelle chat. I nuovi upload conservano e inviano al modello i file originali supportati: **non creano automaticamente conversioni OCR o trascrizioni**.

Il caricamento chat accetta attualmente MD, TXT, CSV, PDF, MP3 e MP4. Il modello scelto deve supportare la modalità di input richiesta. DOCX e XLSX non sono nuovi allegati chat supportati. Restano separati gli eventuali vecchi allegati già convertiti e il loro percorso di retry esplicito.

Una chat di solo testo non dipende dall'abilitazione degli allegati. La preparazione dei messaggi idempotenti usa comunque il proprio collegamento interno, già ripristinato: non va rimosso o cambiato durante l'attivazione dei provider.

Fonti: [servizio degli allegati](../../../apps/control-plane/app/Services/ChatAttachments/AttachmentService.php) e [guida agli allegati chat](../../../docs/guides/chat-attachments.md).

### Stato verificato della demo

Controllo in sola lettura del 4 novembre 2026:

| Voce | Stato |
| --- | --- |
| Fatturazione | Abilitata |
| Chiave Exa nel gateway | Presente |
| Token Sprites nel gateway | Collegato e confrontato in memoria con il valore fornito |
| Chiave Mistral in Laravel | Collegata a control plane, queue e scheduler |
| Account e verifica limiti Mistral in Laravel | Non configurati |
| Chiave, account, webhook e verifica limiti ElevenLabs in Laravel | Non configurati |
| Tariffe OCR e trascrizione | Presenti |
| `WIKI_ENABLED` | `false` |
| `CHAT_ATTACHMENTS_ENABLED` | `false` |

Questi due interruttori non indicano che la fatturazione sia disabilitata. Nel successivo controllo il `.env` dell'utente risulta già impostato a `true` per entrambi: i `false` sopra descrivono il profilo separato della demo, non una scelta dell'utente. Il collegamento delle sole credenziali ha preservato quei vecchi valori senza recepire l'attivazione richiesta. La richiesta successiva autorizza esplicitamente il loro riallineamento e l'attivazione di Mistral; i prerequisiti concreti rilevati sono descritti sotto.

## Attività ancora mancanti

### Credenziali e collegamento runtime

- [x] Preparare i segreti Sprite e Mistral nel `.env` radice, preservando gli altri valori.
- [x] Collegare `SPRITES_TOKEN` al gateway della demo.
- [x] Collegare `MISTRAL_API_KEY` a control plane, queue e scheduler.
- [x] Aggiornare il profilo canonico e i vecchi entrypoint mantenuti, senza perdere configurazione SMTP, preparazione messaggi, billing, mount o immagini già attive.
- [ ] Preparare e collegare `ELEVENLABS_API_KEY`, attualmente assente. Webhook e trascrizione restano rinviati per scelta dell'utente.
- [ ] Configurare account e limiti verificati Mistral prima di dichiarare operativa la conversione.
- [ ] Completare account, webhook ID, segreto e limiti ElevenLabs quando verrà ripresa la sua attivazione.

### Conversioni e infrastruttura

Il controllo operativo successivo ha identificato blocchi concreti, non soltanto verifiche ancora da fare:

- Nel `.env` radice sono vuoti `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_BUCKET` e `AWS_ENDPOINT`. Anche il runtime PHP non li riceve. Il fake filesystem non offre uno storage riutilizzabile per gli originali: il suo endpoint S3 è una configurazione disabilitata su loopback, porta 9. Occorre indicare il bucket privato e le credenziali da usare, senza crearli o inventarli implicitamente.
- Nell'immagine PHP della demo mancano `pdfinfo` e `qpdf`, necessari al percorso PDF, oltre agli strumenti audio per il futuro ElevenLabs.
- L'indirizzo configurato del fake filesystem omette la porta: il probe su `http://ffs` non risponde, mentre `http://ffs:8080/healthz` restituisce 200. Servono anche il collegamento dei token wiki/managed e la verifica delle configurazioni dei modelli.
- Lo schema Laravel non è il blocco attuale: il controllo indipendente riporta zero migrazioni pendenti. Non è stato eseguito alcun comando di migrazione.

- [ ] Configurare lo storage privato e verificarne i permessi di lettura, scrittura, versioni e cancellazione. Mistral deve poter leggere un URL temporaneo HTTPS del documento; non basta un percorso locale o un indirizzo accessibile soltanto dalla VPN.
- [ ] Verificare queue, scheduler, persistenza dei risultati e cleanup. Controllare `ffmpeg`, `ffprobe`, `pdfinfo` e `qpdf` nell'immagine effettivamente usata, non soltanto nell'ambiente di test.
- [ ] Verificare compatibilità e stato dello schema, token dei servizi interni e accesso al fake filesystem prima di abilitare il flusso wiki. Questa ricerca non dichiara questi prerequisiti già pronti né autorizza migrazioni, reset o seed.
- [ ] Registrare e verificare il callback ElevenLabs: `POST /api/v1/wiki/providers/elevenlabs/callback`. Serve un endpoint HTTPS raggiungibile dal provider; il solo indirizzo VPN della demo non è sufficiente. Verificare firma `ElevenLabs-Signature`, correlazione, deduplicazione e gestione dei callback tardivi. Non esporre per questo scopo l'admin ResendBox o altri servizi privati.
- [ ] Abilitare la wiki nei componenti interessati quando i prerequisiti sono verificati. Attivare gli allegati chat separatamente, se richiesti, senza introdurre una conversione nascosta dei nuovi upload.

Il callback è verificato sia nella [route attiva](../../../apps/control-plane/routes/api.php) sia nell'[Action del provider](../../../apps/control-plane/app/Actions/v1/Wiki/ReceiveElevenLabsCallbackAction.php); la [verifica HMAC](../../../apps/control-plane/app/Services/Wiki/Conversion/ElevenLabsWebhook.php) usa un segreto distinto dalla chiave API.

### Blocco aggiuntivo per i DOCX con fatturazione abilitata

La sola chiave Mistral non basta a rendere operativo ogni formato. Nel percorso DOCX, `ConversionRunner::submitOcr` non prepara un PDF e passa `expected_pdf_pages=null`. La tariffa attuale non configura `max_units`; `ConversionQuoteService` richiede invece pagine misurate o un massimo utilizzabile. Il costo preventivo risulta quindi indisponibile, con `billing_quote_unavailable`, prima della chiamata al provider.

- [ ] Definire e verificare un limite di pagine applicabile ai DOCX, oppure un percorso che ne renda misurabile il conteggio prima della prenotazione. Non inserire un massimo arbitrario per aggirare la protezione.
- [ ] Aggiungere una prova del percorso reale DOCX, distinta dai PDF già misurabili e dai test della sola tariffa.

Questa conclusione è una verifica statica del percorso e della configurazione attuale, confermata da un secondo analista; non è una conversione a pagamento eseguita. Fonti: [runner OCR](../../../apps/control-plane/app/Services/Wiki/Conversion/ConversionRunner.php), [prenotazione delle conversioni](../../../apps/control-plane/app/Services/Billing/Internal/Quote/ConversionQuoteService.php) e [tariffa Mistral](../../../apps/control-plane/config/wiki_conversion.php).

### Risposta di costo Mistral e completezza ElevenLabs

La [risposta ufficiale OCR di Mistral](https://docs.mistral.ai/api/endpoint/ocr) espone `usage_info.pages_processed`, `doc_size_bytes` eventualmente nullo e il modello usato. Non restituisce un campo monetario `cost` o `currency`. Il consuntivo viene quindi calcolato dalle pagine effettivamente elaborate e dalla tariffa del modello/account, non dal preventivo. Il listino [OCR 4.1](https://docs.mistral.ai/models/ocr-4-1) distingue OCR standard e annotazioni; le nostre chiamate non richiedono annotazioni.

Un `GET /v1/models` senza inferenza ha confermato HTTP 200 e la disponibilità di `mistral-ocr-4-1` con la chiave installata. Questo verifica autenticazione e catalogo, non una conversione riuscita né il modello risolto di una risposta OCR. Il limite di 1.000 pagine citato da fonti secondarie non viene assunto come massimo verificato per sbloccare la prenotazione DOCX.

**ElevenLabs non ha ancora un flusso completamente allineato al contratto documentato.** La [guida ufficiale Scribe asincrono](https://elevenlabs.io/docs/eleven-api/guides/how-to/speech-to-text/batch/webhooks) documenta `webhook_error` con `request_id`, `error_message` e `webhook_metadata` al livello principale, senza trascrizione. Il decoder attuale accetta soltanto i due tipi di successo previsti e richiede `data`/testo: quel callback di errore viene rifiutato prima della correlazione e non finalizza il tentativo. Un lavoro può quindi rimanere in attesa di recupero; non si può trasformare l'assenza di costo in uno zero o liberare il credito senza prova.

Sono invece implementati firma HMAC, controllo timestamp, correlazione nonce/file/invocazione, deduplicazione, spool durevole e recupero della trascrizione quando il suo ID è noto e la conservazione lato provider è abilitata. Manca una prova reale e il trattamento del callback di errore documentato; rinviare il webhook non rende automaticamente completo questo codice.

- [ ] Implementare e testare il percorso `webhook_error` con la corretta finalizzazione dello stato e costi sconosciuti espliciti prima di attivare ElevenLabs.

### Verifiche dei costi e lavoro successivo

- [ ] Eseguire prove reali a budget esplicito per Exa, Sprites, Mistral ed ElevenLabs, senza reinviare messaggi dei clienti.
- [ ] Verificare prenotazione, consumo effettivo, rilascio, idempotenza e conservazione del credito riservato quando l'esito è sconosciuto.
- [ ] Per OCR e trascrizione, verificare unità riportate, account e modello risolto rispetto alla tariffa applicabile. Una conversione riuscita non deve diventare un costo inventato o automaticamente zero.
- [ ] Per la wiki completa, verificare anche le successive chiamate di riassunto, classificazione e orchestrazione: il costo OCR/trascrizione non rappresenta l'intera elaborazione.
- [ ] Sostituire in seguito Sprites o il suo metodo di misurazione. Il calcolo attuale resta l'eccezione temporanea concordata: tempo trascorso, una CPU e 0,5 GB di RAM presunta, senza storage. Non è il consuntivo restituito da Fly.io.

## Verifica e riferimenti

Sono stati letti sorgenti, configurazioni, wrapper della demo e documenti applicabili. Le chiavi sono state controllate soltanto per presenza o metadati; nessun valore è stato riportato. La configurazione attiva e la route del callback sono state interrogate senza creare upload, invocazioni, prenotazioni, utenti o chiavi. Due analisi indipendenti hanno verificato il collegamento dei segreti e la distinzione fra conversioni, originali e limite DOCX.

La ricerca iniziale e il suo aggiornamento documentale modificano soltanto Markdown. Test applicativi e copertura della documentazione: N/A; controlli statici su struttura, link e whitespace.

Il successivo collegamento operativo autorizzato è registrato nel piano: 41 test sintetici, copertura effettiva dei due helper 82,7% e 86,9%, quality/security PASS e post-verifica indipendente. Sono stati ricreati soltanto i quattro consumatori delle credenziali; gli altri otto servizi e tutte le immagini sono rimasti invariati. Root `.env`, credito, metadati delle chiavi, SMTP e preparazione messaggi sono preservati. Nessuna chiamata ai provider o prova a pagamento è stata eseguita: presenza della chiave non equivale a autenticazione o conversione riuscita.

Riferimenti di continuità:

- [Piano di attivazione dei provider, ancora parziale](../plans/2026-11-02-provider-billing-activation.md).
- [Direttiva su credito e limiti di spesa](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md).
- [Direttiva sulla proprietà e attribuzione per progetto](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md).
- [Aspettative su credito e limiti di spesa](../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md).
