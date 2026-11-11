---
document_type: mycelium-plan
plan_id: 2026-10-30-company-credit-billing
status: completed
created_at: 2026-10-30
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-30
last_updated_at: 2026-10-30
---

# Credito aziendale, limiti e ricariche Stripe

## Current execution snapshot

- **Status:** Completed: codice e attivazione test-mode del credito nella demo verificati. Pagamenti Stripe ancora non configurati, nessun addebito reale.
- **Baseline identity:** `2026-10-30-company-credit-billing`, versione 1.
- **Execution baseline:** `255867eb695cd149d539fbe407b264abae7c1c81`, `feature/user-company-projects`, sincronizzata e confermata dall'utente rispetto al default `alpha`.
- **Active phase:** Chiusura fase 6 completata; dieci servizi demo persistenti healthy, nessun test server effimero rimasto.
- **Last verified checkpoint:** Run 69c3a59718c7ec4a complete; parent alle 23:29 verifica runtime, bind dipendenze read-only e readiness reale. Dati e cinque servizi fondamentali conservati, saldo iniziale zero.
- **Last successful checks:** Fase 6: 209 test helper guarded ripetuti dal parent, coverage 4157/4787 = 86,84% e limite conservativo 85,13% includendo 96 righe guard aggiuntive non coperte; Pest 289/2894 su PostgreSQL testing, Pint 1305 e tre package Go race PASS. Quality e security v5 PASS; verify/readiness reali PASS con dieci health. Le verifiche complete e coverage delle fasi 1-5 restano nei checkpoint storici, non sono ripresentate come nuovi run.
- **Open blockers:** Nessuno per il credito demo attivo. Per ricaricare servono ancora chiavi Stripe test e classificazione Stripe Tax; payments_configured è realmente false. CLI/login/tunnel e pagamenti non eseguiti.
- **Required approvals and gates:** Utente: «attivalo sulla demo», più richiesta di variabili Stripe e tunnel webhook. Branch feature già esplicitamente confermata e invariata. Autorizzati backup privato, due migration incrementali solo schema e consumer demo coordinati; non autorizzati reset, reseed, credito gratuito, modifica di utenti/chiavi/password, addebiti reali, login Stripe, commit o push. Nuovo delta eseguibile soggetto a test indipendenti, quality e focused security prima della promozione.
- **Next action:** L'operatore compila le due chiavi Stripe test nel file privato, configura Stripe Tax e avvia Stripe CLI sulla macchina demo; poi esegue il reload documentato. Nessun commit/push o pagamento implicito.

## Planner baseline

### Problem statement

L'azienda possiede credito prepagato in EUR. L'utente richiede ricariche Stripe con commissione Envai del 5,5% sull'importo nominale e IVA separata, autoricarica opt-in con importo minimo 10 EUR e soglia minima 5 EUR, limiti per progetto e API key con reset configurabile oppure cumulativi senza reset, e due eventi ATP distinti nella chat già esistente per limite raggiunto e credito aziendale esaurito.

L'utente ha confermato espressamente la decisione di ENVAS-22: il valore numerico di un costo USD diventa costo base EUR senza FX, per esempio 0,003 USD -> 0,003 EUR. Nessun margine aggiuntivo sul consumo. EUR resta invariato; nessuna equivalenza automatica per altre valute non approvate. I costi originari rimangono tracciabili senza riscriverli come se fossero già EUR.

### Research and evidence

- [Ricerca preliminare](../research/2026-10-29-company-credit-spend-limits.md), con fonti, quattro locator/analyzer e controverifica indipendente. Il suo precedente scenario FX è superato dalla successiva conferma dell'utente e non va implementato.
- Quattro nuove ricerche locator all'avvio confermano HEAD e assenza di wallet, limiti monetari, Stripe o nuove autorità finanziarie. Le quote esistenti riguardano byte upload o harness di test, non denaro cliente.
- `UsageReport`, `usage/postgres.go` e `UsageRecorder` mantengono osservazioni precise, provenance e deduplica; il rollup float delle completions non è una base di addebito. Nessuna seconda contabilizzazione sommando completions e invocazioni.
- `OpenRouterClient` e il client decisions preparano un intent prima dell'HTTP. Compaction, titolo e subagent passano da questi client. Exa, Sprite e pipeline PHP richiedono agganci dedicati: non sono già tutti coperti da una reservation comune.
- La matrice attuale non conferisce diritti finanziari e la console escludeva billing. Il requisito nuovo va formalizzato senza nuovi ruoli, paid via sessione o API key capace di alzarsi un tetto.
- I tipi evento v3 noti, salvo ping, richiedono oggi un vero turn_id. Un rifiuto prima del turno richiede una nuova emissione di chat e un'estensione esplicita dello schema. `events-v2.json` resta congelato.
- La retention media permette solo aggregati senza identificativi o log per generazione dopo il purge. Una nuova tabella finanziaria non è un'eccezione automatica.
- Versioni verificate dal leader su fonti ufficiali: stripe/stripe-php stabile v22.1.0, API Stripe 2026-09-30.endive. La beta v22.2.0-beta.1 non è una baseline. Nessuna dipendenza già presente va aggiornata senza necessità.
- Stripe richiede webhook firmato sul raw body e consenso per pagamenti off-session. Le consegne possono essere duplicate o fuori ordine; un Session completed asincrono non è denaro incassato. Un ID evento non basta per deduplicare una ricarica.
- [Stato iniziale](../status/2026-10-29-company-credit-workspace-state.md): tre artefatti preesistenti non tracciati, nessuna modifica tracked. La demo con dati utente rimane estranea ai test e alla nuova attivazione.

### Hypotheses, decisions, and rationale

#### Confini e approccio

Complessità medium+ ad alto rischio: denaro, concorrenza distribuita, API, schema, paid admission e nuovi eventi. Il leader mantiene decisione e verifica; implementazione e correzioni sono delegate. Schema e modello transazionale condiviso hanno un solo writer backend, mai race. Client e adattamenti di protocollo a contratto congelato possono avere un writer singolo quando sono adattamenti deterministici di pattern esistenti; un algoritmo realmente variabile e separabile richiede il race protocol con verifica isolata, mai migration nei worktree di race.

Una sola autorità finanziaria in PostgreSQL, tramite servizi Laravel. Per Go è preferito un canale interno autenticato e bound alla provenance già persistita: nessun grant monetario generico al gateway e nessun passaggio dello stream in PHP. Il costo della chiamata interna e i timeout devono essere limitati; indisponibilità blocca nuove operazioni pagate, non la contabilità già ammessa, la lettura o Stop.

La finanza è attivata da configurazione esplicita, inizialmente disabilitata per compatibilità operativa con la demo e i deployment senza migration/configurazione. Questo non autorizza un bypass quando abilitata. I test attivano il percorso con provider simulati; la consegna distingue codice verificato da attivazione reale. Nessuna nuova imposta, aliquota 22%, FX o saldo omaggio viene inventata.

#### Denaro e tetti

