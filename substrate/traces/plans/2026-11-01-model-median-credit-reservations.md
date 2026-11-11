---
document_type: mycelium-plan
plan_id: 2026-11-01-model-median-credit-reservations
status: completed
created_at: 2026-11-01
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-01
last_updated_at: 2026-11-01
---

# Prenotazioni del credito basate sulla mediana dei modelli

## Current execution snapshot

- **Status:** Completed: mediana, fallback e hold distribuita verificati; ricalcolo iniziale eseguito sulla demo senza movimenti finanziari.
- **Baseline identity:** `2026-11-01-model-median-credit-reservations`, versione 1.
- **Execution baseline:** HEAD `255867eb695cd149d539fbe407b264abae7c1c81`, worktree finanziario preesistente su `feature/user-company-projects`, già autorizzato dall'utente. Lo [stato iniziale](../status/2026-11-01-median-credit-reservations-workspace-state.md) distingue il lavoro precedente.
- **Active phase:** Tutte le fasi completate.
- **Last verified checkpoint:** Root Make: 297 Pest, 1999 assertion e Pint su 1314 file; quality fallback B e security A PASS. Cache condivisa della demo riletta dal leader, risorse test rimosse.
- **Last successful checks:** Copertura eseguibile delta 110/123, 89,43%; nove guard test; un solo impegno su 100 tentativi multiprocesso. Dieci servizi demo healthy, nessuna risorsa PostgreSQL test residua.
- **Open blockers:** Nessuno. Le policy tecniche sotto precisano dettagli non specificati senza introdurre prezzi o moltiplicatori nuovi.
- **Required approvals and gates:** Richiesta utente autorizza mediana pura, fallback 1 EUR e superamento della stima al consuntivo. Nessuna modifica di Envai BE, pagamento/provider live, schema, reset, free credit, commit o push. Root Make, test delta e upstream, copertura delta almeno 80% e endpoint almeno 90% se modificati, quality e security read-only sul delta.
- **Next action:** Nessuna implementazione pendente. Le mediane si aggiornano ogni sei ore e al cold start; nessun pagamento, inferenza reale, commit o push è stato eseguito.

## Planner baseline

### Problem statement

L'utente decide di mantenere le prenotazioni distribuite, ma di basarle sul costo mediano osservato di una singola chiamata al modello, con fallback a 1 EUR se non esiste una mediana. Non vuole prenotare l'intera finestra teorica del modello. L'esempio approvato è saldo 1 EUR e stima 0,70 EUR: una richiesta impegna 0,70 EUR, le altre vedono soltanto 0,30 EUR e vengono rifiutate finché la capacità non cambia. Un costo effettivo di 50 EUR va comunque contabilizzato, non limitato alla stima.

### Research and evidence

- Envai BE, soltanto lettura: `app/Console/Commands/ComputeModelMedians.php` raccoglie costi storici per modello, calcola la mediana e conserva una cache per sei ore. `bootstrap/app.php` programma il comando ogni sei ore. Il job `CalculateMessageChatCostAndSaveToUsageTable.php` recupera il costo OpenRouter e applica logiche economiche proprie di quel prodotto, da non trasferire qui.
- Il riferimento usa float, conserva l'intera storia in array PHP e può contenere addebiti conservativi senza costo effettivo. Envai Teams non deve copiare questi dettagli: denaro preciso, una sola osservazione canonica e nessun fallback usato come costo reale.
- `InvocationQuoteService.php` oggi somma l'intero context_length, l'output massimo e il prezzo per richiesta. `InvocationQuote` e il consumer Go tengono distinti importo della prenotazione e limiti tecnici provider: non serve cambiare il protocollo o introdurre un nuovo campo pubblico.
- `SourceBindingValidator` seleziona una sola osservazione per invocazione, con priorità provider_reported, tariff_calculated, altro, poi observed_at e id decrescenti. I nuovi campioni devono essere osservazioni effettive note, non somme di completions e invocations o tentativi non prezzati.
- Le tabelle esistenti contengono requested_model, provider, stato e costi precisi: non è necessaria una migrazione per ottenere mediane aggregate. La cache condivisa database della demo è già disponibile.
- [Ricerca sui rischi senza prenotazioni](../research/2026-10-31-live-billing-without-reservations.md): la nuova decisione non elimina le prenotazioni. Sono conservati ledger, lock e protezione concorrente; si accetta che la previsione sottostimi il costo.
- Quattro locator e due analizzatori coprono direttive, aspettative, tracce e codice. L'indicazione di un analizzatore di fallire se manca una mediana è respinta: contraddice il fallback esplicito di 1 EUR richiesto dall'utente.

