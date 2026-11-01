---
document_type: mycelium-research
status: completed
created_at: 2026-10-29
baseline_commit: 255867eb695cd149d539fbe407b264abae7c1c81
working_branch: feature/user-company-projects
scope: Proposta preliminare per credito aziendale EUR, costo provider effettivo, commissione sulle ricariche, autoricarica Stripe e limiti progetto e API key
---

# Credito aziendale in euro e limiti di spesa

## Ambito

Ricerca e proposta sul modello di credito aziendale, poi consolidate nelle decisioni con l'utente per avviare il piano esecutivo. La proposta storica prevedeva il consumo al costo effettivo dei provider e una commissione sulle ricariche del 5,5% sull'importo nominale di credito (105,50 euro più IVA per 100 euro accreditati), con autoricarica opt-in. La decisione successiva sul prezzo, registrata in fondo al documento, è la parità numerica USD = EUR senza cambio: 0,003 USD diventa 0,003 EUR. Nessun codice, direttiva, aspettativa, contratto, database o servizio è stato modificato durante questa fase. Nessuna chiamata a Stripe o provider e nessuna pubblicazione Git.

Branch aggiornato in fast-forward, HEAD `255867e`. Rimangono esclusi e preservati `.ai-telemetry/` e `apps/execution-plane/coding-load-test`. La ricerca comprende quattro locator, quattro analyzer per dominio, una controverifica indipendente dei pattern e ricerca ufficiale Stripe ancorata al 29 ottobre 2026. Il leader ha letto i rapporti, le fonti normative pertinenti e i punti di codice citati sotto, distinguendo fatti e proposte.

## Requisiti confermati

- Il credito appartiene all'azienda, è denominato in euro e viene consumato dalle esecuzioni.
- La ricarica avviene tramite Stripe.
- Il consumo viene addebitato al costo effettivo del provider, con parità numerica confermata dall'utente: il valore numerico in USD diventa il valore in EUR senza cambio (0,003 USD diventa 0,003 EUR). Nessun margine Envai sul consumo; la remunerazione Envai è il 5,5% dell'importo nominale della ricarica. L'esempio chiarito è 100 euro di credito accreditato e 105,50 euro più IVA da pagare: la quota viene separata dal versamento totale e non riduce i 100 euro nominali richiesti. Quota e IVA non sono credito spendibile.
- L'autoricarica è facoltativa, attivabile e disattivabile a scelta dell'utente. Nessun addebito automatico senza abilitazione e consenso espliciti.
- Ogni autoricarica ha importo scelto dall'utente, minimo 10 euro; scatta quando il credito scende strettamente sotto una soglia scelta dall'utente, minimo 5 euro. La soglia uguale al saldo non è ancora superata verso il basso. Non è stato fissato un minimo per le ricariche manuali.
- Si devono poter impostare limiti di spesa per progetto e per API key.
- Ciascun limite può avere un reset temporale configurato oppure essere cumulativo senza reset: un tetto di 10 euro senza reset resta esaurito dopo il consumo previsto, senza rinnovo automatico.
- Il raggiungimento di un limite e l'esaurimento del credito aziendale generano due tipi distinti di evento ATP nella chat interessata. Sono nuovi eventi nella chat esistente, non nuove chat.

Il wallet aziendale non è un plafond periodico: il reset nominato dall'utente riguarda i limiti. Non è necessario chiedere nuovamente questa distinzione né introdurre abbonamenti o rinnovi di credito non richiesti.

## Fatti verificati

### Esiste la rendicontazione, non la gestione del credito

La ricerca del codice applicativo e delle migration non trova Stripe, wallet, top-up o cap monetari. [UsageReport](../../../apps/control-plane/app/Services/Reporting/UsageReport.php) legge osservazioni di costo per invocazione, conta separatamente le completions e legge gli aggregati media; non autorizza una spesa e non mantiene un saldo. Le valute restano separate e i costi mancanti hanno contatori espliciti, non zeri inventati.