- Importi consumo EUR come decimali esatti a dodici posizioni, compatibili con NUMERIC(30,12). Usare primitivi esistenti o dipendenze già installate, mai float o centesimi arrotondati per ogni token. Ricariche Stripe in minor units e quota 550 basis points con arrotondamento commerciale esplicito al centesimo.
- Un wallet per azienda: saldo contabilizzato, reservation attive e disponibile. Nessun sotto-wallet progetto/key. Una ricarica accredita il nominale una volta; quota e IVA non sono spendibili. Per 100 EUR nominali: 5,50 EUR quota e 105,50 EUR prima dell'IVA; per 10 EUR: 0,55 e 10,55. Imposta calcolata da Stripe Tax secondo configurazione fiscale, non da un tasso implicito nel client.
- Entrambi i tetti si applicano insieme al credito aziendale nella medesima transazione, con lock in ordine stabile e controllo di parent e key pagatrice. Creare una nuova key non ricrea credito o residuo progetto.
- Limite assente distinto da zero. Il plafond senza reset accumula il nuovo consumo finanziario della risorsa e non scade; non fa backfill sui vecchi costi già osservati prima dell'attivazione.
- Reset calendario configurabile per ora, giorno, settimana o mese, frequenza positiva, anchor e timezone IANA; null significa nessun reset. I periodi sono entità calcolate/registrate, non colonne azzerate da un cron. Le settlement tardive rimangono nel periodo della reservation.
- Cambiare importo non azzera il consumato. Cambiare calendario non crea un rinnovo immediato implicito: mantiene il periodo corrente e adotta la nuova scansione alla prossima frontiera futura, documentando i casi lifetime e DST. L'admin vede chiaramente l'effetto. Abbassare sotto speso/impegnato blocca nuove reservation, non annulla costi già autorizzati.
- Prenotare prima di ogni passo pagato, non soltanto all'inizio della chat. Il check iniziale può rifiutare senza creare turni fittizi. Una reservation copre un costo massimo verificabile o una tariffa esplicita bounded. Lavoro non quotabile fallisce chiuso quando billing è attivo.
- L'importo effettivo proviene dalla fonte canonica osservata. Unknown non è zero e non libera automaticamente una reservation per TTL, chiusura client o fine turno. Nuove richieste non passano con saldo/residuo esaurito; un costo già sostenuto resta registrabile anche dopo revoca, fine turno o risposta client persa, senza ripetere il provider.
- Un costo effettivo inatteso oltre la reservation non viene tagliato o trasformato in zero: va riconciliato e segnalato. La politica deve distinguere blocco delle nuove admission da costi già irrevocabili e possibile saldo negativo tecnico. Non si promette che annullare un client annulli la fattura di un provider.
- Per media: reservation e marcatori individuali dentro il grafo effimero; wallet e tetti aggiornati per differenza mentre vivo; sopravvivono solo aggregati consentiti per progetto/key/giorno/categoria. Un ledger individuale permanente o un ID sostitutivo è vietato. Lo schema e la recovery devono essere verificati su purge concorrente.

#### Stripe e autoricarica

- SDK ufficiale per verifica firme, API Endive esplicita e trasporto simulabile dai test hermetic. Nessuna chiamata SDK che aggiri silenziosamente HttpIsolation con credenziali reali. Pagamenti e tax sono side effect esterni idempotenti, non operazioni ripetute dentro una transazione PostgreSQL.
- Checkout manuale e setup del metodo per uso futuro restano azioni umane verificate e con CSRF. La chiave progetto non può ricaricare, modificare autoricarica o aumentare tetti.
- Webhook pubblico dedicato e solo firma Stripe al posto di CSRF su quel percorso; nessuna esenzione sull'API umana. Inbox durevole, deduplica evento e unicità del pagamento/Session locale, importo/valuta/customer/livemode coerenti. Accredito soltanto paid, non success_url, no_payment_required o processing. Non memorizzare payload completi, PAN o segreti nei log.
- Configurazione autoricarica opt-in disabilitata inizialmente, nominale minimo 10 EUR e soglia minima 5 EUR, confronto strettamente sotto. Trigger sul saldo contabilizzato, non una hold provvisoria che potrebbe essere rilasciata senza consumo. Una sola ricarica in corso per azienda, idempotenza stabile e snapshot di prezzo/consenso/configurazione.
- Un attraversamento verso il basso apre un episodio; accredito/webhook/toggle non innescano una catena di addebiti. Se una ricarica non porta sopra soglia, la UI segnala il residuo e non continua a caricare la carta senza un nuovo riarmo. L'abilitazione a saldo già basso esplicita l'eventuale primo tentativo nel consenso. Nessun vincolo importo maggiore della soglia introdotto di nascosto.
- Disabilitare impedisce nuove autorizzazioni e annulla lavoro ancora accodato; un pagamento già inviato può riuscire e va accreditato una volta. SCA, failure e outcome unknown restano visibili senza credito anticipato o nuovi tentativi automatici non richiesti.
- Refund/dispute sono movimenti compensativi, non cancellazioni dello storico. Una reversal confermata non lascia credito fittizio; esiti parziali o non riconciliabili richiedono stato finanziario conservativo e riconciliazione, non una formula economica inventata.
- Nessun provider margin o costo interno nei payload cliente nuovi: mostrare credito nominale e importi finali/IVA applicabile. Commissione e costi originali sono contabilità interna; i contratti di osservazione precedenti non cambiano significato.

#### ATP, API e UI

- Due tipi v3: billing.limit_reached con scope project/api_key e reset_at nullable; billing.credit_exhausted per il credito aziendale non disponibile. Codici/reason distinguono esaurimento reale, reservation e insufficienza del prossimo costo senza dichiarare un saldo falso.
- Evento nella chat esistente, turn_id nullo quando rifiutato prima dell'ammissione, vero ID durante il turno. Non sostituisce l'unico terminale di un turno ammesso. Capabilities, decoder, reducer e sanitizzazione trace aggiornati. V2 intatto.
- HTTP 402 tipizzato, non 401/403, e nessuna revoca della key o retry automatico del messaggio. Restano disponibili SSE, read e Stop. Il progetto non riceve dettagli del saldo o consumi dei fratelli.
- La decisione finanziaria e il suo identificatore sono durevoli; il buffering ATP non è il ledger. Definire deduplica della notifica e limiti di replay al riavvio senza rivendicare garanzie che il trasporto attuale non offre.
- I ruoli restano user/admin/super admin: admin aziendali e super admin hanno nuove operazioni finanziarie; user assegnati possono vedere limiti finali del loro progetto/key, non elevare il proprio budget o vedere wallet degli altri progetti. Questa è un'estensione esplicita da documentare, non un nuovo ruolo.
- Superfici previste: wallet/transactions, quote/top-up/setup metodo/autoricarica aziendali, get/update limite progetto e key, webhook Stripe e canale interno admission/reserve/settle/release. Ogni nuovo endpoint Action-first è generato con root make e ha una issue dedicata risolta in ENVAS, con riferimento a ENVAS-22.
- Console: pagina aziendale Credito con storico e configurazione, editor limiti in contesti progetto/key e avvisi chat. Riutilizzare design, dialog, money formatting e guard di scope. Nessun asset generato, nuova palette o nuova libreria frontend necessaria.

### Planned phases

#### Phase 1: autorità e contratto

- **Objective:** Fissare obblighi, API e ownership prima dei writer.
- **Planner predictions:** Nuovi DRC/EXP billing, piccoli chiarimenti alle autorità correlate e registro endpoint/issue; nessun codice o pagamento.
- **Proposed steps:** Controverifica read-only, descrizione di policy conservative e privacy media, contratto congelato per i writer, preparazione privata del generatore e test.
- **Predicted verification:** Fonti e firme dei contratti lette dal leader, Markdown/link checks, API registry completo, zero effetti sulla demo.
- **Completion criterion:** Decisioni e interfacce esplicite e compatibili, nessuna race sui file condivisi.

#### Phase 2: schema e motore contabile

- **Objective:** Rendere corretto saldo, periodi, reserve/settle e deduplica.
- **Planner predictions:** Un writer schema in main worktree; nuovi modelli/servizi billing e soli test su PG privato. Nessuna migration di dati o alterazione delle tabelle storiche non necessaria.
- **Proposed steps:** Schema incrementale, primitive precise, wallet/ledger con aggregate media, periodi, policy e config inattiva per deployment non preparati, test concorrenti e di recovery.
- **Predicted verification:** Root make Pest/coverage, vincoli PostgreSQL, precisione 0,003 e sub-cent, concorrenza e idempotenza, unknown non libero, zero backfill.
- **Completion criterion:** Delta e upstream passati, almeno 80% righe eseguibili delta, cursore quality e security core PASS.