### Hypotheses, decisions, and rationale

- Complessità medium+: previsione finanziaria, concorrenza e rischio accettato. Non è lavoro sullo schema. Un writer backend implementa il porting deterministico di mediana standard e cache, senza race di architetture o migrazioni concorrenti. L'algoritmo e i criteri sotto sono fissati prima del writer.
- Ambito delle mediane: chiamate LLM OpenRouter, inclusi orchestrazione, subagent, compaction e titolo che attraversano il client comune. Strumenti, media, Sprites e conversioni non LLM conservano i preventivi attuali. Nessuna nuova tariffa per strumenti non configurati.
- Chiave statistica: requested_model, allineata al modello noto prima della chiamata. Statistica globale aggregata senza contenuti, riferimenti cliente o endpoint di esposizione. La provenienza rimane controllata internamente.
- Campioni: storia effettiva nota delle invocazioni LLM completate o terminate con un costo effettivo disponibile; una sola osservazione canonica per invocazione. Considerare provider_reported, amount non nullo e non negativo, currency USD/EUR. Non sostituire una osservazione canonica ignota o non supportata con un vecchio campione più favorevole. Nessun conteggio di quote, hold, stime, media o tool; nessuna modifica della contabilità storica.
- Mediana standard: per dispari il valore centrale, per pari media dei due centrali. Calcolo con PostgreSQL numeric o primitive decimali esatte, mai percentile_cont double precision o array float. Normalizzazione a dodici decimali; un eventuale mezzo dell'unità minima viene arrotondato verso l'alto. Mediana zero è presente e non significa fallback: usare il minimo tecnico già esistente di 0,000000000001 EUR per la hold, senza addebitarlo al posto del costo zero.
- Cache: un aggregato condiviso, durata sei ore e ricalcolo programmato ogni sei ore, come nel riferimento. Su cache mancante ricalcolare dai costi persistiti, così la prima richiesta può utilizzare la storia disponibile. Errori della query non diventano un costo zero. La cache è una previsione, non l'autorità del saldo. Nessun moltiplicatore 2×, margine, FX o variazione alla quota sulle ricariche.
- Fallback: esattamente 1 EUR per modello senza campioni validi; non è un prezzo al cliente, un minimo di consumo o credito gratuito. I controlli di disponibilità del modello e i limiti provider su token e prezzo restano separati e invariati.
- Prenotazione: wallet, progetto e key nella stessa sezione critica PostgreSQL. Serializzare controllo e impegno, non l'intera inferenza. La validità non dipende da un mutex in memoria o da una sola istanza PHP/Go.
- Consuntivo: registrare il costo effettivo idempotentemente anche sopra la previsione, liberare la hold e aggiornare entrambi i tetti. Il saldo può diventare negativo tecnico e blocca nuove admission. Un costo ignoto resta ignoto e non viene addebitato alla mediana o al fallback.
- Retry: una prenotazione esistente conserva la stima congelata anche se una mediana viene aggiornata o scade la cache. L'aggiornamento statistico non crea una seconda hold e non causa un conflitto spurio sullo stesso intento.
- Compatibilità: mantenere il nome tecnico storico max_amount nel protocollo interno e documentarne la semantica di hold, non di massimo garantito del costo finale LLM. Non cambiare schema ATP, eventi, autenticazione, source binding, endpoint finanziari o autorizzazioni.

### Planned phases

#### Phase 1: baseline e contratto

- **Objective:** Separare il nuovo delta da quello finanziario preesistente e fissare il significato della mediana.
- **Planner predictions:** Copie private e hash dei file interessati; aggiornamenti minimi a DRC, EXP e guida, nessuna modifica a Envai BE.
- **Proposed steps:** Registrare stato, confermare algoritmo e fonte, ricognizione dei profili di test, delegare ownership non sovrapposte.
- **Predicted verification:** Diff di baseline e riferimenti letti; assenza di nuove migrazioni e chiamate pagate.
- **Completion criterion:** Requisiti utente e limiti della statistica espliciti; verifiche isolate disponibili.

