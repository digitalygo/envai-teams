---
document_type: mycelium-plan
plan_id: 2026-10-31-stripe-topup-form-encoding
status: completed
created_at: 2026-10-31
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-31
last_updated_at: 2026-10-31
---

# Correggere la codifica form del client Stripe

## Current execution snapshot

- **Status:** Completed, creazione Checkout confermata anche su Stripe test.
- **Baseline identity:** 2026-10-31-stripe-topup-form-encoding, versione 1, baseline preservata.
- **Execution baseline:** Branch feature/user-company-projects approvata e HEAD 255867e invariati; baseline client conservata nel profilo privato.
- **Active phase:** Nessuna, fasi verificate.
- **Last verified checkpoint:** 2026-10-31T19:09+01:00: creazione Stripe test HTTP 200 e readback GET indipendente del parent, con metadata/importo/metodo e record locale corrispondenti.
- **Last successful checks:** Rerun parent 282 Pest/1915 assertion, Pint 1306, delta dei due builder 2/2 più 2/2 (100%); dry run completo 400/200 e undici rifiuti guard; quality-a e security-a PASS.
- **Open blockers:** Nessuno. La creazione è verificata, non il pagamento o l'accredito via webhook.
- **Required approvals and gates:** Tutti i gate applicabili completati. Consenso alla singola sessione test rispettato: una creata, aperta e unpaid; nessuna carta, conferma o credito.
- **Next action:** L'utente può riprovare il flusso UI, senza cambiare body o configurazioni Stripe.

## Planner baseline

### Problem statement

POST top-ups con credito 100 e policy 2026-10-30 restituisce billing_stripe_error. Laravel Http asForm e Guzzle serializzano true/false come 1/0, mentre Stripe rifiuta tale rappresentazione. Checkout, setup carta e autoricarica condividono il trasporto. I test usano filter_var o dati logici e non intercettano i byte errati.

### Research and evidence

- StripeApi, CompanyStripeCustomer, StoreTopupBillingAction e BillingException letti integralmente. DRC billing impone REST mockabile, versione fissata, idempotenza e privacy; SDK globale escluso.
- Confronto encoder ufficiale Stripe: booleani trasformati in stringhe prima dell'encoding form. Native PHP array_walk_recursive può correggere il solo array locale senza nuove dipendenze o helper generici.
- Evidence read-only del 2026-10-31: GET prices active=1/0 risponde 400 Invalid boolean, active=true/false risponde 200. GET tax/settings risponde 200, active e test mode. Nessun oggetto Stripe creato dalla diagnosi.
- La cattura locale della richiesta corrente mostra automatic_tax[enabled]=1 e tax_id_collection[enabled]=1. Il database contiene due tentativi utente cancellati, nessuna Checkout Session e nessun credito anticipato. La causa storica specifica e request ID del POST non sono recuperabili dal generico errore locale; non inventarli.
- Baseline e prove private: /home/lorenzo/.cache/envai-stripe-topup-error-20261031. Il runner PHP isolato precedente è disponibile ma va aggiornato dopo che il delta sorgente è completo, mai contro la demo.

### Hypotheses, decisions, and rationale

La causa del wire è ora deterministica; non occorre una race. Un solo writer modifica il POST condiviso con una normalizzazione ricorsiva minima dei soli booleani, preservando stringhe, interi, null, liste e chiavi. I GET attuali accettano soltanto path e non hanno query booleane: non ampliare la loro API per una possibilità futura. Non modificare errori pubblici, logging, regole fiscali, margini, idempotenza o retry. Nuovi test devono verificare body form reale, true e false, non il solo array logico o filter_var.

### Planned phases

#### Phase 1: correzione e prova isolata

- **Objective:** Form conformi per Checkout, setup, PaymentIntent e calcolo fiscale.
- **Planner predictions:** StripeApi più test client wire e tre test di flusso esistenti; nessuna migration, contratto, dipendenza o UI.
- **Proposed steps:** Normalizzazione nativa dei booleani prima della serializzazione; regressioni red/green e rafforzamento dei controlli wire esistenti.
- **Predicted verification:** Root Make con PostgreSQL testing isolato, test client e tutti i flussi payments/billing upstream, Clover sul client e delta almeno 80%, Pint.
- **Completion criterion:** Fallimento dimostrato senza correzione e successo con essa; nessuna debolezza, skip o rimozione delle prove.

#### Phase 2: review e disponibilità demo

- **Objective:** Consegna della correzione senza nuove operazioni di pagamento.
- **Planner predictions:** Source bind-mounted read-only con timestamp validation già attiva; possibile disponibilità senza restart. Nessun artifact console nuovo.
- **Proposed steps:** Review quality e focused security sul delta, verifica hash runtime e health/readiness, nessuna ripetizione automatica dei tentativi cancellati; cleanup test.
- **Predicted verification:** Parent ripete test e legge Clover, recensioni sul manifest congelato, confronto container/sorgente e probe wire locale senza rete.
- **Completion criterion:** Gate PASS, code hash verificato e dieci servizi healthy, zero POST live, servizi e CLI preservati, risorse test rimosse.

