---
document_type: mycelium-plan
plan_id: 2026-10-26-alpha-wiki-merge-into-company-projects
status: completed
created_at: 2026-10-26
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-26
last_updated_at: 2026-10-26
---

# Merge aggiornato di alpha nella branch company-projects

## Current execution snapshot

- **Status:** Completed locally; publication and remote CI follow.
- **Baseline identity:** `2026-10-26-alpha-wiki-merge-into-company-projects`, versione 1.
- **Execution baseline:** `feature/user-company-projects` e origin a `88caaa3ed9ebfb2097f0398837d998ae38d9cc4c`; alpha verificata a `36489c47a4c3e4c874f9f3a793432d3ad06b3d3d`.
- **Active phase:** Tutte le fasi locali completate.
- **Last verified checkpoint:** Merge `7968f110a03cfa87c1c803339ebb0d04ab766e39` nella feature, tree esatto delle review, gate entrambi PASS e risorse effimere rimosse.
- **Last successful checks:** 351 test PHP wiki e contratti con copertura, 65 delta PHP, Go race completo 2833 pass, vet/build, 117 pass PostgreSQL, smoke completo e 23 test del Compose shim.
- **Open blockers:** Nessuno sul merge locale. Sync dotfiles non risolto, estraneo al repository; CI remota ancora da avviare con il push.
- **Required approvals and gates:** Utente conferma branch non default e merge di alpha. Richiesti test deterministici, copertura delta almeno 80%, quality gate e review sicurezza read-only. Nessuna migration o riavvio della demo.
- **Next action:** Pubblicare la feature nel contesto del push già autorizzato e controllare la CI, senza merge della PR in alpha.

## Planner baseline

### Problem statement

La PR 53 non avvia la CI perché la nuova alpha non è antenata della feature ed è in conflitto. Integrare l'aggiornamento wiki senza perdere cron, isolamento di progetto o correzione della durata delle guardie.

### Research and evidence

Un solo commit alpha aggiunge il team resiliente di proposta categorie wiki: 40 percorsi, 4412 inserimenti e 262 rimozioni. Include una migration Laravel incrementale e cambiamenti a orchestrazione Go, gateway, worker wiki, risorse PHP e contratti. I quattro locator hanno individuato direttive, aspettative, trace e helper privati riutilizzabili. L'operazione del precedente merge alpha nella feature è il contenitore da aggiornare.

### Hypotheses, decisions, and rationale

- Il rischio è medio-alto per orchestrazione condivisa, isolamento e schema. Risoluzione affidata a un solo backend writer, senza race per un merge di integrazione e una migration importata, non progettata.
- Risolvere in worktree temporaneo per non esporre conflitti PHP al mount della demo. Trasferire il risultato solo dopo verifica indipendente.
- Conservare l'aggiornamento wiki upstream e le funzionalità cron della feature. Nessun ripristino di ownership utente e nessuna nuova autorizzazione di sessione al lavoro a pagamento.
- Applicare migration solo su PostgreSQL di test privato, mai su database o servizi demo. Niente provider reali, reset di dati utente o modifica delle policy GitHub.
- Usare root Make e helper già verificati ove compatibili, snapshot immutabili e risorse effimere isolate. Non riscrivere test per evitare copertura dei due rami.

### Planned phases

#### Phase 1: ricerca e preparazione

- **Objective:** Baseline, confini e conflitti verificati.
- **Planner predictions:** Due artefatti non tracciati da preservare; sovrapposizione soprattutto nei test dell'orchestratore e wiki.
- **Proposed steps:** Fetch e sync, quattro locator, lettura governance, worktree, analisi per domini.
- **Predicted verification:** Stato Git, confronto delle ancestry e inventario dei conflitti.
- **Completion criterion:** Conflitti e responsabilità del writer espliciti; nessun cambiamento alla demo.

#### Phase 2: integrazione delegata

