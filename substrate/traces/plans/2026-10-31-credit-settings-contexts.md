---
document_type: mycelium-plan
plan_id: 2026-10-31-credit-settings-contexts
status: completed
created_at: 2026-10-31
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-31
last_updated_at: 2026-10-31
---

# Credito nelle impostazioni del contesto corretto

## Current execution snapshot

- **Status:** Completed, entrambe le fasi verificate e demo aggiornata.
- **Baseline identity:** 2026-10-31-credit-settings-contexts, versione 1, baseline planner preservata.
- **Execution baseline:** Feature branch approvata invariata, HEAD 255867e; console precedente identificata dal manifest 832241f955b7123b8c1c2d12862968bad83239cbaea8ac582ba8a5ebc80cc7a4.
- **Active phase:** Nessuna, consegna e cleanup conclusi.
- **Last verified checkpoint:** 2026-10-31T14:32+01:00: dieci servizi healthy, tre route servite identiche all'export, 42 file recensiti senza drift, risorse test rimosse.
- **Last successful checks:** Sei target console, 1470 unit, 129 browser, 220 Pest/2032 assertion, Pint 1305; quality-a e security-a PASS.
- **Open blockers:** Nessuno. Il credito provider è stato ripristinato dall'utente senza modificare configurazioni degli agenti.
- **Required approvals and gates:** Richiesta, branch e consegna demo approvate; test e review richieste completati. Nessun pagamento reale o emissione di una chiave reale per QA.
- **Next action:** Nessuna implementazione residua; l'utente può ricaricare la console.

## Planner baseline

### Problem statement

Separare tre contesti: limite API key nel dialog di creazione, limite progetto nelle sue impostazioni generali e fatturazione nelle impostazioni aziendali. Mantenere italiano, EUR e compattezza della UI già approvata. Non introdurre owner personali, BYOK, nuovi ruoli o CRUD aziendale.

### Research and evidence

- Screenshot locale de992c39-Screenshot_2026-10-31_alle_09.31.06.png letto dal leader.
- StoreApiKeyAction e StoreApiKeyRequest creano oggi una chiave senza limite iniziale; ApiKeyService restituisce token una sola volta.
- SpendLimitService applica limiti con transazione separata e autorizzazione finanziaria amministrativa. Creazione chiavi resta disponibile anche agli utenti assegnati, senza conferire loro gestione dei tetti.
- Console: create-api-key-form, api-keys-manager e service/schema/form-state; shell-nav, shell-sidebar, context-selectors, ManagementShell e ProjectProvider. Nessuna route settings presente; projectScoped=false è già disponibile per pagine aziendali senza progetto.
- Billing DRC/EXP e tenancy mantengono caps progetto e key distinti dal wallet, nessun reset del consumo pregresso, nessuna ricarica gratuita e nessun token in cache/storage/URL/log.
- La [precedente semplificazione UI](2026-10-31-billing-console-simplification.md) fornisce verifiche console e promozione locale console-only riutilizzabili con nuovi artifact/tag, senza sovrascrivere export e rollback esistenti.

### Hypotheses, decisions, and rationale

Preferire riuso di editor, validatori e endpoint esistenti. Valutare creazione atomica chiave con limite sul server per evitare emissione con budget richiesto non salvato. Una composizione POST chiave più PUT limite non è atomica: richiede token non rivelato fino alla conferma e cleanup della sola chiave nuova, con stato incerto esplicito quando la revoca fallisce. Non scegliere quest'ultima soltanto per evitare una review non disponibile.

La navigazione deve distinguere scope aziendale e progetto, mantenere i permessi attuali e non trasformare le impostazioni finanziarie in gestione aziende/membri. Conservare un accesso compatibile dai vecchi bookmark e la gestione dei limiti delle chiavi esistenti.

### Planned phases

#### Phase 1: creazione chiave con limite

- **Objective:** Definire ed eseguire un flusso sicuro, con limite e reset configurabili prima della rivelazione del token.
- **Planner predictions:** Form/service/test chiavi e, se necessario, richiesta/action esistente più contratti; nessuna nuova migration o endpoint richiesti.
- **Proposed steps:** Congelare scelta transazionale e contratto, applicare gate admin-only per tetti, mantenere scadenze e rivelazione effimera, testare errori/rollback/scope e cap zero/assente/calendario.
- **Predicted verification:** Suite API key e billing isolate, coverage almeno 80% e almeno 90% per endpoint PHP modificato, quality e focused security sul delta credenziale.
- **Completion criterion:** Nessuna elevazione di diritti, perdita del token o successo fittizio con limite non applicato.

#### Phase 2: impostazioni e consegna

- **Objective:** Spostare UI e navigazione nei contesti richiesti.
- **Planner predictions:** Nuove pagine frontend settings, riuso editor limiti, fatturazione aziendale indipendente dalla selezione progetto; nessuna nuova funzione aziendale.
- **Proposed steps:** Impostazioni progetto con cap generale, impostazioni company con fatturazione, rimozione dei cap dalla pagina fatturazione, percorsi compatibili e modifica dei limiti delle chiavi esistenti; verifica visuale e rollout ristretto.
- **Predicted verification:** Sei target root console, browser fixture desktop/mobile e focus, permessi/scope, artifact nuovi e conservazione degli altri servizi della demo.
- **Completion criterion:** UI completa e recensita, test e coverage conformi, nessuna modifica a dati, segreti, ruoli o spesa durante QA.