## Execution ledger

### Ledger rules

Baseline immutabile, checkpoint append-only; claim distinti dalle verifiche del parent. Trace escluse dai pacchetti di code review.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-31: diagnosi confermata

- **Event:** Diagnosi completata senza ripetere il POST dell'utente.
- **Planner prediction:** Verificare la rappresentazione booleana prima di scegliere il fix.
- **Subagent claims:** Backend-a cattura il wire locale e confronta quattro query Stripe GET; nessuna mutation o modifica del repository.
- **Orchestrator finding:** Le cinque risposte GET e il wire sono registrati come metadati allowlisted; il codice conferma la serializzazione numerica e i test troppo permissivi. Formato e versione del body utente non sono la causa individuata.
- **Independently verified facts:** Parent legge evidence.json, StripeApi e tre file test completi. Evidenza privata SHA c7142f1d8d912ba11f6d1ca88e410e07545dc3783d3d17cf4e9d9a05e1269a3b. Nessun log grezzo o segreto acquisito nei report.
- **Decision and impact:** Correzione minima POST condiviso e test sui byte; nessun cambiamento ai requisiti o ampliamento dei GET.
- **Next action:** Implementazione delegata, prove isolate e review.

#### Checkpoint 2026-10-31T17:04+01:00: regressioni wire e suite billing verificate

- **Event:** Fase 1 completata dopo un ciclo di correzione mirato.
- **Planner prediction:** Normalizzazione nativa minima, regressioni sui byte e nessun cambio alle regole finanziarie.
- **Subagent claims:** Backend-a aggiunge sei righe nel solo POST condiviso e rafforza tre test, con un nuovo test wire. Backend-b prepara il runner esistente, preservando 109 file delle precedenti prove e gli snapshot immutabili.
- **Orchestrator finding:** array_walk_recursive opera sulla copia locale e cambia soltanto booleani in stringhe true/false. GET, importi, null, interi, liste, header, idempotenza, timeout ed errori restano invariati. I test ora leggono request->body e parse_str anziché affidarsi a filter_var.
- **Independently verified facts:** Primo run parent: 276 pass e sei fail, cinque per file condivisi mancanti nel runner e uno per un'aspettativa nuova errata sul setup ID della risposta fake. Nessuna failure è stata eliminata o saltata: tre bind read-only specifici aggiunti al solo profilo test con allowlist esatta e due regressioni; il test setup verifica ora il vero ID generato dal receipt, conservando i controlli di metadata, consenso e idempotenza. Secondo run parent completo: 282 pass, 1915 assertion, zero skip; Pint 1306, helper otto pass. Clover PCOV letto dal parent: client 52/60 statement (86.67%), quattro statement nuovi/modificati coperti su quattro (100%). Il warning del cache Pest vendor read-only e il riepilogo Xdebug sono registrati, non nascosti; Clover è valido.
- **Decision and impact:** Manifest 692311800adceac6d41b8d1c7add62945928ae3ad5f5cad738198dc04fbbabf2 comprende cinque file applicativi e tre di verifica privata. Nessuna modifica di API, schema, configurazione produttiva o dipendenze.
- **Next action:** Review del delta e verifica di disponibilità runtime senza operazioni di pagamento.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-31T17:13+01:00: gate e verifica runtime completati

- **Event:** Fase 2 completata senza replay dei tentativi utente.
- **Planner prediction:** Source bind-mounted e OPcache timestamp validation permettono disponibilità senza restart o nuova immagine.
- **Subagent claims:** Quality-a PASS, security-a PASS, entrambi read-only sul manifest. Probe locale backend-a con Http::fake e chiave sintetica soltanto in memoria restituisce booleani wire true/false, senza rete o modifiche della configurazione.
- **Orchestrator finding:** Diff rispetto alla baseline conferma una sola modifica produttiva di sei righe. Nessun raw error, segreto o nuovo log pubblico viene introdotto; le tre nuove mount sono file pubblici precisi, read-only e senza diritti o rete aggiuntivi.
- **Independently verified facts:** Parent legge postfix-local-wire.json e riesegue root Make PHP per hash file e opcache.validate_timestamps=1. Hash client runtime 9326505a1ec3ff8cde26ad187ed32c4e393e3245fc2a77700601d5dc4b4547c5 uguale al sorgente. Gli otto file del manifest restano identici. Dieci servizi healthy e identità invariate; CLI dell'utente ancora attiva. Progetto PostgreSQL test disposto con zero container, network e volume. Nessun POST Stripe reale eseguito dalla diagnosi, test o consegna.
- **Decision and impact:** Correzione già visibile alla demo tramite i bind esistenti. Le due ricariche cancellate restano intatte; non vengono ripetute né accreditate. La validazione Checkout end-to-end resta una successiva azione esplicita dell'utente.
- **Next action:** Chiusura documentale e risposta, nessun lavoro eseguibile residuo.