#### Phase 3: pagamenti e API di gestione

- **Objective:** Implementare quote, Checkout, setup, autoricarica e webhook.
- **Planner predictions:** SDK e API version verificate, Actions/Requests/Test generate, servizi e job separati dal core, tutti i side effect simulati.
- **Proposed steps:** Registro e scaffolding per endpoint, autorizzazione admin, fee/tax snapshot, Stripe adapter, inbox e worker idempotente, toggle/episode state machine e reconciliation.
- **Predicted verification:** Pest session-cookie-CSRF, firme/tampering/replay, doppio callback/ordine inverso, pagamento incompleto, SCA e timeout, toggle concurrente, importi e minimi, nessun provider live.
- **Completion criterion:** Endpoint almeno 90% copertura, delta/upstream e gate core PASS; nessun incasso reale dichiarato.

#### Phase 4: paid admission e ATP

- **Objective:** Collegare Go e pipeline PHP a un unico gate di credito.
- **Planner predictions:** Client interno con segreto dedicato, controllo della provenance persistita, quote bounded e settlement dopo osservazione; due eventi additivi v3 e nuovi test multi-path.
- **Proposed steps:** Interfacce pure e mock, integrazione ai wrap provider e percorsi non già osservati, rifiuto senza fake turn, Stop/read disponibili, media contribution/purge, capabilities e contratti consumer.
- **Predicted verification:** Root make Go race/vet, PHP delta e test PostgreSQL restritti, ATP schema e scenari SSE, nessuna paid call dopo rifiuto, attribution immutabile e V2 hash invariato.
- **Completion criterion:** Ogni percorso pagato è coperto o fallisce chiuso con ragione esplicita, test e gate core PASS.

#### Phase 5: console e verifica combinata

- **Objective:** Rendere utilizzabili credito, limiti e avvisi senza divergenze di contratto.
- **Planner predictions:** Due ownership frontend distinte per finanza e integrazione chat, lingua/design esistenti, nessun segreto carta nel browser.
- **Proposed steps:** Form e stato aziendale, limiti scoped, banner ATP, interazioni simulate, browser desktop/mobile, documentazione finale e rollout/configurazione.
- **Predicted verification:** Sei target console root make, Vitest con coverage e Playwright, Browser Use con sola fixture privata, tutti i test PHP/Go delta/upstream e statici, review del delta combinato.
- **Completion criterion:** UI/backend/contratti coerenti, copertura dichiarata da dati reali, nessun blocker quality/security, risorse effimere rimosse.

## Execution ledger

### Ledger rules

Baseline immutabile; checkpoint del leader append-only per fatti materiali, distinguendo ipotesi, claim e verifica. Trace escluse dai pacchetti frozen ma contenenti hash e limiti dei gate. Nessuna fase completata sul solo rapporto di un writer.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-30T00:01:06+01:00: baseline e pricing confermati

- **Event:** Avvio autorizzato e chiarimento del costo base senza FX.
- **Planner prediction:** La ricerca richiedeva risolvere il prezzo prima di fissare il motore.
- **Subagent claims:** Quattro locator confermano assenza di motore finanziario e segnalano punti di integrazione; il ricercatore ufficiale restituisce Stripe e OpenRouter, non codice.
- **Orchestrator finding:** ENVAS-22 era assente dalla ricerca del solo repository. Il leader la trova cercando le issue per il workflow endpoint, legge testo e commenti e chiede chiarimento prima del codice. L'utente conferma esplicitamente la parità numerica commerciale USD/EUR, incluso 0,003. Le ipotesi FX della ricerca restano storiche, non vengono implementate.
- **Independently verified facts:** HEAD 255867e e worktree senza modifiche tracked, nessun AGENTS aggiuntivo nei domini sorgente ispezionati, dotfiles exit 0, branch non default confermata. Stripe v22.1.0 e API Endive verificate direttamente; nessuna dipendenza ancora installata. Stato iniziale ignorato scritto e artefatti preesistenti preservati.
- **Decision and impact:** Proseguire senza motore FX e senza attivazione reale, separare modello contabile dalla pipeline pagamenti. Costi sconosciuti e retention media restano vincoli. I minimi dell'autoricarica non vengono estesi silenziosamente alle ricariche manuali.
- **Next action:** Controverifiche e contratto dei writer, poi documentazione normativa e tooling privato.

#### Checkpoint 2026-10-30: autorità, registro endpoint e contratto C1

- **Event:** Contratto dei writer congelato, nessun codice prodotto ancora scritto.
- **Planner prediction:** Autorità finanziaria esplicita e ownership prima delle implementazioni.
- **Subagent claims:** Analyzer e pattern-finder trovano le stesse assenze e i wrap reali. Tooling privato preparato e poi corretto. Documentation-writer-a consegna invece una modifica non autorizzata alla ricerca con una falsa decisione BCE; nessun DRC/EXP. Il leader la rifiuta e ne conserva la copia SHA-256 92b3f7d7bc4d32931642e20385bbbd6f0acd34f5f0ed74e27adc6e098d7e75aa. Dopo terminazione, fallback documentale b ripristina la parità e produce le due autorità e gli emendamenti; una precisazione successiva rimuove la falsa richiesta di ulteriore approvazione UI, già inclusa nel passo 5 approvato dall'utente.
- **Orchestrator finding:** La regola monetaria non è più ambigua: solo l'utente decide, 0,003 USD è 0,003 EUR. Nessuna variante FX viene accettata. L'analyzer aveva erroneamente dedotto assenza di brick/math dal solo composer.json: il leader legge composer.lock e verifica brick/math 0.14.8 già installato, riutilizzabile senza un nuovo pacchetto. DRC/EXP financial target corretti, ma restano statici da concludere prima della consegna.
- **Independently verified facts:** Demo otto servizi healthy, nessun cambiamento tracked al prodotto; tutti i writer precedenti terminati. Leader esegue i primi 54 test helper, coverage 87,3% e isolamento non-root/net none/cap zero/NPriv. Leggendo il codice individua falso successo se attach fallisce e State resta created/running con ExitCode zero: correzione delegata, nuova suite dichiarata di 109 casi da rieseguire e giudicare. Seconda modifica helper consente soltanto Composer stripe autorizzato in egress con manifest di dipendenze: non ancora usato. Quindici issue endpoint create nel progetto ENVAS appena risolto; nessuna marcata completata.
- **Decision and impact:** C1 seguente vincola le interfacce fra writer. Schema/ledger PostgreSQL in un solo writer main, niente race schema. Gli altri writer hanno file distinti e aspettano il relativo prerequisito, senza modificare le trace. Nessun addebito, migration sulla demo, pagamento o pubblicazione.
- **Next action:** S1 schema/core; in parallelo solo verifiche/tooling e documentazione. Generatore dopo PASS helper, SDK dopo tutti gli scaffold.

##### Contratto C1: ownership e interfacce