#### Phase 2: mediane e ammissione

- **Objective:** Usare mediana o fallback per le hold senza cambiare consuntivo e protezione distribuita.
- **Planner predictions:** Nuovo servizio di mediane, comando e schedule, piccola modifica al preventivo LLM e al replay delle hold esistenti, relativi test.
- **Proposed steps:** Fonte canonica deduplicata, mediana precisa in database, cache condivisa con cold refresh, comando ogni sei ore; integrazione quote; regressioni per costo superiore alla stima e idempotenza.
- **Predicted verification:** Mediane pari/dispari, outlier, zero, assenza dati, scadenza cache, valute, campioni duplicati/canonici, stime escluse, prezzo 0,003; limiti provider invariati; fallback non applicato a strumenti/media; callback ignoti non addebitati come stima.
- **Completion criterion:** Test delta e upstream passati con copertura almeno 80%, nessuna modifica economica fuori richiesta.

#### Phase 3: concorrenza, gate e chiusura

- **Objective:** Provare il caso approvato su PostgreSQL e chiudere con evidenze reali.
- **Planner predictions:** Test multiprocesso privato su uno stesso wallet, 100 tentativi e un solo impegno da 0,70 EUR su saldo 1 EUR senza settlement nel mezzo; test di soglia per progetto/key e costo effettivo 50 EUR; quality e security sul solo nuovo delta.
- **Proposed steps:** Snapshot sorgente e root Make Pest/Pint/copertura; consumer Go se fixture o codice condiviso cambiano; review dei file e compliance; pulizia delle risorse effimere; eventuale ricalcolo aggregato sulla demo solo senza chiamate provider, creazione di saldo o pagamenti.
- **Predicted verification:** PostgreSQL privato e worker separati, prova della hold unica e replay, nessun pagamento reale o credential logging; conservazione del worktree preesistente e del repository BE.
- **Completion criterion:** Gate PASS, copertura documentata, servizi demo preservati, nessun test resource lasciato in esecuzione; piano e operazione aggiornati.

## Execution ledger

### Ledger rules

Il leader aggiorna snapshot e checkpoint append-only, distingue claim e prove proprie, congela baseline e delta per le review ed esclude le trace dai pacchetti di codice. Nessun completamento fondato sui soli report dei writer.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-01T12:35:00+01:00: contratto statistico approvato e fonti verificate

- **Event:** Avvio della variante statistica richiesta dall'utente.
- **Planner prediction:** Il motore esistente può conservare prenotazione atomica e consuntivo senza nuove tabelle.
- **Subagent claims:** Locator e analizzatori trovano la mediana in Envai BE e confermano assenza di mediane in Envai Teams; evidenziano float e moltiplicatori da non copiare.
- **Orchestrator finding:** Letti comando BE, job di costo e schedule, quote e consumer Go. L'importo della hold è separabile dai parametri provider. Il criterio resta mediana pura più fallback 1 EUR, non il doppio e non un costo massimo garantito.
- **Independently verified facts:** ChezMoi, fetch e pull exit 0; HEAD e branch ri-verificati; DRC/EXP completi letti; cache e schema esistenti sufficienti; worktree dirty registrato senza reset o stash.
- **Decision and impact:** Procedere sul branch già approvato, un solo writer backend, nessuna migration né modifica del secondo repository. La policy approvata sostituisce solo la previsione LLM.
- **Next action:** Copie baseline private, implementazione e documentazione delegate, poi prove isolate su PostgreSQL.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-01T13:06:00+01:00: implementazione candidata e correzione delle fixture