#### Checkpoint 2026-10-31T17:25+01:00: problema riaperto e consenso Checkout

- **Event:** L'utente riceve ancora billing_stripe_error dopo il fix di serializzazione e autorizza una sessione Checkout di test senza pagamenti.
- **Planner prediction:** La baseline limitava la verifica a test isolati e probe wire senza POST Stripe.
- **Subagent claims:** Nessuna nuova diagnosi ancora acquisita.
- **Orchestrator finding:** Il primo bug era reale ma non dimostrava il successo della creazione Checkout. La precedente risposta di completamento era troppo ampia rispetto a quella prova e viene corretta.
- **Independently verified facts:** Parent rilegge piano, StripeApi, TopupCheckoutService e CompanyStripeCustomer; chezmoi e pull corretti, branch e HEAD invariati. I segreti non vengono mostrati.
- **Decision and impact:** Bounded tentativo Checkout test autorizzato dall'utente, con cattura allowlisted della risposta effettiva e limite di una sessione creata. Nessun cliente nuovo, carta, PaymentIntent diretto o conferma; arresto su esito ignoto o modalità live. Eventuali 4xx di validazione senza sessione possono essere corretti prima della verifica della singola creazione autorizzata.
- **Next action:** Un solo operatore diagnostico, nessuna modifica finché la causa non è conosciuta.

#### Checkpoint 2026-10-31T19:09+01:00: migrazione Endive e Checkout test riuscito

- **Event:** Riapertura conclusa con risposta reale e readback indipendente, non con sole prove mock.
- **Planner prediction:** Il primo fix doveva preservare protocollo e policy senza pagamenti. La variazione approvata permette una sessione test reale.
- **Subagent claims:** Backend-a modifica soltanto quattro righe nei builder di top-up e setup, più i due test. Dopo un errore nel vecchio probe di cattura, backend-b riconcilia con GET e cattura il vero 400; backend-c prepara ed esegue il probe corretto dopo i gate. Nessun nuovo cliente o metodo di pagamento viene creato.
- **Orchestrator finding:** La causa ulteriore è la rimozione di payment_method_types nelle API Checkout Endive. Parent legge il changelog ufficiale e la guida Tax: allowed_payment_method_types conserva il filtro card-only, customer_update.name=auto completa la raccolta del nome fiscale esistente. Nessun downgrade o modifica Dashboard/PMC è necessario. Il vecchio callback privato aveva due argomenti contro uno di Guzzle; la nuova pipeline reale dei middleware viene provata interamente con risposte 400 e 200, incluso un controllo negativo del campo response payment_method_types.
- **Independently verified facts:** Parent ripete l'intera suite billing: 282 Pest, 1915 assertion, zero skip; Pint 1306. Clover dei quattro statement modificati: tutti coperti, con TopupCheckoutService 101/108 e PaymentMethodSetupService 44/48 sull'intero file. Parent esegue dry run completo senza rete o scritture DB e undici guard negativi. Quality-a e security-a PASS su manifest d162fe53cebbfe523ac1f663c0cc672913e0f29ed7ce2f21ffd92b2004223480. Backend-c esegue dopo GO una creazione tramite il vero TopupCheckoutService: HTTP 200 req_jXYMWnItCk2QIU, una sessione test open/unpaid, una riga pending con Session ID e metadata corrispondenti, saldo/ledger invariati. Parent legge il report e compie un GET Stripe indipendente della sessione salvata: ID, test mode, open/unpaid, card-only, EUR, subtotal 10550, company/topup metadata, stato pending e nessun credito sono tutti confermati. I cinque hash recensiti restano identici; dieci servizi healthy, risorse test locali rimosse.
- **Decision and impact:** La dichiarazione iniziale troppo ampia è corretta da una prova effettiva del flusso. Solo una sessione è stata creata: il primo tentativo con cattura fallita è stato riconciliato a zero; il replay idempotente è stato rifiutato 400; la richiesta corretta è l'unica riuscita. Nessun pagamento confermato, carta, credito o modifica di account/default payment methods. La sessione e la riga pending rimangono intenzionalmente non pagate, con ciclo di scadenza ordinario.
- **Next action:** Chiusura e risposta; il pagamento e il webhook richiedono una successiva azione dell'utente.

## Plan-variation ledger

### Variation V-001: file condivisi del runner e identificatore setup