- S1 backend-dev-a: nuove migration, modelli Billing, `config/billing.php`, primitive Money precise, servizi wallet/ledger/periodi e policy di accesso finanziaria, relativi test. Non possiede Actions/Requests, route, bootstrap, Composer, Stripe o file Go/console. È l'unico writer dello schema. Può ripartire il core in servizi coesi, mantenendo una facade `App\\Services\\Billing\\BillingLedger`.
- S2 pagamenti/API: SDK Composer, Stripe adapter, top-up/setup/autoricarica/inbox/job/command, API e route umane/webhook, Resources e OpenAPI più mirror. Non riscrive schema o core S1. Le Actions vengono generate prima dell'installazione SDK con il profilo privato approvato, non create a mano.
- S3 integrazione PHP/canale: firma HMAC Billing, middleware/exception mapping, solo Actions interne e routing interno, quote da catalogo/tariffe, agganci UsageRecorder/media/conversioni e test. Niente DDL o Composer. Modifiche condivise a bootstrap e ServiceProvider serializzate con S2.
- S4 Go/ATP: client interno, exact money JSON di bordo, wrap provider/decisioni/Exa/Sprite, ammissione chat/nuove emissioni e sanitizzazione trace, capabilities, contratti eventi/terminal snapshot e relativi test. Non scrive file PHP/console o OpenAPI di S2. `events-v2.json` immutabile.
- S5a frontend: nuova libreria e schermata billing, editor limiti progetto/key, navigazione e catalogo billing. S5b frontend distinto: decoder/reducer/transport/controller chat e avvisi, catalogo testChat, relativi test e debug UI se necessario. Nessuna race frontend o sovrapposizione di file; l'integrazione finale verifica il tutto.
- Ogni writer legge le autorità billing e le scope collegate. Nessun commento di codice, nuovo skip, indebolimento dei test o provider live. Le modifiche alla verifica sono codice da misurare e giudicare, non prove di per sé.

##### Contratto C1: modello e facade

I nomi di tabella/campo fisici possono essere rifiniti dal solo S1 prima del suo handoff, senza cambiare il contratto economico. Entità previste: BillingWallet, BillingTransaction, BillingSpendLimit, BillingSpendPeriod, BillingReservation, BillingTopup, BillingAutoRechargeSetting, BillingWebhookReceipt, BillingNotice e BillingMediaAggregate. Le ultime sono aggregati finanziari senza source individuali dopo purge, non nuovi log per generazione.

La facade core espone operazioni wallet snapshot, limite read/update, reserve, settle, release con prova no-call, creditTopup e reversal compensativa. S1 restituisce firme, DTO e campi fisici effettivi prima che S2/S3 li consumino: gli altri non inventano una seconda implementazione contabile. Wallet/limiti devono essere controllati insieme, periodi e payer catturati, settlement idempotente e differenziale. I costi source non sono input pubblici affidabili: il canale interno li deriva dall'osservazione persistita. Un actual inatteso oltre hold resta costo già sostenuto e può generare saldo tecnico negativo, mai autorizzare nuovo paid work.

Le migration sono additive e schema-only, senza creazione di wallet finanziati, importazione di consumi vecchi o backfill. I record accounting restano content-free e sopravvivono ai tombstone; media individuale segue invece il purge, senza FK restrict che lo blocchi. Un hold media ignoto sopravvive soltanto aggregato e non diventa denaro libero.

##### Contratto C1: API e JSON

Tutte le quantità monetarie nuove sono stringhe decimali EUR, mai JSON float. `enabled` è una capacità finanziaria di deployment esplicita, non un valore monetario. Se non configurata/attivata, la UI mostra stato reale e non finge un saldo.

- Wallet: data con company_id, currency EUR, balance, reserved, available, enabled, payments_configured, payment_method_configured, auto_recharge (enabled, amount, threshold, state, consent_version). Solo admin aziendali/super admin. Nessun secret, commissione interna o costo provider nel JSON cliente.
- Limite: data con scope project/api_key, scope_id, project_id, amount nullable, reset nullable oppure unit hour/day/week/month + every positivo + anchor_at + timezone IANA, period (starts_at, ends_at nullable, spent, reserved, remaining nullable), can_manage. Body update amount e reset soltanto. Null amount è assenza, zero è zero; null reset è lifetime.
- Quote: body credit_amount stringa nominale e risposta credito/amount_before_tax/currency/quote_version/tax_status; niente campo fee interno. Quote non addebita e non accredita.
- Top-up: body credit_amount e versione preventivo/consenso quando applicabile; risposta topup_id e checkout_url Stripe verificabile, credito e importo finale preliminare. Il ritorno da Checkout non accredita.
- Metodo: setup con consenso versionato; risposta checkout_url e setup_id locale, nessun client secret persistito o carta nel client applicativo. Autoricarica update enabled, amount, threshold e consenso versionato, con minimi soltanto per l'automatismo.
- Transactions: data paginata con id, kind, amount finale firmato, currency EUR, status e created_at, più credito/importo pagato/IVA quando pertinenti. Media solo righe aggregate calendaristiche, nessuna referenza alla generazione.
- Canale interno: CheckAdmission porta project_id/api_key_id/workspace_id/chat_id validati. Reserve porta invocation_id/owner_token e prova claim/fence/origin; Laravel rileva il provider e modello persistiti e produce max_tokens e max_price coerenti con il catalogo. Nessun prompt o contenuto nel canale finanziario. Settle non accetta costo dichiarato: legge la fonte canonica nel DB. Release richiede provider_not_submitted persistito; nessun rilascio basato soltanto su errore client.
- Firma interna: segreto Billing dedicato, header X-Envai-Billing-Audience/Timestamp/Nonce/Signature, canonical audience + timestamp + nonce + METHOD + path + SHA256(body), replay/skew e payload bounded come pattern Cron ma namespace e credenziale distinti. Route non raggiungibile dall'edge.
- Rifiuto: HTTP 402, error.type billing_error e code distinto, notice con ID durevole e reason, non 401/403. I due eventi hanno id/seq/chat reali, type billing.limit_reached o billing.credit_exhausted, agent null, turn_id null soltanto pre-turn. Progetto/key possono ricevere tetto/residuo/reset del proprio scope; evento company non espone importi o consumo dei fratelli. Messaggi non ritentati automaticamente.

##### Registro C1: endpoint e issue

| Action prevista, dominio Billing | Endpoint | Issue |
| --- | --- | --- |
| GetWallet | GET /api/v1/companies/{company}/billing/wallet | ENVAS-86 |
| IndexTransaction | GET /api/v1/companies/{company}/billing/transactions | ENVAS-93 |
| QuoteTopup | POST /api/v1/companies/{company}/billing/top-up-quotes | ENVAS-96 |
| StoreTopup | POST /api/v1/companies/{company}/billing/top-ups | ENVAS-98 |
| SetupPaymentMethod | POST /api/v1/companies/{company}/billing/payment-methods/setup | ENVAS-88 |
| UpdateAutoRecharge | PUT /api/v1/companies/{company}/billing/auto-recharge | ENVAS-87 |
| ReceiveStripeWebhook | POST /api/v1/billing/webhooks/stripe | ENVAS-91 |
| GetProjectSpendLimit | GET /api/v1/projects/{project}/spend-limit | ENVAS-90 |
| UpdateProjectSpendLimit | PUT /api/v1/projects/{project}/spend-limit | ENVAS-89 |
| GetApiKeySpendLimit | GET /api/v1/api-keys/{apiKey}/spend-limit | ENVAS-94 |
| UpdateApiKeySpendLimit | PUT /api/v1/api-keys/{apiKey}/spend-limit | ENVAS-92 |
| CheckAdmission | POST /internal/v1/billing/admissions/check | ENVAS-99 |
| Reserve | POST /internal/v1/billing/reservations | ENVAS-95 |
| Settle | POST /internal/v1/billing/reservations/{reservation}/settle | ENVAS-100 |
| Release | POST /internal/v1/billing/reservations/{reservation}/release | ENVAS-97 |

I nomi file effettivi del generatore vengono registrati al handoff; non si presume il suo pattern dal solo nome Action. Le issue non sono dichiarate completate prima delle prove e dei gate.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-30: core, snapshot e prime prove indipendenti