[PGRecorder](../../../apps/execution-plane/internal/usage/postgres.go) offre transazioni, validazione di progetto/key, intent prima della chiamata e deduplica dell'osservazione, ma nessuna prenotazione monetaria. [providerCostState](../../../apps/execution-plane/internal/orchestrator/cost_state.go) converte gli importi in float64 per il rollup del turno: quel totale non è una base adeguata per addebitare un wallet. Le osservazioni persistite e [usage.Summary](../../../apps/execution-plane/internal/usage/summary.go) conservano invece importi decimali per valuta.

[DecimalAmount](../../../apps/control-plane/app/Services/Wiki/DecimalAmount.php) normalizza a dodici decimali e somma stringhe positive; non è già un motore completo per saldi, sottrazioni, rimborsi o conversione valutaria. Non risultano preventivi vincolanti e reservation applicate a tutte le chiamate pagate. La disponibilità di informazioni di prezzo nel catalogo non equivale a un upper bound utilizzabile dal runtime.

### Attribution e confini esistenti restano validi

La [direttiva tenancy](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md), nelle sezioni paid work e attribution, impone progetto e key pagatrice immutabili prima della spesa. Il subscriber SSE, il creatore umano o una key usata per Stop non diventano pagatori. Le sessioni umane gestiscono risorse, ma non avviano lavoro pagato.

Il [modello chat](../../../apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-chat-execution-model.md) e l'[aspettativa chat](../../../apps/control-plane/substrate/expectations/orchestration/EXP-one-chat-one-history-many-turns.md) escludono un budget cumulativo della singola conversazione. Il requisito nuovo riguarda azienda, progetto e key, non la somma della storia di una chat. Serve chiarire questa distinzione nella nuova autorità finanziaria, non eliminare il divieto per-chat.

La [direttiva infrastrutturale](../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md) mantiene Laravel come sola autorità dello schema e Go attraverso PgBouncer con grant DML specifici. Redis è volatile: non può diventare l'autorità del saldo o delle prenotazioni. Una perdita dello spool può lasciare un costo ignoto; la futura reservation non deve trasformarsi automaticamente in credito libero.

### Media e nuovi eventi richiedono attenzione specifica

La [direttiva retention media](../../../apps/control-plane/substrate/directives/images/DRC-generation-scoped-media-retention.md) permette dopo il purge soltanto aggregati per progetto, key, giorno UTC, valuta e categoria. Vieta anche un log individuale mascherato da aggregato. Un registro finanziario permanente per ogni generazione, anche senza il suo ID, non è una scorciatoia compatibile. Il [servizio aggregate media](../../../apps/control-plane/app/Services/Media/MediaBillingAggregateService.php) mostra il pattern attuale: contributo sul grafo effimero e aggiornamento differenziale in transazione.

Il [contratto eventi v3](../../../packages/contracts/events.json), nell'unione Event, richiede oggi turn_id non nullo per tutti i tipi noti diversi da ping, inclusi chat.title.updated e chat.cron.wakeup. Il nullable dell'envelope non dimostra da solo che esista un percorso per un rifiuto prima dell'ammissione. In [chat.go](../../../apps/execution-plane/internal/chat/chat.go) appendEventForTurn applica guard del turno attivo e appendEventLocked assegna sequenza e destinatari. Va progettato un evento di chat realmente indipendente dal turno quando l'ammissione viene rifiutata, senza creare un turno o una completion fittizi.

Il buffering e il trace ATP attuali non sono un registro finanziario affidabile: la sequenza è residente e il trace è best-effort. La decisione di spesa deve essere persistita separatamente; notifica, deduplica, replay e comportamento al riavvio richiedono un disegno esplicito. [events-v2.json](../../../packages/contracts/events-v2.json) è congelato e non va modificato.

## Proposta di modello

### Un wallet, due livelli di tetti