## Execution ledger

### Ledger rules

Baseline immutabile e checkpoint append-only; claim distinti da verifiche del leader. Nessuna implementazione prima di rimuovere il blocco corrente.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-31: ricerca completata, provider bloccante

- **Event:** Ricerca completata con fallback diretti dopo HTTP 402 dei primari.
- **Planner prediction:** Il flusso iniziale deve preservare limite e segreto; la posizione del form non basta a garantire atomicità.
- **Subagent claims:** Locator-b e analyzer-b confermano fonti, gap di settings e separazione POST/PUT; composizione frontend condizionatamente conforme ma non atomica, con rischio di cleanup incerto.
- **Orchestrator finding:** Sorgenti letti confermano tali gap. I due reviewer di sicurezza attuali sono instradati su OpenRouter, il provider che ha restituito Insufficient credits. Nessun cambio modello o ruolo viene usato per eludere il gate.
- **Independently verified facts:** ChezMoi/pull exit 0, branch invariata e già autorizzata, screenshot e codice letti. Nessun codice, contratto o servizio modificato; solo trace di stato e piano.
- **Decision and impact:** Bloccare prima di produrre un nuovo flusso credenziale non recensibile. Questo credito provider è distinto dal wallet finanziario della demo.
- **Next action:** Ripristinare credito/provider di review, verificare disponibilità e riprendere dalla scelta del contratto.

#### Checkpoint 2026-10-31T11:25+01:00: ripresa e scelta atomica

- **Event:** L'utente conferma la ricarica del provider e chiede di procedere.
- **Planner prediction:** Valutare creazione atomica per impedire un successo senza limite salvato.
- **Subagent claims:** Pattern-finder-a conferma riuso di DB::transaction e BillingLedger; i writer primari risultano nuovamente disponibili.
- **Orchestrator finding:** Un solo writer backend è sufficiente per la modifica circoscritta; frontend chiavi e impostazioni hanno ownership distinta. Nessuna race o nuova dipendenza.
- **Independently verified facts:** ChezMoi exit 0, pull senza aggiornamenti, branch e HEAD invariati; riletti sorgenti e piano bloccato. Il manifest console precedente permette di distinguere 26 file cambiati e 11 nuovi da 260 invariati.
- **Decision and impact:** POST chiave con spend_limit opzionale nella stessa transazione. Campo omesso preserva la creazione degli utenti assegnati; cap presente usa la policy amministrativa esistente.
- **Next action:** Implementazione delegata, verifica combinata indipendente e focused review sul flusso credenziale.

#### Checkpoint 2026-10-31T14:12+01:00: API verificata e gate superati

- **Event:** Fase 1 completata con prove indipendenti.
- **Planner prediction:** Request/action esistenti, nessun endpoint o schema nuovo; test del rollback e dei permessi.
- **Subagent claims:** Backend-a aggiunge contratto opzionale e test; frontend-a aggiunge fieldset, validazione e dialog dei limiti esistenti. Backend-b prepara soltanto verifiche private.
- **Orchestrator finding:** Request con oggetti e chiavi ammesse, importi precisi, zero distinto da assenza. La transazione include chiave, cap e periodo; nessun token esce prima del commit. Il servizio di firma non memorizza una chiave rollbackata in cache.
- **Independently verified facts:** Parent esegue 220 Pest con 2032 assertion su PostgreSQL testing isolato dopo preflight, Pint su 1305 file e Clover Action 28/28 più Request 17/17 (100%). Un warning di cache Pest su vendor read-only e un riepilogo Xdebug generico non impediscono Clover valido, letto separatamente. I primi tentativi del runner erano bloccati da drift documentale e PCOV disabilitato; corretti solo i guard e l'invocazione privati, mantenendo rigidi isolamento e integrità per test/migration. Sei test specifici del helper passano, insieme a 78 test Bash e copertura logica 88.96%.
- **Decision and impact:** Quality-gate-a PASS e security-review-specialist-a PASS, entrambi read-only e response-only sul manifest 0313d9bb5a7a04e092fcc15a44c9fe60a236c54cf4b1b7e1576dcb3f62ccd106 (42 file). Advisory non bloccanti: fieldset disponibile anche quando billing è off, dove il server rifiuta e rollbacka; frequenza reset senza nuovo upper bound, come il servizio esistente. Nessuna modifica ai requisiti richiesta.
- **Next action:** Chiudere verifica visuale e promuovere solo la console.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-31T14:32+01:00: impostazioni consegnate e cleanup