- **Event:** Candidata presente, non ancora accettata come verificata.
- **Planner prediction:** Mediana precisa aggregata e replay della hold senza nuove tabelle.
- **Subagent claims:** Backend A aggiunge servizio, comando, schedule, quote e regressioni. Backend B prepara una copia del profilo privato esistente e dichiara otto guard test passati; documentazione aggiornata nei tre file concordati.
- **Orchestrator finding:** Letti query, cache, comando, quote e test multiprocesso. La query usa numeric e una sola osservazione canonica. Il leader richiede di includere outcome_unknown quando il costo canonico è noto, distinto da un costo ignoto. Due fixture nuove usavano stati di osservazione vietati dallo schema: sono corrette senza modificare vincoli o aspettative, usando una nuova osservazione GBP non supportata e tariff_calculated per le stime.
- **Independently verified facts:** Dieci servizi demo healthy; nessun nuovo file Go o schema previsto. Copie originali del writer precedono le sue modifiche. La copia globale di backend B è successiva ad alcune modifiche concorrenti: per il delta usare le copie owned-a e owned-docs, non attribuire quel manifest a una baseline precedente completa.
- **Decision and impact:** Conservare i controlli provider e la protezione del ledger; respingere il claim che i due fallimenti dei nuovi test fossero fuori scope. Il profilo PHP precedente è hardcoded: copiarne soltanto helper/config e sostituire i percorsi, mantenendo intatti i vecchi artefatti. Nessun nuovo framework di verifica.
- **Next action:** Root Make sui sorgenti congelati, nessuna esecuzione di provider o pagamento.

## Plan-variation ledger

### Variation V-001: profilo di test privato copiato con percorsi del task

- **Baseline reference:** Fase 1 e fase 3, riuso dei profili isolati.
- **Discovered evidence:** Il profilo precedente lega H e nome progetto a costanti; cambiarne soltanto variabili Make non isola lo stato Python.
- **Decision:** Copiare gli helper già verificati sotto il nuovo H, cambiare soltanto radice e nome progetto, mantenere donor vendor read-only e root Make. I corpi dei guard restano identici e i vecchi artefatti non vengono sovrascritti.
- **Scope and downstream impact:** Solo tooling privato e nomi di risorse test. Nessun nuovo schema, privilegio, rete pubblica o comportamento dell'applicazione.
- **Approval:** Scelta tecnica interna entro la richiesta; nessuna modifica ai requisiti economici.
- **Resolution:** In verifica prima dell'avvio del PostgreSQL privato.
- **Closure:** Risolta nel checkpoint finale: nove guard test, root Make preflight/Pest/Pint e Clover effettivo passati; corretta soltanto la copia del runner per usare cache PHPUnit nel tmpfs e non il reporter Collision nel vendor read-only. Vecchi helper e artefatti preservati.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-01T14:13:12+01:00: verifiche, gate e ricalcolo iniziale completati