Un wallet EUR per azienda mantiene fondi accreditati, addebiti, storni e importi impegnati ma non ancora definitivi. Progetti e key hanno tetti di spesa, non portafogli separati da alimentare. Impostare un tetto non trasferisce fondi dal wallet aziendale.

Ogni nuova spesa deve essere coperta contemporaneamente da credito aziendale disponibile, plafond progetto residuo e plafond della key pagatrice residuo. Le verifiche e la prenotazione avvengono in una sola transazione con ordinamento stabile dei lock; due chat o due repliche non devono prenotare gli stessi euro. Il limite key non sostituisce quello progetto: creare un'altra key non ricrea il credito dell'azienda o il plafond del progetto.

La proposta riserva una copertura massima prima di ogni passo pagato e riconcilia una sola volta il costo effettivo, liberando soltanto l'eccedenza verificata. Vale per orchestratore, subagent, compaction, generazione titolo, tool fatturati, Sprite, wiki, allegati e media, non soltanto per il POST iniziale della chat. Una semplice stima non garantisce un tetto rigido: operazioni senza tariffa e limite di costo affidabili devono essere rifiutate, rese effettivamente bounded oppure ammesse soltanto sotto una politica di rischio distinta e approvata.

Un timeout o un costo non osservato non equivale a spesa zero. La reservation resta riconciliabile e non si libera solo per un TTL, perdita del client o fine del turno. La recovery non ripete una chiamata pagata per ricostruirne il costo. La fonte monetaria va scelta per categoria senza addebitare insieme l'invocazione e la completion che la riassume.

La proposta è PostgreSQL come autorità unica per questi movimenti e saldi. Va decidere nel disegno esecutivo se l'admission Go usa grant ristretti su nuove tabelle o un servizio interno Laravel autenticato e bound alla provenance. Un secondo archivio monetario o un wallet Redis non è necessario.

### Limiti e periodi

- Un limite non impostato è assente; zero è un tetto esplicito a zero, non un sinonimo di illimitato.
- Senza reset si usa un plafond cumulativo persistente. Va fissata la data di partenza del conteggio, senza addebitare retroattivamente vecchie esecuzioni per caso.
- Con reset si identificano periodo, ancoraggio e timezone, invece di azzerare una colonna con un cron. Periodi persi durante un downtime non producono proroghe o doppi rinnovi.
- Una reservation appartiene al periodo in cui viene autorizzata. Una settlement tardiva aggiorna quel periodo, non il nuovo plafond.
- Il reset non ricarica il wallet aziendale e non cancella la contabilità storica. Riporto del residuo non richiesto: da non introdurre automaticamente.
- Cambiare il tetto non cancella automaticamente il consumato. Cambio calendario, abbassamento sotto consumato/impegnato ed eventuale reset manuale richiedono regole e audit distinti.
- Il reset monetario non è la scadenza della key. La key di test della console resta una credenziale ordinaria di un'ora e non deve aggirare i limiti superiori.

### Ricariche Stripe

Per le ricariche manuali la proposta è Checkout one-off in EUR, non abbonamento. L'autoricarica richiesta successivamente usa un metodo autorizzato per addebiti off-session, non una subscription che rinnova il credito a calendario. Laravel crea l'intento di ricarica legato all'azienda autorizzata e conosce importi attesi, valuta, quota Envai e credito da assegnare prima di chiedere il pagamento. Stripe gestisce i dati della carta; il browser non può dichiarare un pagamento riuscito.

Il webhook verifica firma sul raw body e finestra temporale, registra la ricezione durevolmente e risponde rapidamente; l'elaborazione idempotente conferma il pagamento e accredita una sola volta l'oggetto di pagamento, non una volta per Event ID. Si verificano importo, valuta, account/test-mode e associazione all'intento locale. Eventi duplicati, concorrenti o fuori ordine non duplicano credito. Il redirect success non accredita nulla.