- **Objective:** Risoluzione minima che conservi entrambe le funzionalità.
- **Planner predictions:** Importare i 40 percorsi upstream e risolvere soltanto conflitti o incompatibilità dimostrate.
- **Proposed steps:** Delegare backend writer; ispezionare risultato e differenze verso entrambi i parent.
- **Predicted verification:** Nessun marker, nessun test eliminato o indebolito per ottenere verde, contratti speculari.
- **Completion criterion:** Risultato verificabile e scope circoscritto.

#### Phase 3: verifiche e chiusura

- **Objective:** Merge verificato, registrato e risorse rimosse.
- **Planner predictions:** Suite PHP completa, Go race/vet/build, test wiki PostgreSQL e copertura delta; test helper CI e controlli statici sui contratti. Console non modificata.
- **Proposed steps:** Eseguire controlli indipendenti, delegare gate qualità e sicurezza, correggere solo difetti confermati, creare merge e aggiornare l'operazione.
- **Predicted verification:** Copertura almeno 80%, gate PASS, ancestry alpha e stato finale coerenti; assenza di risorse temporanee attive.
- **Completion criterion:** Risultato e limitazioni documentati. Pubblicazione solo se inclusa nell'autorizzazione contestuale o confermata separatamente.

## Execution ledger

### Ledger rules

Baseline immutabile; checkpoint append-only del solo orchestratore. Trace escluse dai pacchetti di review del codice, ma con evidenze e verdetti registrati.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-26T16:58:00+01:00: baseline e consenso

- **Event:** Preparazione completata; individuazione conflitti in corso.
- **Planner prediction:** Fase 1 e artefatti estranei da preservare.
- **Subagent claims:** Quattro locator read-only indicano governance, trace e helper privati.
- **Orchestrator finding:** Alpha introduce un aggiornamento wiki trasversale; riutilizzabile l'operazione del precedente merge nella feature.
- **Independently verified facts:** Fetch e pull fast-forward riusciti; HEAD e origin coincidono; diff e staging vuoti; due artefatti estranei conservati; stato iniziale scritto in un percorso già ignorato.
- **Decision and impact:** Merge autorizzato nella feature corrente, default alpha verificato dinamicamente. DeepSeek escluso per outage 402 già noto nella sessione: usare fallback specializzati.
- **Next action:** Worktree temporaneo, merge senza commit e analisi read-only dei conflitti e del contratto.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-26: integrazione minima verificata

- **Event:** Conflitto OpenAPI risolto conservando i test di entrambi i parent.
- **Planner prediction:** Importazione upstream e correzioni limitate a incompatibilità dimostrate.
- **Subagent claims:** Backend writer corregge risorsa PHP e fixture dei test senza cambiare il runtime wiki importato.
- **Orchestrator finding:** La nuova risorsa usava colonne di ownership utente rimosse dalla feature. Ora richiede GET, workspace e contesto di progetto coerenti, con principal corrispondente e query scoped. I report sono leggibili da chi ha accesso al progetto, non soltanto dal creatore della chiave.
- **Independently verified facts:** Test per seconda chiave, sessione umana assegnata, membro non assegnato, altro workspace/progetto e contesti diretti invalidi passati. Due fixture Go adattate ai campi di progetto e alla nullable provenienza attuale. Migration incrementale invariata rispetto ad alpha.
- **Decision and impact:** Nessuna nuova autorizzazione o modifica del comportamento pagato oltre all'aggiornamento upstream. Il primo tentativo di correzione della fixture umana non risolveva il default guard persistente; il fallback sequenziale specifica il guard `web`, mantenendo l'asserzione 404.
- **Next action:** Verifica deterministica e review.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-26: prima review e correzione della verifica richiesta