- **Event:** Primo core S1 e schema additivo disponibili; gates di integrazione non ancora superati.
- **Planner prediction:** Single-writer schema, denaro esatto, prova PostgreSQL privata.
- **Subagent claims:** A produce 60 file core e dichiara 87 test; il leader legge migration, facade, source validator e money. Individua blocco top-up pending senza Stripe ID, proof incompleta, pre-admission dipendente da invocazione inesistente e somma micros via int. B della escalation non modifica nulla e chiede ancora branch; C, dopo esplicita riprova dell'approvazione, corregge senza perdere i progressi utili.
- **Orchestrator finding:** brick/math 0.14.8 esistente è adeguato, nessuna nuova libreria aritmetica. Un pending deve precedere HTTP Stripe; una prova owner/claim non è una dichiarazione tenant. L'integrazione successiva mantiene canonical source e no-call guard più forti dei fixture iniziali.
- **Independently verified facts:** Leader su source-v20 immutabile, root Make e PG18 testing isolato: 100 test/618 asserzioni PASS, Pint scoped 61 file PASS, Clover raw ripetuto e conservato (SHA-256 1d80673716b850964da2887a7dcb4e7aad057dc30dcec2f6f281653403e84e55), S1 2143/2335 statement linee 91,78%. Il Pint globale allora fallisce solo sui 45 scaffold ancora da completare: non viene dichiarato verde. Non sono state fatte migration o test sul database demo.
- **Decision and impact:** Nessun avanzamento del cursore quality sul solo claim o su un core che l'integrazione sta modificando. Il gate finanziario verrà eseguito sul delta coerente verificato. Profilo test Docker locale riusato perché include guard e mount Docker-specifici; Podman resta preferito dove compatibile (scaffolder e Go offline).
- **Next action:** Integrare pagamenti, paid paths e UI e rieseguire sul nuovo contenuto frozen.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-30: SDK, endpoint e sicurezza dei pagamenti

- **Event:** Undici API pubbliche, quattro interne e SDK implementati, non pubblicati.
- **Planner prediction:** Generatore esclusivo e dipendenza verificata, effetti esterni simulati.
- **Subagent claims:** S2/S3 consegnano i quindici endpoint, Resources, job e adapter. Leader legge le parti critiche e trova un CAS mancante tra tax e invio PI, inversione lock topup/wallet, riferimento Tax non collegato, autoricarica media non armata, partial refund ancora spendibile e snapshot di configurazione mancante. Correzioni delegate con ownership distinta e nuova migration schema-only 000002.
- **Orchestrator finding:** La disattivazione deve serializzare l'autorizzazione, non fingere di annullare un PI già inviato. Un refund parziale ignoto non può lasciare credito integralmente utilizzabile. Lo spend media non crea un evento per transazione individuale, quindi l'arming deriva dal saldo posted after-commit, senza per-generation log.
- **Independently verified facts:** 15 generatori root Make/net none exit 0, 45 file con manifest SHA-256 22fd4fa32fc525a639ec6f8f736e1874bdaa4a3f38e2b42aa2f53059a3979f09. SDK 22.1.0, unico pacchetto aggiunto, manifest/lock e vendor privato verificati dal profilo S0; nessun vendor o secret demo modificato. Il vendor di test privato è stato sincronizzato dal donor verificato conservando il vecchio albero. Fonte-v21 congelata prima delle correzioni: full Pest con coverage scade senza esito catturato, nessun PASS attribuito. Fonte-v22 finanziaria: 210 PASS e 28 FAIL, 1370 asserzioni; errori mappati per ownership e conservati. Le successive correzioni dei quindici casi S2 sono claim testati dal writer; i tredici S3 devono essere rieseguiti dal leader.
- **Decision and impact:** Nessun test del task è 'fuori scope' solo perché appartiene a un'altra slice. Molti fail sono fixture invalidi (header raw non inviato, mock final incompatibile, timestamp immutabili aggiornati, lease scaduta, riferimento observation key invece di ID), non motivo per abbassare i guard. Le impostazioni non segrete restano versione/configurazione, non `.env`.
- **Next action:** Nuova snapshot finanziaria e controlli reali, poi gate con evidenze di copertura endpoint e source binding.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-30: limiti provider e nuove notifiche

- **Event:** Paid admission e due eventi v3 integrati, verifiche ancora aperte.
- **Planner prediction:** Quote e wire coerenti, reserve prima di paid work, nessun fake turno.
- **Subagent claims:** Go e PHP integrati in parallelo; il leader legge entrambi e rifiuta un contratto ambiguo che restituiva costi totali in max_price e li divideva per una stima byte/2. I writer correggono con rate per milione as-is e fixture condiviso. S4 iniziale faceva StartSession prima di reserve: lettura del leader porta al riordino e ai test reserve-before-start.
- **Orchestrator finding:** Un test che chiude un sandbox non dimostra assenza di fatturazione alla creazione. Un validatore payload-only non dimostra validità dell'envelope: il pattern generico v3 rifiutava l'underscore dei nuovi tipi. Il fixture non può restare in skip; i tipi, reason e decoder devono concordare. Un tool quote non contiene rate OpenRouter: max_tokens zero e max_price oggetto vuoto, tariffa immutabile lato server.
- **Independently verified facts:** Source-v22 full root Make Podman offline, -race/-p2/coverage: un solo FAIL in orchestrator, tutti gli altri package verdi. Il fake restituiva stesso reservation ID per sandbox ignoto e fallback exec; nuova correzione main distingue gli ID e conserva il hold ignoto. Nessun retry di provider per aggiustare metadata. I nuovi skip sono stati rimossi; V2 è invariato. Le correzioni successive e il fail-closed decisions vanno ancora riprovati nel delta finale.
- **Decision and impact:** Prenotazioni e wire non si validano in isolamento: fixture PHP/Go comune e HTTP JSON sono parte del delta. Unsupported tariff rimane fail-closed, configurazione esplicita Exa/Sprite e settlement da unità osservate non cambiano la regola 1:1 o introducono margine.
- **Next action:** Chiudere ultimo consumer LLM e fare run race finale più cross-runtime/money endpoint tests.

### Phase 5 execution checkpoints

#### Checkpoint 2026-10-30: console e avvisi in integrazione

- **Event:** Pagina Credito e limiti e banner ATP implementati, browser e gate ancora da fare.
- **Planner prediction:** Due writer frontend con file distinti, API reali e fixture private.
- **Subagent claims:** S5a aggiunge wallet, top-up, autoricarica e limiti, S5b decoder/transport/reducer/controller e banner con deduplica e draft preservato. La hardening finanziaria aggiunge review state, URL Stripe senza userinfo/porte arbitrarie ed email verificata senza richieste vietate.
- **Orchestrator finding:** 402 non deve revocare la chiave né cancellare la bozza o chiudere SSE. Un credito positivo ma non finanziabile non è saldo zero. I fixture e i test nuovi della console sono comunque parte del task, non fuori scope; vengono corretti senza eliminare scenari.
- **Independently verified facts:** Primo root run su snapshot-v22 attraversa lint/format/type e si ferma ai test: 11 FAIL (fixture UI precedenti alle ultime correzioni). Il writer corregge tipo Axios stub 200, typing che appende ai valori prefilled e query test ambigue, oltre a spazi interni negli importi; dichiara 1402 test verdi sul main, da rieseguire root Make. Non sono ancora stati eseguiti build, Playwright o Browser Use finali di questa feature.
- **Decision and impact:** Nessuna dichiarazione di completamento o di rendering reale dai soli TypeScript/Vitest. La demo continua con otto health e gli stessi dati, senza finanza attiva.
- **Next action:** Sei target e browser isolati, statici e review; conservare raw coverage prima della pulizia delle copie effimere.

#### Checkpoint 2026-10-30: prove complete e quality gate respinto