Per un top-up monetario si richiede pagamento effettivamente paid: il generico esempio Stripe payment_status diverso da unpaid può includere no_payment_required, che non giustifica da solo un accredito monetario. I pagamenti asincroni restano pending fino alla conferma. Rimborsi e contestazioni richiedono movimenti compensativi e blocco appropriato se i fondi sono già stati spesi, non cancellazione dello storico. La politica finanziaria su tali casi resta da approvare.

Il saldo contabile Stripe Customer Balance non è il wallet di consumo Envai. L'idempotenza API Stripe aiuta il retry della creazione, ma non sostituisce l'unicità del pagamento accreditato nel database aziendale.

### Costo effettivo e quota sulla ricarica

La scelta sul prezzo al consumo è risolta dalla conferma dell'utente: nessun tariffario Envai con maggiorazione del costo provider e parità numerica USD = EUR, senza tassi di cambio. Il costo originale in valuta del provider resta tracciabile e non viene riscritto come se fosse già in euro. Le altre valute non diventano automaticamente 1:1. Il ricavo Envai è un movimento distinto sulla ricarica, non un supplemento nascosto per invocazione.

La formula della quota è ora confermata al 5,5% del credito nominale richiesto, non una quota fissa. Per 100 euro di credito: quota 5,50 euro, importo prima dell'IVA 105,50 euro. Applicando la stessa formula alla ricarica nominale minima di 10 euro: quota 0,55 euro, importo prima dell'IVA 10,55 euro. I due esempi sono stati verificati con Decimal, senza conversioni float; non richiedono di scegliere una regola per i casi di arrotondamento. Il wallet riceve soltanto l'importo nominale e non l'intero versamento comprensivo di quota e imposta.

L'utente ha indicato IVA in aggiunta al totale dell'esempio; non ha fissato aliquota, regime fiscale o regola di arrotondamento della quota e dell'imposta. Questi aspetti, il trattamento delle commissioni Stripe e la politica di rimborso restano da definire. Ogni ricarica deve congelare versione della politica, importo versato, credito assegnato, quota e imposta; una modifica successiva non riprezza pagamenti già avviati.

### Autoricarica opt-in

Configurazione aziendale proposta: abilitazione, importo almeno 10 euro, soglia almeno 5 euro e riferimento al metodo Stripe autorizzato. La gestione rimane soggetta ai nuovi diritti finanziari da concordare. Attivazione e disattivazione sono azioni esplicite, non effetto dell'apertura della console, di una key nuova o di una normale ricarica manuale.

Stripe richiede consenso documentato per il riutilizzo off-session, con indicazione di quando si addebita, come si determina l'importo e come annullare. SetupIntent/Checkout in setup mode o un flusso di pagamento con setup_future_usage appropriato preparano il metodo; non garantiscono che una futura transazione eviti SCA. Non si conservano numeri di carta o credenziali Stripe nel client.

Proposte di sicurezza da non confondere con nuovi requisiti già approvati:

- Un solo tentativo di autoricarica in corso per azienda, non uno per chat o progetto. Processi e webhook concorrenti riutilizzano il tentativo e la sua chiave di idempotenza; un esito ambiguo viene riconciliato, non ritentato con un altro pagamento.
- La disattivazione invalida il lavoro accodato non ancora autorizzato e impedisce nuove autorizzazioni automatiche. Il punto di transizione submitting deve essere serializzato con il toggle. Un pagamento già inviato a Stripe può completare: spegnere l'opzione non equivale a storno, e un incasso riuscito va comunque accreditato una volta.
- Fallimento, SCA richiesta o pagamento pending non creano credito spendibile. Si avvisa l'utente e si offre il recupero autenticato; non si ripete un addebito in un ciclo indefinito. Non è stata approvata una politica di retry con nuovi tentativi né un nuovo evento ATP specifico per l'autoricarica.
- Il rientro nel sito, un webhook e una variazione del toggle non generano ricariche a catena. Importo e soglia possono rispettare entrambi i minimi ma non riportare il saldo sopra soglia: occorre definire riarmo e gestione di questa configurazione, senza inventare automaticamente un vincolo importo maggiore della soglia o una raffica di addebiti.
- Va precisato se il trigger osserva il saldo effettivo dopo consumi contabilizzati oppure il disponibile al netto delle prenotazioni. Le reservation provvisorie non devono causare addebiti inattesi senza una politica esplicita. Anche abilitazione con saldo già sotto soglia e modifiche di soglia richiedono una regola chiara.
- Un'autoricarica non azzera i consumi dei tetti progetto/key e non reinvia messaggi pagati rimasti in errore. Se nel frattempo il saldo non copre una nuova spesa, il blocco e il relativo evento restano validi finché arrivano fondi confermati.