- **Event:** Fase 2 completata sulla demo locale.
- **Planner prediction:** Impostazioni progetto e azienda separate, bookmark compatibili, nessun nuovo diritto o dato.
- **Subagent claims:** Frontend-c sposta cap progetto e fatturazione, conserva gli stati e i permessi; backend-b promuove e persiste soltanto il blocco console.
- **Orchestrator finding:** Letti componenti e diff: chiavi con limite alla creazione e dialog per cap esistenti; progetto su /settings/project con company/project; fatturazione su /settings/company/billing con sola company. Il bookmark /billing indirizza gli amministratori alla company e gli utenti ai limiti progetto. Nessuna gestione aziende/membri o BYOK.
- **Independently verified facts:** Parent esegue sei target root console: lint, format, TypeScript, 1470 unit, build e 129 Playwright. Copertura delle righe eseguibili di tutti i file UI production cambiati o nuovi: 412/417 (98.80%, superset conservativo, non spacciato per metrica changed-line-only); ogni componente nuovo è al 100%. Browser Use del leader verifica dark desktop 1440 e mobile 320, focus del dialog e nessun overflow; quattro PNG letti. Zero chiamate esterne, pagamenti, header auth e cookie; esattamente una creazione chiave mock, distinta dai contatori delle altre mutazioni. La fixture visuale non prova validazione server delle date: questa è coperta dalla suite PHP, inclusa la data futura rifiutata.
- **Decision and impact:** Immagine credit-settings-20261031, ID 378e1d560a65ecd75d0eed786dcd781ec5b760683b67464b412943c5ccd4766f; export f9a1863d11266f7afade811c807befc13facdbc4039408574ec2c3920afdd335. Nove container non-console identici per ID/image/mount/porte, dieci servizi healthy. Solo il blocco console canonico cambia, con backup e vecchia immagine conservati. Il codice PHP è già montato dal repository in read-only con opcache.validate_timestamps=1; il parent ne verifica hash, senza restart o migrazioni. Tre URL live restituiscono 200 e HTML byte-identico all'export. Rimosse tutte le risorse PostgreSQL test, volume e preview 4176; nessun listener 4175/4176 residuo.
- **Next action:** Chiusura documentale e risposta; nessun commit o push.

#### Checkpoint 2026-10-31: persistenza operativa verificata

- **Event:** Chiusura del piccolo delta di configurazione della persistenza.
- **Planner prediction:** Conservare soltanto il nuovo artifact console nel profilo, senza alterare gli altri servizi.
- **Subagent claims:** Quality-a supplementare PASS sul helper di persistenza e sul wrapper privati.
- **Orchestrator finding:** Il helper è identico al precedente già recensito salvo expected_version=credit-settings-20261031. Il nuovo valore è stato effettivamente eseguito; non si attribuisce nuova copertura a tutte le righe copiate.
- **Independently verified facts:** Persist report con struttura non-console invariata, backup e zero chiamate DB/wallet; gate di quattro flag conservato. Parent conferma risorse temporanee rimosse e sorgenti applicativi invariati.
- **Decision and impact:** Il cursor qualità include anche quest'ultimo delta operativo, con la singola assegnazione modificata coperta al 100% dall'esecuzione reale. Nessun ulteriore gate di sicurezza per il solo tag artifact.
- **Next action:** Risposta finale, nessun lavoro residuo.

## Plan-variation ledger

### Variation V-001: runner privato e codice PHP bind-mounted

- **Baseline reference:** Verifica isolata della fase 1 e rollout ristretto della fase 2.
- **Discovered evidence:** Il runner rifiuta cleanup dopo modifiche ai soli documenti e disabilita PCOV durante il test. Il backend demo monta già il repository e controlla i timestamp OPcache.
- **Decision:** Correggere soltanto cleanup e invocazione coverage privati, con sei test; appendere source-v2 senza sovrascrivere prove precedenti. Nessuna nuova copia o sostituzione del backend demo.
- **Scope and downstream impact:** Test/migrate/preflight mantengono i guard originali; down/dispose mantengono canonical path, Compose e ownership, senza dipendere dal contenuto documentale. Il rollout sostituisce soltanto console e persiste il suo blocco.
- **Approval:** Entro lo scope e i permessi esistenti, nessun cambiamento ai requisiti o nuovo diritto.
- **Resolution:** Checkpoint API e consegna, entrambi verificati.

## Closure evidence

### Final outcome

Implementato e attivo sulla demo locale, con dati e nove servizi non-console preservati. Nessun lavoro eseguibile residuo.

### Quality and security evidence

Quality-a PASS e security-a PASS sul manifest 0313d9bb5a7a04e092fcc15a44c9fe60a236c54cf4b1b7e1576dcb3f62ccd106; 42 hash ricontrollati dal leader dopo consegna. Risultati, warning e limiti nei checkpoint. Prove private sotto /home/lorenzo/.cache/envai-credit-settings-20261031/evidence/. Documentazione e artifact generati: test eseguibili e coverage N/A, controlli statici soltanto.

### Operation record

Aggiornata l'[operation credito](../operations/2026-10-30-company-credit-billing.md), mantenendo attivazione e precedente semplificazione come storia distinta.