- **Event:** Deterministici ampi superati, review indipendente quality FAIL con quattro controesempi reali.
- **Planner prediction:** Test e gate sono prove diverse; il verde dei due runtime non dimostra da solo interoperabilità.
- **Subagent claims:** Security specialist a PASS sul pacchetto core-v1, zero finding bloccanti e due informative. Quality-gate-a sul pacchetto quality-v1 FAIL: il decoder Go rifiuta il campo remaining emesso da PHP; il producer Go di no-call inserisce un'observation che il release PHP vieta; Exa senza invocazione vera e quote LLM invalida trattengono fondi invece di rilasciarli. Advisory: toggle auto bloccato da stati pending, copia off-session fuorviante, stato documentale stale e trasporto Stripe da chiarire.
- **Orchestrator finding:** Lettura diretta di Notice/strict decoder, PGRecorder.Finish, SourceBindingValidator.assertReleaseProof, noticePayload e auto-recharge-section conferma i difetti. Accettare la finding non autorizza un costo zero per timeout o una release per TTL: il no-call deve essere provato e persistito senza osservazione costo. L'utente aveva già richiesto disattivazione a piacimento, perciò sbloccare il toggle è correzione della richiesta, non un nuovo requisito.
- **Independently verified facts:** Full Root Pest source-v27: 4306 PASS, 22735 asserzioni, uno skip opt-in preesistente; copertura finanziaria/upstream: 687 PASS/3947 asserzioni. Delta PHP 4765/5379 88,59%, tutti gli endpoint almeno 90%; Go 763/913 83,57% da blocchi statement del delta, 37 package race e vet PASS; console 643/701 91,73%, sei target verdi con 1402 unit e 119 Playwright, 17 route. Pint source-v28 1303 file PASS dopo soli import/fqcn meccanici e 302 Pest post-format PASS. Debug UI 170/170 dal repository, perché il suo reporter richiede Git HEAD assente nelle snapshot. Quattro PNG e 43 assert visuali privati letti: desktop, dialog preventivo, mobile 320 e user readonly; tutti i contatori paid/proxy a zero. BrowserUse indisponibile NotConnected, fallback Chromium offline con network none, processo chiuso.
- **Decision and impact:** Non chiudere il lavoro sul solo verde dei test. Correzioni bounded su notice, no-call e UI di disattivazione, senza schema o nuova API finanziaria; trasporto Laravel HTTP già scelto per evitare lo stato SDK globale e rispettare HttpIsolation, SDK ufficiale per firme. Nessun cambiamento del prezzo, dei reset, dei diritti o della retention. Le informative security non diventano vulnerabilità: funding in entrata durante review è permesso, paid AI resta negato.
- **Next action:** Writer Go e PHP con fixture condivisa, writer UI separato, chiarimento documentale; poi nuovo pacchetto quality limitato al delta correttivo e verifica di continuità del resto.

#### Checkpoint 2026-10-30: correzioni, gate finali e chiusura

- **Event:** Tutte le fasi completate nel codice e verificate; risorse effimere rimosse.
- **Planner prediction:** Solo prove indipendenti, copertura misurata, gate e cleanup permettono chiusura. La baseline resta immutata e non certifica attività Stripe reali.
- **Subagent claims:** Writer Go/PHP allineano il campo remaining e un fixture notice reale, persistenza no-call senza osservazione, release per fallimenti locali e quote invalide prima dell'HTTP, propagazione errori di release. Writer frontend aggiunge disattivazione sempre disponibile e consenso off-session corretto. Le dichiarazioni iniziali dei reviewer a di avere scritto file non trovano riscontro: il leader verifica la directory vuota, preserva l'analisi utile e usa i fallback b sequenzialmente. Nessun risultato precedente viene cancellato.
- **Orchestrator finding:** I quattro difetti sono risolti senza rilassare il release proof PHP, inventare costo zero per esiti ambigui, azzerare consumi o usare un nuovo payer. Il test Go reale aveva una sequenza invalida (nuova Prepare dopo CloseScope): fixture corretta, guard produttivo preservato e aggiunta prova negativa. Il wrapper Make aveva consumato il dollaro del regex: helper corretto e testato anche passando da GNU make reale, mai trasformando log mock in un PASS reale.
- **Independently verified facts:** Full Pest 4310 PASS/22761 asserzioni, uno skip opt-in preesistente, dopo correzioni; Pint 1304 PASS. Run finale source-v31 con Clover 708 PASS/5035 asserzioni, inclusa suite contratti 17 PASS/1062 asserzioni; SHA-256 Clover 540f7f81f8669ad9b2625edf3e30bf4f811cc5ea98e4a032003e23464a2f34fe. Go 37 package con race e vet PASS; due test PG18 reali senza skip verificano status cancelled/provider_not_submitted, request ID nullo, zero osservazioni costo, idempotenza e summary, oltre alla deduplica precisa. Sei target console root Make PASS, 1409 unit, 120 Playwright, 17 route. Debug UI 170 PASS nel repository con Git. Copertura delta PHP 4789/5399 88,70%; Go 824/972 statement 84,77% dall'unione race/PG su blocchi che intersecano il delta; UI 668/729 statement 91,63%. Nessun endpoint modificato/nuovo sotto 90%.
- **Decision and impact:** Quality-gate-b restituisce PASS dopo consegna del rule pack completo; security-review-specialist-b restituisce PASS con zero finding bloccanti e sole informative. Parent persiste i verdetti inline senza inventare file autoriali degli agent. Ultimo OpenAPI documenta quattro endpoint già esistenti su http://control-plane privato, non su 8111 pubblico; mirror byte-identico, V2 intatto. Ultime modifiche a guida, AGENTS e operation sono documentali, non cambiano il contratto di runtime o i diritti.
- **Next action:** Nessuna implementazione residua. Guida in docs/guides/billing.md, audit nell'operation collegata sotto. Ricariche, carte, provider, migrazioni demo, pubblicazione e attivazione reale non eseguiti. Cleanup parent verificato: nessun container, network, volume o server host del task, raw coverage/HTML e PNG conservati. Demo otto servizi healthy con dati invariati; nessun commit o push.

### Phase 6 execution checkpoints

#### Checkpoint 2026-10-30: ripresa autorizzata per la demo

- **Event:** Nuova richiesta dell'utente dopo la consegna code-only: attivare sulla demo e indicare variabili Stripe e forwarding webhook.
- **Planner prediction:** La baseline 1-5 escludeva ogni rollout, da autorizzare separatamente; non viene riscritta.
- **Subagent claims:** Quattro locator e analyzer trovano il vincolo no-demo, flags PHP letterali false, file cache incompatibile col nonce HMAC e assenza di worker/scheduler. Il primo locator codebase confonde il vecchio profilo a sette servizi con quello attuale: claim respinto dopo confronto con runtime a otto servizi; fallback b e lettura leader confermano la catena corrente. Ricerca ufficiale Stripe: listen test-mode su outbound connection, secret CLI distinto da dashboard, nessun endpoint pubblico necessario.
- **Orchestrator finding:** Profilo effettivo console-compose 20261028, base project-skills 20261027 più override gateway/console, PostgreSQL/PgBouncer già esistenti. PHP usa Main e vendor read-only ma dotenv vuoto; Go/console sono immagini congelate vecchie. Il root .env non alimenta questa demo. Occorre un file privato billing.secrets.env separato, senza toccare i segreti esistenti, e passaggio esplicito Compose. Cache database esistente evita di mescolare il replay store con Redis denylist. Default fuori demo restano OFF.
- **Independently verified facts:** ChezMoi exit 0, feature HEAD 255867e e remoto della feature già aggiornato, otto container demo healthy. Worktree codebase precedente preservato, status ignorato registrato. Nessun valore segreto letto o stampato. Il wrapper e tutti gli overlay correnti sono stati letti integralmente dal leader; il profilo base 20261022 è obsoleto e non va usato per ricreare l'ambiente.
- **Decision and impact:** Consentita soltanto attivazione locale test-mode data-preserving, senza fondi assegnati o provider live. Nuovo delta minimo di configurazione, tests e profilo privato, no nuove migration o API. Backup console_demo e filesystem, nessun pending turno prima della quiescenza, confronto dei dati preesistenti e permessi Go invariati. Nessun ambiente Docker viene migrato a Podman per preferenza.
- **Next action:** Writer separati per configurazione repo, chiarimento documentale e tooling privato; nessuna promozione fino a contenuto verificato e gate.