Questa integrazione non autorizza ora salvataggio di carte, creazione di Customer, SetupIntent o PaymentIntent reali, addebiti, nuovi segreti o modifiche operative della demo.

### Due eventi ATP distinti

Nomi proposti, non ancora contratto approvato:

- billing.limit_reached per un plafond progetto o key raggiunto, con scope, valuta EUR e prossimo reset se previsto.
- billing.credit_exhausted per esaurimento del credito aziendale disponibile.

Occorre distinguere saldo realmente esaurito, fondi temporaneamente impegnati e credito positivo ma insufficiente a coprire il prossimo passo. Lo stesso vale per i tetti. Il tipo o reason non deve mentire sul consumo effettivo; i nomi finali possono essere più ampi, per esempio insufficient_credit.

La chat interessata riceve la notifica, senza creare nuove chat o nuovi turni a pagamento. Un rifiuto prima dell'ammissione richiede un evento con turn_id nullo ammesso esplicitamente dal contratto v3; durante un turno si correla invece al vero turno. Il nuovo evento non sostituisce o duplica il terminale del turno già ammesso. La risposta HTTP propone 402 con un codice distinto dall'errore di autenticazione; non si revoca la key né si ritenta automaticamente il messaggio.

Le key devono poter leggere gli eventi e la storia autorizzata e chiedere Stop anche a credito esaurito. Nessun blocco indiscriminato sul middleware di autenticazione. I payload verso key di un progetto non espongono saldi dettagliati o consumi di altri progetti dell'azienda. Va precisato come notificare le altre chat attive divenute non finanziabili e come deduplicare esaurimenti simultanei senza perdere le cause.

### Ruoli e interfaccia

Proposta: usare i ruoli esistenti, senza inventare un ruolo financial admin. Company admin e super admin possono ricaricare, leggere il wallet aziendale e modificare tetti; gli assegnati vedono il residuo autorizzato del progetto/key ma non possono alzarsi un tetto amministrativo. Questi sono nuovi diritti finanziari da formalizzare, non diritti già impliciti nella gestione chiavi.

La console avrebbe saldo e ricarica a livello aziendale, controllo opt-in dell'autoricarica con soglia/importo/metodo e stato dell'ultimo tentativo, storico movimenti con quota e credito netto distinti, tetti/residui/reset nelle impostazioni progetto e key e gli avvisi nella chat. Le nuove pagine non devono anticipare API mancanti o mostrare valori finti. Il messaggio con esito ambiguo resta conservato senza retry pagato automatico; un top-up o reset non significa reinvio automatico.

## Punti operativi per il piano