- **Baseline reference:** Prove isolate dei flussi upstream nella fase 1.
- **Discovered evidence:** Il runner precedente, preparato per le sole chiavi, non monta billing-quote.json, billing-service-payloads.json e compose.yaml nei percorsi letti dai test billing. Un'asserzione nuova del writer usa erroneamente l'ID della risposta fake invece dell'ID generato localmente.
- **Decision:** Aggiungere soltanto tre bind canonici read-only al runner e alla sua allowlist, con regressioni sui permessi e source; correggere l'aspettativa conservando tutti i vincoli del test.
- **Scope and downstream impact:** Nessuna produzione o regola applicativa cambiata oltre al fix previsto; test e source snapshot aggiornati prima del rerun completo.
- **Approval:** Correzioni entro scope e requisiti approvati, nessuna eccezione o skip.
- **Resolution:** Checkpoint della suite billing: tutte le 282 prove passano.

### Variation V-002: Checkout test con consenso esplicito

- **Baseline reference:** Fase 2 prevedeva zero POST e soltanto wire fake.
- **Discovered evidence:** Il fix locale passa ma l'utente continua a ricevere l'errore generico; serve il vero errore Checkout, non un'altra ipotesi.
- **Decision:** Acquisire un tentativo controllato e verificare al massimo una sessione Stripe test creata, senza conferma o addebito. Nessun retry di esiti ignoti e nessun replay dei vecchi tentativi finanziari.
- **Scope and downstream impact:** Solo flusso manuale della stessa company e stesso importo, con cliente esistente e output sanitizzato. Nessuna modifica alla policy o ai pagamenti dell'utente.
- **Approval:** Risposta esplicita dell'utente: si, dopo la richiesta di consenso alla singola creazione test.
- **Resolution:** In attesa della risposta originale e della successiva verifica.

### Variation V-003: errore reale della API Endive

- **Baseline reference:** Il fix iniziale riguardava soltanto i booleani; il consenso V-002 permette ora la verifica della singola sessione test.
- **Discovered evidence:** Il primo probe privato fallisce nel callback di risposta per arità errata dopo il POST; la riconciliazione GET esaustiva trova zero sessioni, senza retry di pagamenti. Corretto e testato il callback con response sintetiche 400/200, il replay con payload e idempotency key originali restituisce HTTP 400: payment_method_types non è più supportato in creazione Checkout. Request ID req_YO6fm5mMHlyTfs. Nessuna sessione creata e nessun saldo o ledger modificato.
- **Decision:** La documentazione ufficiale Endive 2026-09-30 conferma allowed_payment_method_types, che limita il sottoinsieme compatibile e mantiene solo card senza affidarsi ai metodi più ampi del Dashboard. La guida Stripe Tax per clienti esistenti richiede customer_update.name=auto per il nome aziendale. Applicare queste correzioni minime a pagamento manuale e setup; non cambiare il PaymentIntent diretto dell'autoricarica o la versione API.
- **Scope and downstream impact:** Due builder Checkout e due test wire rafforzati; nessuna configurazione account, PMC nuovo, nuova dipendenza o modifica monetaria. Il probe privato viene verificato come pipeline completa, non soltanto sintassi.
- **Approval:** Entro il fix approvato e il consenso alla singola sessione test; zero carte o conferme. Il fallimento 400 non ha creato alcuna sessione, quindi il limite di una sessione resta disponibile per la verifica corretta dopo i gate.
- **Resolution:** Test, gate e creazione della singola sessione test completati; GET indipendente conferma la sessione corretta nel checkpoint delle 19:09.

## Closure evidence

### Final outcome

Correzione dei booleani e migrazione Checkout Endive completate. Una sessione test è stata creata HTTP 200 e riletta indipendentemente dal parent: aperta, non pagata, card-only e collegata alla ricarica pending. Nessun addebito o credito eseguito.

### Quality and security evidence

Primo delta: quality-a e security-a PASS sul manifest 692311800adceac6d41b8d1c7add62945928ae3ad5f5cad738198dc04fbbabf2. Ultimo delta Endive e probe: quality-a e security-a PASS su d162fe53cebbfe523ac1f663c0cc672913e0f29ed7ce2f21ffd92b2004223480, cinque hash ricontrollati dal parent. Il probe privato 0069089cd3561213f03a63541b43b050ad375125192394770be940a3cf192ed6 è vincolato al test mode e a una sola richiesta per esecuzione; il token GO è un flag anti-esecuzione accidentale, non una credenziale. Test, warning di cache read-only, errori iniziali del probe e limiti sono nei checkpoint. Prove private sotto /home/lorenzo/.cache/envai-stripe-topup-error-20261031/, in particolare checkout-api-migration/verification e probe.

### Operation record

Aggiornata l'[operation credito esistente](../operations/2026-10-30-company-credit-billing.md) con causa, fix, verifiche e limiti del test.