#### Checkpoint 2026-10-30: verifiche indipendenti e quality pre-promozione

- **Event:** Preparazione verificata, primo quality respinto prima di qualsiasi stop o DDL sulla demo; correzioni limitate al profilo operativo.
- **Planner prediction:** La fase 6 richiede preservazione e gate prima della promozione, non un verde derivato dai soli claim.
- **Subagent claims:** Config hook e overlay pronti; writer corregge healthcheck mancanti dei worker, loader PHP necessario per file capability, Composer offline e recovery, impronte dell'intero contenuto e reload con dati finanziari non vuoti. La prima review quality identifica ancora un post-DDL che tenta exec sul PHP fermato e una allowlist inventario che rifiuta i due worker.
- **Orchestrator finding:** Entrambi i blocker sono reali nella sequenza letta e vengono corretti prima dell'esecuzione. Pending post-DDL ora legge tutte le migration tramite PostgreSQL, inventario distingue baseline otto e runtime dieci, immagini legate alle revision/export label, journal incompleto non sovrascritto, readiness reale obbligatoria. Nessun cambio a prezzi, API, schema o dati utente. Source mapping non equivale a uno smoke HTTP autenticato: tale limite resta esplicito.
- **Independently verified facts:** Parent: helper 129 PASS ripetuti con coverage 3019/3546, 85,14%; Pest 289 PASS e 2894 asserzioni su PostgreSQL 18 testing/source-v32, incluso nuovo test configurazione; Pint 1305 PASS; tre package Go billing/gateway/chat con race PASS offline Podman senza credenziali. Build root Make delle due immagini billing PASS, tag separati e vecchi tag preservati. Primo Go tentato su immagine senza CGO respinto prima dei test, rieseguito con immagine race cached e CGO abilitato. Preflight PHP iniziale su DB privato vuoto non aveva migrations table: applicate migration esclusivamente su testing, poi test verdi. Nessuno di questi tentativi tocca la demo.
- **Decision and impact:** Quality v1 FAIL e security v1 PASS, manifest a5ffd13f5d01e21236f035408dee97669d315f869062841036b40448ebd0be17. Cursore non avanzato. Due correzioni bloccanti e advisory preservati; niente rollback di schema, reset, seed o modifica delle credenziali. Dati demo ancora 53 tabelle/3112 righe e filesystem 8/5, backup privati e hash di contenuto verificati; otto servizi originali ancora attivi.
- **Next action:** Riesame del pacchetto v2 coerente e congelato, poi sola promozione approvata e postflight reale. Stripe Tax/credenziali non fornite, nessun login/tunnel o pagamento eseguito.

#### Checkpoint 2026-10-30: gate correttivi superati e promozione autorizzata

- **Event:** Cursore quality avanzato sul solo nuovo delta corretto, prima della promozione reale.
- **Planner prediction:** Nessuno stop o DDL demo prima di test e giudizi indipendenti; medesima configurazione sottoposta a review ed esecuzione.
- **Subagent claims:** Quality-gate-a PASS e security-review-specialist-a PASS in risposta inline, strict read-only; entrambi verificano SHA di 38 file correnti e delle copie congelate. Nessun loro file autoriale o test live viene inventato.
- **Orchestrator finding:** Correzioni complete e circoscritte al profilo, quattro file repository byte-identici alla prima review. I limiti HTTP autenticati restano dichiarati. Coverage aggregata misura tutto il codice privato aggiunto in questa fase, non pretende un minimo per ogni singolo modulo. La source mapping non è un test eseguito: fa fede il log Go race reale.
- **Independently verified facts:** Pacchetto v2 manifest 9d924b6d0cdb64d17b6d531b778f2b0ab73c27a1c8c146da0c09ff9813375b09, 38 copie congelate 0400 e sorgenti corrispondenti; 129 test helper e coverage 85,14%, Pest 289/2894, Pint 1305 e tre package Go race PASS già eseguiti dal parent. Gate runtime di preparazione ready true, pagamenti configurati false. Nessuna migration demo, worker persistente o sostituzione vendor ancora effettuata.
- **Decision and impact:** Accettata esecuzione di `demo-billing-activate` con approvazione esplicita da CLI, solo sul progetto locale corretto e con writer backend unico. Consentiti due DDL già recensiti, vendor da lock offline e tre consumer più due worker; vietati nuovi grant Go, reset/seed, cambio credenziali, fondi gratuiti e pagamenti. Eventuali errori vengono riferiti con journal e recovery, non corretti silenziosamente in produzione.
- **Next action:** Eseguire la promozione, poi verifica indipendente dei fatti runtime e cleanup del progetto testing separato. Carta/login Stripe/tunnel/pagamento non fanno parte dell'esecuzione autorizzata.

#### Checkpoint 2026-10-30T23:29:14+01:00: credito demo attivo e verificato

- **Event:** Fase 6 completata, run 69c3a59718c7ec4a in stato complete senza failure; verifiche parent reali superate.
- **Planner prediction:** Il rollout deve essere separato dal codice, preservare i dati e non creare credito o pagamenti impliciti.
- **Subagent claims:** Writer operativo c conclude il resume senza DDL aggiuntivo, con dieci health e dipendenze demo dedicate. Le precedenti prove fallite rimangono nei journal e backup, non cancellate.
- **Orchestrator finding:** Due ostacoli reali rendevano insufficiente il primo verde: cache Composer incompleta e vendor host root-owned. Riutilizzato l'artifact di dipendenze già verificato contro il lock approvato, montato read-only solo nella demo; nessun sudo/chown o modifica al vendor host. Corretto anche il passaggio del journal completo nel preflight. I test lasciavano eseguire una recovery non isolata e sovrascrivevano evidenza: introdotti guard globali sui subprocess e impronte dei file operativi, con copie mock messe in quarantena. Tre consumer risultavano ricreati con vecchie immagini; identità dei cinque servizi fondamentali e configurazione equivalente sono state verificate nuovamente, senza inventare una recovery mai avvenuta.
- **Independently verified facts:** Parent esegue i 209 test guarded e coverage 86,84%, il preflight esatto Driver live, poi dopo il resume esegue `demo-billing-verify` e `demo-billing-readiness`: PASS. Dieci container healthy; billing_enabled e go_billing_enabled true, cache e queue database, HMAC match true, livemode false, payments_configured false. I tre bind vendor puntano a runtime-vendor e RW false. Host vendor 172 pacchetti invariato, artifact demo 173 esatti dal lock con SDK 22.1.0; 18 versioni preesistenti sincronizzate, solo Stripe aggiunto, nessun downgrade. Schema billing dieci tabelle vuote, grant Go invariati 52/12 e zero money, dati iniziali più un solo auth.login umano preservati con prova del prefisso audit. Testing PHP separato rimosso con zero container e volumi; i dieci servizi richiesti restano attivi.
- **Decision and impact:** Quality-a e security-b v5 PASS sul manifest 6c8d533488004d4a98e1044b6830c2b2ab0b6f0f91ba2620260e3fa2cbef17ef. Pacchetti precedenti, FAIL quality e recovery rimangono storici. Il primo PASS security v3 senza lettura dei file è stato respinto come prova insufficiente e sostituito dal fallback b read-only effettivo. Nessun test HTTP autenticato 402/SSE/Stop dichiarato: coperti dai test di regressione, non provati live senza credenziali. Nessun login Stripe, carta, provider o pagamento eseguito.
- **Next action:** Consegnare URL Credito, file privato Stripe, configurazione fiscale e comandi CLI/reload; nessun lavoro operativo residuo per il credito già attivo.