| Area | Stato / vincolo |
| --- | --- |
| Arrotondamento, aliquota/regime IVA e trattamento delle commissioni Stripe | Non risolti: costo provider senza margine e quota del 5,5% sono confermati, il resto va fissato nel contratto contabile |
| Trigger e riarmo autoricarica, saldo sotto soglia all'abilitazione e rapporto soglia/importo | I minimi di 5 e 10 euro non impediscono da soli addebiti ripetuti o un saldo ancora sotto soglia |
| Periodi offerti, timezone, ancoraggio e origine del limite cumulativo | Evita reset impliciti, salti e addebiti retroattivi |
| Cosa accade al lavoro già inviato quando si esaurisce la disponibilità | Una chiamata già partita può essere fatturata anche se si interrompe il client |
| Diritti finanziari e visibilità del wallet | Non permettere a un user o a una key di elevare il proprio tetto |
| Rimborso, chargeback, costo ignoto e chiusura azienda | Evita fondi inventati o movimenti storici cancellati |
| Compatibilità del giornale finanziario con la retention media | Un journal permanente per generazione è attualmente vietato |
| Esaurimento simultaneo di wallet e tetti, fondi in hold e destinatari degli avvisi | Due tipi distinti richiedono motivi e priorità deterministici |

Le decisioni su prezzo al consumo e quota sono confermate: costo effettivo provider senza margine, parità numerica USD = EUR e quota Envai del 5,5% sulla ricarica nominale (100 euro accreditati corrispondono a 105,50 euro più IVA da pagare; quota e IVA non diventano credito). Il proprietario del wallet, l'assenza di reset del credito prepagato, l'opt-in dell'autoricarica e i due minimi sono definiti. I dettagli operativi in tabella confluiscono nel piano esecutivo.

## Sequenza di lavoro proposta

1. Concordare le decisioni economiche e scrivere aspettativa e direttiva finanziarie, aggiornando soltanto i confini toccati di tenancy, media e ATP. Nessun cambiamento silenzioso dei principal o della retention.
2. Progettare schema e motore contabile EUR, periodi, reservation, settlement, recovery e permessi. Migration Laravel incrementali e solo schema, con test PostgreSQL concorrenti prima del collegamento a provider reali.
3. Integrare ricariche manuali e autoricariche Stripe in test mode, con consenso off-session, toggle serializzato, inbox durevole, un solo tentativo automatico per azienda e idempotenza di business. Coprire SCA, esiti asincroni/ambigui, doppia consegna, disabilitazione e rimborso; tenere distinti costo provider, quota e credito netto. Eventuali credenziali e configurazioni reali richiedono autorizzazione operativa distinta.
4. Collegare ogni percorso pagato e introdurre i due eventi/errore HTTP nel contratto ATP v3, capabilities, trace sanitizzato, decoder/reducer e scenari consumer. V2 resta invariato. Dimostrare il percorso di rifiuto senza turno fittizio e il comportamento multi-replica.
5. Aggiungere console e verifiche end-to-end: wallet, tetti, reset e avvisi; poi review proporzionate di contabilità e sicurezza, copertura delta e piano di rollout che non assegni o cancelli credito ai dati esistenti.

Prima dell'implementazione serve un piano esecutivo basato sulle scelte approvate. Questa sequenza non ne è l'autorizzazione e non apre un ledger di esecuzione.

## Prove da prevedere

Concorrenza su più chat, key e repliche con fondi scarsi; tetti sovrapposti; zero distinto da assenza di limite; equality della soglia; periodi con timezone/DST e settlement dopo reset; cambio tetto sotto reservation; scope e payer immutabili; doppia consegna Stripe ed eventi fuori ordine; saldo dopo rimborso di fondi già consumati; provider mai invocato dopo un rifiuto; costi ignoti e crash prima/dopo ogni commit; nessun doppio addebito di completions e invocazioni; media purge contro callback e ledger; eventi senza turno e con turno reale, deduplica e reconnect; credito esaurito senza perdita di SSE/read/Stop; nessun retry pagato dopo un top-up; tentativi di ricarica o aumento tetto da principal non autorizzato.

Per l'autoricarica aggiungere validazione dei minimi e confronto strettamente sotto soglia, nessuna attivazione implicita, più chat/worker che attraversano insieme la soglia, disabilitazione prima/durante submitting, pagamento riuscito dopo disabilitazione, metodo che richiede SCA, esito ignoto e crash, importo insufficiente a superare la soglia, quote che cambiano durante il tentativo e assenza di reset dei tetti dopo l'accredito.