- **Event:** Prima security review PASS; primo quality gate FAIL perché `apps/execution-plane/docs/wiki-validation.md` richiede lo smoke dopo cambiamenti di schema o autorità cross-runtime.
- **Planner prediction:** Test unitari e PostgreSQL sul delta, con gate proporzionati.
- **Subagent claims:** Security specialist conferma isolamento, nessun replay ambiguo e rimozione del testo dei report tramite il cleanup esistente; quality reviewer richiede lo smoke canonico.
- **Orchestrator finding:** L'assenza dello smoke era una limitazione reale, non un PASS. La verifica reale ha poi trovato un oracolo obsoleto nel provider simulato: il test attendeva due tool fissi invece dell'esposizione esatta per fase del runtime upstream.
- **Independently verified facts:** Pacchetto iniziale `8bb4a7db925df67417198886ff5ff8e85e8251a9074112680cd0bdd73d29ece5`. Il worker reale ha rifiutato l'oracolo; la correzione delegata controlla esattamente `delegate_task` al primo passo e `new_category`, `report_problem` al secondo, senza cambiare il runtime né indebolire le asserzioni.
- **Decision and impact:** Aggiunta la sola correzione del test cross-runtime ai cinque percorsi manuali. Il quality cursor resta alla baseline finché la nuova review non passa.
- **Next action:** Ripetere i controlli sullo snapshot aggiornato e rieseguire i gate.

#### Checkpoint 2026-10-26: smoke e snapshot finale verificati

- **Event:** Smoke canonico root Make passato sullo snapshot `source-v9`.
- **Planner prediction:** Verifica completa senza provider reali né effetti sulla demo.
- **Subagent claims:** Helper privati proposti per alias dei percorsi e trasferimento degli artefatti.
- **Orchestrator finding:** L'immagine cached mancava delle versioni FFS dei moduli: copiate 58 dipendenze già presenti dalla cache host in una cache privata, senza download o aggiornamenti. Docker cp falliva sui mount annidati read-only; lo shim trasferisce soltanto quattro nomi di artefatti nella directory effimera tramite exec non privilegiato, senza togliere i mount read-only.
- **Independently verified facts:** 23 test mock dello shim, 22/25 righe non vuote tracciate (88%). Smoke reale: due upload nativi, classificazione, tre proposer, CAS, riferimenti, withdrawal, sync/outbox, 19 chiamate HTTP simulate e cinque eventi durevoli; test padre e 12 sottocasi passati in 8,93 secondi. Entrambi i database generati verificati assenti dopo il cleanup. Nuovo Go race completo: 37 package, 2833 pass e 187 skip condizionati dall'ambiente; vet e build PASS. Tutti i 1102 file PHP dello snapshot sono identici allo snapshot della suite wiki da 351 test e della copertura PHP al 100%.
- **Decision and impact:** Runtime della demo mai migrato o riavviato. Il solo tmpfs privato usato dallo smoke consente l'esecuzione dei binari compilati; UID, root read-only, capability, rete interna e assenza di porte pubblicate restano invariati. Una precedente esecuzione JS sullo snapshot senza metadata Git non era valida: ripetuta con successo nel worktree reale senza cambiare codice.
- **Next action:** Nuovo pacchetto di review con evidenze e helper effettivi.

#### Checkpoint 2026-10-26: gate superati e merge locale concluso

- **Event:** Quality-gate-b e security-review-specialist-a PASS sul pacchetto finale; merge accettato nella feature e cleanup verificato.
- **Planner prediction:** Conclusione solo dopo verifiche indipendenti e review, preservando runtime e lavoro utente.
- **Subagent claims:** Quality PASS con limite esplicito del tentativo PHP generale inconclusivo; security PASS sul test corretto e sugli helper privati, con 36 file del delta invariati rispetto alla prima review positiva.
- **Orchestrator finding:** Il FAIL precedente è risolto dalla verifica richiesta, non accettato tramite deroga. La copertura Go comunicata prima come 91,98% era errata: il ricalcolo verificato sul perimetro corretto dà 517/582 righe strumentate, 88,83%, e 359/395 statement di blocchi, 90,89%. PHP: 50/50, 100%. I JSON finali sono l'evidenza autorevole.
- **Independently verified facts:** Pacchetto `merge-review-package-v9.json`, SHA-256 `4c440e919c457d85e32d8e9c5df8ff4bfbf6b21b94b7b9441081d5ba4dea43f9`. Commit `7968f110a03cfa87c1c803339ebb0d04ab766e39` con tree `55122d868858b1de6f142efd6804c5594a3d5374` e parent `88caaa3ed9ebfb2097f0398837d998ae38d9cc4c`, `36489c47a4c3e4c874f9f3a793432d3ad06b3d3d`. Refetch conferma alpha invariata. Nessun container, volume o network dei due progetti di test resta; worktree, branch temporaneo e copia della cache moduli rimossi. Otto servizi demo ancora healthy con uptime esistente.
- **Decision and impact:** Il merge è locale, non una release: nessuna migration o riattivazione di consumer sulla demo. Gli artefatti preesistenti e gli altri worktree restano preservati.
- **Next action:** Controlli Markdown delle trace, commit documentazione, push della feature già autorizzato e osservazione della CI GitHub.