- **Event:** Completamento delle tre fasi e chiusura delle risorse effimere.
- **Planner prediction:** Mediana precisa, conservazione dei parametri provider e hold, una sola admission finanziata nel caso 1 EUR / 0,70 EUR.
- **Subagent claims:** Il writer consegna 14 file di codice/test/config, documentazione in tre file e nove nuovi file di classe/supporto/test/schedule. Il reviewer security A e il quality fallback B restituiscono PASS. L'operatore backend B esegue il solo ricalcolo della cache sulla demo e dichiara identità dei checksum finanziari prima/dopo.
- **Orchestrator finding:** Il leader legge i file, rifiuta i fallimenti di fixture come fuori scope e fa correggere le due fixture. Fa inoltre rendere rigorosa la pubblicazione di refresh esplicito: un errore della cache non può produrre un falso messaggio di pubblicazione riuscita; i cold quote possono usare il risultato DB effettivo senza cache. Il consuntivo e il ledger restano invariati.
- **Independently verified facts:** Eseguiti root Make sul profilo privato del task, PostgreSQL 18 testing esclusivo, preflight e migrazioni incrementali dei soli test: 297 test passati, 1999 assertion, nessuno skip o warning nel run finale. Pint passa su 1314 file. Clover finale `014917bb4cae875f0121387cfc6ae40d9542796c84c0313a8f82524353b459cf`: 110/123 righe eseguibili del nuovo delta coperte (89,43%), comando 100%, servizio mediana 86,21%, preventivo 82,61%, DTO 100%, servizio interno 96%. Nessun endpoint Action/Request/Resource modificato. I test PostgreSQL provano 100 tentativi da due processi, una hold da 0,70 EUR e 99 rifiuti; retry dello stesso intento da due processi con una sola hold; costo reale 50 EUR su saldo 1 EUR con saldo finale -49 EUR e blocco delle nuove admission.
- **Decision and impact:** Accettata la candidata. Il provider del quality primary A termina con errore 502/insufficient_balance prima di un verdetto; fallback sequenziale B, nessuna modifica richiesta o verdict shopping. Pacchetto verificato `review-v1`, manifest `52069dd7ec0538e3819da72bd5d2c32d510b6027ae8cf167f7e0e9b3e6afd64d`, 17 file sorgente/documentazione e otto delta di helper privati. Security A PASS, con advisory non bloccante sul costo dei cold-cache rebuild concorrenti. Prima della chiusura tutti i 17 hash coincidono. Tre piccoli chiarimenti Markdown successivi distinguono i nomi reali reserved_amount/reserved, l'ambito non-LLM e lo stato verificato; nessuna ulteriore modifica eseguibile.
- **Demo evidence:** Comando root Make `billing:compute-model-medians`, exit 0, un modello aggregato pubblicato. Metadati sanitizzati in `/home/lorenzo/.cache/envai-demo-billing-20261030/demo-median-refresh/model-medians-20261101T131158Z.json`: checksum di wallet, ledger, top-up e reservation invariati, dieci ID di container preservati. Il leader rilegge la cache senza invocare refresh: store database, versione 1, un modello, scadenza futura, billing true e Stripe livemode false. Nessun prezzo o dato individuale esposto. Il tunnel Stripe è intatto.
- **Limitations:** Il tentativo di eseguire tutta la suite Pest si interrompe prima della discovery per un file scripts/scenario-testing non montato dal vecchio profilo privato; non è un fallimento del delta e nessun test viene saltato o rimosso per aggirarlo. Tutte le 49 suite/file mappate al delta e upstream sono eseguite. Go, UI e contratti invariati non vengono dichiarati rieseguiti. Nessun test live a pagamento né verifica di fatturazione end-to-end nuova.
- **Cleanup:** Il leader esegue root Make php-down e php-dispose sul progetto esclusivo envai-median-billing-20261101. Zero container, volumi o reti del task rimangono. I dieci servizi persistenti richiesti dall'utente restano healthy.
- **Next action:** Solo normale aggiornamento periodico della statistica. Nessun commit o pubblicazione implicita.

## Closure evidence

### Final outcome

Implementazione completata nella branch autorizzata, senza schema o API nuove. Envai BE consultato e non modificato. Le hold LLM usano la mediana effettiva per requested_model o 1 EUR, senza il moltiplicatore del prodotto di riferimento; cache condivisa inizializzata sulla demo e aggiornata ogni sei ore. Gli importi prenotati già esistenti rimangono congelati. La stima non è un tetto al costo reale.

### Quality and security evidence

- Quality: primary A errore provider 502; fallback B PASS, read-only response-only, sul manifest `52069dd7ec0538e3819da72bd5d2c32d510b6027ae8cf167f7e0e9b3e6afd64d`.
- Security: primary A PASS sul medesimo pacchetto; advisory non bloccante sul rebuild a cache fredda, nessun requisito economico aggiunto.
- Prove indipendenti: `leader-billing-pest-final.log`, `leader-pint-final.log`, Clover e `leader-delta-coverage-final.json` sotto `/home/lorenzo/.cache/envai-median-billing-20261101/php/evidence/`; helper nove test, righe eseguibili modificate coperte al 100% rispetto al donor invariato.
- Il vecchio runner generava falsi summary di copertura perché Pest e Collision tentavano scritture nel vendor read-only. Corretta soltanto la copia privata: cache PHPUnit nel tmpfs, Clover PCOV senza reporter Artisan. Nessun vendor reso scrivibile, guard o test disabilitato.
- Documentazione: controlli statici e link; copertura N/A per gli ultimi chiarimenti puramente Markdown.

### Operation record

Aggiornato il record esistente [credito, limiti e Stripe](../operations/2026-10-30-company-credit-billing.md) con una sezione datata 2026-11-01, mantenendo cronologia e created_at originali.