## Plan-variation ledger

### Variation V-001: pricing chiarito prima del codice

- **Baseline reference:** Ricerca 2026-10-29, ipotesi di FX non approvata.
- **Discovered evidence:** ENVAS-22 trovata e letta, poi conferma esplicita dell'utente 0,003 USD -> 0,003 EUR.
- **Decision:** Accettata parità numerica commerciale; nessun motore FX. La modifica documentale di A che inventava BCE è rifiutata, preservata come evidenza e ripulita da B.
- **Scope and downstream impact:** Nessuna exchange-rate table, API FX o dipendenza, costo originale resta tracciabile.
- **Approval:** Conferma utente presente prima di qualsiasi codice del prodotto.
- **Resolution:** Contratto C1 e autorità billing.

### Variation V-002: trasporto e verifica isolata

- **Baseline reference:** SDK Stripe ufficiale con trasporto simulabile e preferenza Podman.
- **Discovered evidence:** HttpIsolation intercetta Laravel Http, non il Curl client SDK; il client HTTP statico SDK non è adatto allo stato di worker longevo. Podman esegue scaffolder e Go offline ma l'attach console restituisce due volte HTTP 500 prima dei comandi.
- **Decision:** SDK 22.1.0 ufficiale per firme webhook; REST Laravel Http con Stripe-Version Endive e fakes globali, nessuno stato SDK mutabile condiviso. Console passa al profilo Docker con immagini già cached e preserva UID non-root, cap zero, no-new-privileges, root readonly e network none. Go PG usa la rete interna Docker del database privato, senza esporre porte.
- **Scope and downstream impact:** Solo scelta tecnica e tooling di verifica, nessuna tariffa, imposta, interfaccia, autorizzazione o isolamento indebolito. Default finanziari rimangono disattivati.
- **Approval:** Entro il requisito implementativo approvato, nessuna nuova azione commerciale o produzione.
- **Resolution:** DRC chiarito, profili e prove raw conservati, tutti i test e i gate superati.

### Variation V-003: attivazione demo richiesta dopo la consegna

- **Baseline reference:** Fasi 1-5 e precedente closure: nessun rollout demo implicito.
- **Discovered evidence:** L'utente richiede ora esplicitamente l'attivazione e la configurazione Stripe/webhook. Demo corrente ha dati e credenziali persistenti, flags PHP non configurabili per deployment e consumer vecchi.
- **Decision:** Accettare la fase 6 separata, con clausola normativa test-mode, default globali OFF, backup e preservazione. Nessuna ricarica, saldo omaggio, reset o account Stripe reale.
- **Scope and downstream impact:** Due configurazioni PHP con hook ambiente, mapping Compose esplicito, test di configurazione, nuovo overlay privato e procedure guardate di backup/build/migrate/promote/reload; documentazione delle variabili demo e di Stripe CLI.
- **Approval:** «attivalo sulla demo» e richiesta delle variabili/tunnel sono approvazione esplicita. Commit/push, pagamenti reali e login Stripe restano non autorizzati.
- **Resolution:** In progress; la precedente closure resta evidenza storica del code-only, non prova del nuovo rollout.

### Variation V-004: dipendenze private e ripresa senza DDL

- **Baseline reference:** Fase 6, attivazione data-preserving dopo backup e gate.
- **Discovered evidence:** Il primo tentativo applica i due DDL ma Composer offline non trova Symfony; una successiva promozione del vendor host root-owned fallisce per permessi. Recovery preserva dati e vecchie immagini. Un login umano aggiunge una sola riga audit legittima durante l'attesa.
- **Decision:** Nessun aumento di privilegi o reset: artifact dipendenze già verificato dal lock, mount read-only privato, resume con zero DDL e catena di journal/recovery validata. Baseline immutabile con prova separata del solo append auth.login, non cancellazione o esclusione generica dell'audit.
- **Scope and downstream impact:** Solo profilo e harness privati, due config hook e test già verificati, guida aggiornata. Vendor host immutato; cinque foundation invariati, tre consumer e due worker gestiti dal profilo nuovo.
- **Approval:** Attivazione demo esplicita dell'utente, nessuna variazione economica o nuova azione commerciale. Pagamenti reali e pubblicazione restano non autorizzati.
- **Resolution:** Run 69c3a59718c7ec4a e checkpoint parent delle 23:29; credito attivo, Stripe ancora non configurato.

## Closure evidence

### Final outcome

Credito aziendale EUR, limiti progetto e key con reset o lifetime, ricariche e autoricarica Stripe, due eventi ATP v3, quindici endpoint e console consegnati nel worktree locale approvato. Due migration incrementali solo schema; nessun credito o consumo storico importato. Nessuna modifica a `.env.example` o ai valori reali, nessuna attivazione demo, commit, push o PR. La gestione resta off per default finché l'operatore configura e attiva esplicitamente il deployment.

### Quality and security evidence

- **Quality:** PASS focused del fallback b sul pacchetto final-v3, manifest 10b062d16527e2672fe54622d68d57244be124175a4db8391254013aa92286c7 e rule pack f486b7cb217450f8517d366d5a98254b7c4e3f2397ce27b3b2ed5692174927ef. Report inline persistito dal leader in cache, SHA-256 8f1141f55302b41769212622cdad77c2e06b61b15f36650a510e9dc8b164430a. La precedente finding FAIL resta nell'audit.
- **Security:** PASS focused statico del fallback b su correction-v2, manifest 84cd0c90d4c6c5261ce3e19acd3598e7cc976552db59e2bbd49cc9f77377444b. Report inline persistito dal leader, SHA-256 a041c1dad2f6025be21a0d8d52e4e1fb6cf385f71ee97848b30deba27f24c448. Nessun pentest live o garanzia globale: valutata la superficie del delta. Successivi catalogo OpenAPI e testo di stato sono non eseguibili e verificati staticamente.
- **Test e coverage:** numeri e metodi nel checkpoint finale; tutti i delta mappati verdi, copertura nell'intervallo richiesto, endpoint almeno 90%. Raw Clover, profili Go/race/PG, Istanbul e HTML archiviati prima del cleanup. Configurazione, documentazione e lock generato: test eseguibili/coverage N/A, verificate staticamente o dalla suite contratti.
- **Browser:** BrowserUse NotConnected; fallback Chromium cached realmente eseguito con fixture privata offline, 43 assert e quattro PNG letti dal leader. La nuova azione di disattivazione è coperta dai 120 test Playwright finali. Nessuna navigazione checkout confermata, carta salvata o chiamata Stripe reale; contatori paid e outbound zero.
- **Limiti dichiarati:** test provider live non autorizzati; due soli test PostgreSQL opt-in selezionati oltre alle suite Go standard, non tutta la matrice PG. Script edge controllato con bash -n e regola interna esistente letta; nessuna modifica runtime Caddy. Markdownlint non disponibile offline: controlli strutturali, link relativi, whitespace e git diff --check eseguiti. Uno skip Pest opt-in preesistente, nessun nuovo test saltato per rendere verde il delta.
- **Risorse e continuità:** zero risorse test attive o volumi/network residui, preview fermata. Demo otto health invariati. File preesistenti preservati e sorgente eseguibile allineata alle snapshot; unica successiva differenza AGENTS è testo dello stato della verifica, non regole o codice.

### Operation record

[Audit dell'implementazione del credito aziendale](../operations/2026-10-30-company-credit-billing.md). Commento di consegna ENVAS-22 `7-459`, con riferimenti alle quindici issue endpoint ENVAS-86..ENVAS-100, senza cambio di stato o pubblicazione. Questo piano conserva la baseline e il ledger; l'operation ne riassume il risultato senza sostituire le prove.