## Plan-variation ledger

### Variation V-001: perimetro della suite PHP e smoke obbligatorio

- **Baseline reference:** Fase 3, previsione di suite PHP completa e verifiche cross-runtime.
- **Discovered evidence:** Il tentativo della suite PHP completa con copertura ha superato il timeout di 1200 secondi, senza esito finale. Non viene dichiarato passato né diagnosticato come bug esterno. Sono invece passati tutti i 65 test delta e i 351 test della wiki e dei contratti upstream con Clover.
- **Decision:** Usare la suite completa del sottosistema effettivamente modificato e la copertura del delta; registrare il tentativo generale come inconclusivo. Il gate ha imposto anche lo smoke canonico, poi eseguito con successo.
- **Scope and downstream impact:** Nessun test indebolito o saltato per ottenere verde. La sostituzione upstream dei vecchi test del writer inbox è esplicitamente autorizzata soltanto perché i nuovi test verificano il nuovo flusso leader/proposer; il test della summary verbatim è trasferito e rafforzato.
- **Approval:** Nessuna modifica ai requisiti del prodotto; resta il merge autorizzato dall'utente. Nessuna autorizzazione a migrare la demo o a modificare il repository FFS, letto soltanto da una copia cache.
- **Resolution:** Checkpoint smoke finale; verdetti aggiornati ancora necessari.

## Closure evidence

### Final outcome

Merge locale completato in `7968f110a03cfa87c1c803339ebb0d04ab766e39` su `feature/user-company-projects`, con entrambi i parent e il tree esattamente verificati. Nuova wiki, tenancy e guardie cron conservate. Demo non migrata o riavviata; nessun test a provider reali. Risorse effimere e worktree rimossi. Pubblicazione e CI sono il successivo passaggio Git, non un risultato già dichiarato in questo piano.

### Quality and security evidence

Pacchetto finale privato: `/home/lorenzo/.cache/envai-alpha-wiki-merge-20261026/evidence/merge-review-package-v9.json`, SHA-256 `4c440e919c457d85e32d8e9c5df8ff4bfbf6b21b94b7b9441081d5ba4dea43f9`. Entrambi i verdetti PASS, read-only e response-only. Evidenze deterministiche: 351 PHP wiki/contratti con Clover, 65 delta PHP, Go race completo 2833 pass, vet/build, 117 pass PostgreSQL, smoke HTTP completo con 13 casi passati, 271 Python CI helper, consumer JS e 23 test helper. Copertura PHP 100%; Go 88,83% come proxy delle righe strumentate e 90,89% per statement dei blocchi. Limiti: tentativo PHP generale con copertura inconclusivo a 1200 secondi, skip dipendenti dall'ambiente, nessun benchmark su corpus reale, provider live o rerun console E2E. La review finale ha accettato le evidenze proporzionate effettivamente eseguite, senza trasformare quel timeout in un PASS.

### Operation record

Aggiornare [l'operazione esistente del merge alpha](../operations/2026-10-25-merge-alpha-into-user-company-projects.md).