Senza un upper bound attendibile della spesa non si può dichiarare un tetto rigido soltanto perché il saldo viene controllato a inizio turno. Anche il numero di turni paralleli rende falsa l'ipotesi di uno sforamento massimo pari a un singolo turno.

## Fonti Stripe

- [Fulfillment Checkout](https://docs.stripe.com/checkout/fulfillment): conferma server-side, più chiamate concorrenti per la stessa Session, pagamenti asincroni; consultata dal ricercatore.
- [Webhook Stripe](https://docs.stripe.com/webhooks): letta anche direttamente dal leader; firma su raw body, replay window, consegna duplicata e ordine non garantito, elaborazione asincrona e HTTPS pubblico.
- [Idempotenza API Stripe](https://docs.stripe.com/api/idempotent_requests): letta direttamente; API v1 può rimuovere una chiave dopo almeno 24 ore, quindi la deduplica finanziaria interna non può dipendere dalla sua durata.
- [Customer balance](https://docs.stripe.com/payments/customer-balance) e [invoice balance](https://docs.stripe.com/billing/customer/balance): strumenti di riconciliazione e fatture, non wallet generale di consumo Envai.
- [Verifica stato PaymentIntent](https://docs.stripe.com/payments/payment-intents/verifying-status): rimborsi e dispute successivi sono riflessi sulla Charge; il PaymentIntent può rimanere succeeded. Nomi eventi e dettagli vanno fissati nella versione API scelta per l'integrazione.
- [Salvare un metodo senza pagamento](https://docs.stripe.com/payments/save-and-reuse) e [pagamenti futuri con Checkout](https://docs.stripe.com/payments/checkout/save-and-reuse): il ricercatore ha verificato consenso documentato per addebiti off-session, determinazione degli importi e tempistiche delle ricariche non programmate, setup del metodo e possibile necessità di nuova autenticazione. Il toggle è responsabilità di Envai, non una funzione Stripe che annulli pagamenti già inviati.

Nessuna versione SDK o Stripe API è stata scelta o aggiunta. Nessun test di pagamento, Stripe CLI, webhook live, login o provider è stato avviato.

## Controverifica e limiti

La controverifica ha confermato l'assenza del motore finanziario e individuato pattern utili in reservation delle quote upload e contribution marker media. Questi sono esempi di concorrenza e deduplica, non una soluzione wallet già presente. Le reservation dei test diagnostici in vecchie tracce non sono credito prodotto.

Sono state respinte come conclusioni: modificare il contratto v2 congelato; considerare un nuovo ruolo finanziario già autorizzato; fare resettare il wallet perché i tetti hanno un reset; accettare uno sforamento di un turno come limite globale; trattare un nullable dell'envelope come prova di emissione pre-turn esistente; creare un nuovo origin_type wallet nel registro delle chiamate solo per comodità. Ricariche e provider usage sono domini distinti e non richiedono quell'estensione per principio.

Le prove sono di lettura e ragionamento, non di esecuzione del sistema finanziario. Per il solo documento: test applicativi e coverage N/A; verifiche pertinenti Markdown, link locali e git diff --check.

## Nota storica: conferma ENVAS-22

L'utente ha confermato `ENVAS-22` in forma numerica: 0,003 USD diventa 0,003 EUR, senza tassi di cambio né margine sul consumo. Le altre valute non diventano automaticamente 1:1 e i costi originali del provider non vengono riscritti. Un precedente paragrafo di questo documento, che descriveva una conversione con tassi ufficiali e un'appendice sui feed di cambio, è stato respinto e rimosso: non rifletteva la decisione dell'utente. I risultati storici della ricerca, la commissione del 5,5% (minimi dell'autoricarica: 10 euro di importo e 5 euro di soglia) e i punti aperti restano quelli sopra. Il piano [credito aziendale e ricariche](../plans/2026-10-30-company-credit-billing.md) è l'autorità esecutiva.
