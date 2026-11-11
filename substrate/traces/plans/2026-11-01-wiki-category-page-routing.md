---
document_type: mycelium-plan
plan_id: 2026-11-01-wiki-category-page-routing
status: completed
created_at: 2026-11-01
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-01
last_updated_at: 2026-11-01
---

# Routing lineare delle categorie wiki per pagine

## Current execution snapshot

- **Status:** Completato; verifiche, qualità e sicurezza PASS.
- **Baseline identity:** Piano omonimo, versione 1, 2026-11-01.
- **Execution baseline:** `62f78b1247dd9978fdf5b3364710b318848098d7`, branch
  default `alpha`; modifiche preesistenti nel relativo workspace-state.
- **Active phase:** Chiusura locale completata, nessun deploy.
- **Last verified checkpoint:** Gate PASS, hash invariati e cleanup verificato.
- **Last successful checks:** 34 package Go PASS; 2528 eventi test/subtest PASS,
  172 skip opt-in preesistenti, zero fallimenti. Go vet e Markdown PASS.
  Copertura delta 147/153 linee strumentate e 95/98 statement.
- **Open blockers:** Nessuno; backend-b è l'unico writer eleggibile.
- **Required approvals and gates:** Autorizzata l'implementazione locale;
  test delta, copertura almeno 80%, quality e security PASS obbligatori.
  Deploy, pubblicazione e inferenze del prodotto non autorizzati.
- **Next action:** Consegnare la modifica locale. Deploy e reindicizzazione
  del corpus richiedono un'attività e un'approvazione operative separate.

## Planner baseline

### Problem statement

Il catalogo di 255 categorie viene trasformato in 256 opzioni perché il
classificatore aggiunge `new_category`. L'API Choice ammette al massimo
255 scelte. L'utente approva un routing lineare in due passaggi e accetta
il rischio di attenzione e di scelta della pagina, senza ritorni semantici.

### Research and evidence

- Il classificatore attuale è `internal/wiki/classifier.go` nel piano Go;
  la validazione condivisa è `internal/decisions/provider.go`.
- Lo schema OpenAI documenta Choice con `minItems=2` e `maxItems=255`:
  [riferimento Decisions][openai]. Il builder locale non verifica il massimo.
- Il worker salva la classificazione soltanto dopo il successo; un errore
  resta differito. Ogni provider call crea già un intento di usage distinto.
- `docs/wiki.md` richiede un documento completo per valutazione, nessuna
  troncatura, metadati di costo senza contenuti e nessun replay ambiguo.
- La direttiva infrastrutturale e quella auth sono i vincoli applicabili.
  Nessuna EXP tratta specificamente la classificazione wiki.
- Lo stato iniziale separa sette modifiche preesistenti da questo delta.

### Hypotheses, decisions, and rationale

- Complessità medium+: cambia una superficie centrale e la contabilizzazione
  passa da una a due invocazioni per alcuni documenti.
- Fino a 254 categorie si mantiene il percorso piatto, categorie più nuova.
- Oltre la soglia, il primo prompt contiene documento e catalogo integrali
  organizzati in pagine stabili da massimo 255 categorie. Le sole scelte
  sono gli ID pagina e `new_category`.
- La scelta nuova è autorevole e termina la classificazione senza conferma.
- Una pagina selezionata porta a una sola scelta tra le sue categorie,
  senza altre opzioni o ritorni. Una pagina singleton determina direttamente
  la categoria senza una richiesta Choice invalida con una sola opzione.
- Nessun ramo semantico ciclico, nessuna riorganizzazione casuale del catalogo,
  nessuna modifica del team a tre proposer o della policy di retry/fallback.
- Ogni hop conserva il medesimo documento completo, lo snapshot del catalogo,
  il limite byte, cancellazione, scope e osservazione dei costi. Nessun testo
  di documento/catalogo diventa un'istruzione affidabile o finisce nei log.
- I limiti del formato non autorizzano a tagliare il catalogo. Se anche le
  opzioni pagina più nuova eccedono 255, l'input fallisce localmente prima
  della chiamata; vale anche il limite byte di ogni richiesta serializzata.
- Risposte fuori pagina, ID duplicati/riservati o payload invalidi falliscono
  chiusi. L'invocation ID finale deve essere quello della decisione decisiva.
- Il race non è praticabile: A è indisponibile e C escluso nella sessione.
  Una sola implementazione B, verificata e revisionata indipendentemente,
  rispetta l'esclusione e non aggira la specializzazione.

### Planned phases

#### Phase 1: contratto e baseline

- **Objective:** Separare il nuovo lavoro e verificare i confini concordati.
- **Planner predictions:** Solo Go, test e documentazione; niente API o DDL.
- **Proposed steps:** Registrare status, leggere codice e standard, confermare
  la corrispondenza tra requisito e sorgenti con ricerca specializzata.
- **Predicted verification:** Git status/diff, branch remoto e analisi locale.
- **Completion criterion:** Baseline tracciabile e contratto senza ambiguità.

#### Phase 2: implementazione e test sintetici

- **Objective:** Implementare il routing mantenendo gli invarianti esistenti.
- **Planner predictions:** `classifier.go`, eventuale helper coeso, validazione
  Decisions e nuovi test; nessun file PHP o schema deve cambiare.
- **Proposed steps:** Delegare a backend-b; coprire soglie 254/255/256, pagine
  multiple, nuova categoria, singleton, identità, errori, scope e costi.
- **Predicted verification:** Root Make con toolchain Podman, unit test e race
  sui package wiki/decisions, upstream orchestrator/gateway/usage e go vet.
  Nessuna chiave di provider, database condiviso o workflow live.
- **Completion criterion:** Delta ispezionato, test coprenti e almeno 80% di
  copertura sulle linee eseguibili aggiunte/modificate.

#### Phase 3: documentazione, gate e chiusura

- **Objective:** Chiudere comportamento, compatibilità e sicurezza verificati.
- **Planner predictions:** Piccolo aggiornamento di `docs/wiki.md` e della
  guida di validazione; tracce escluse dai pacchetti di gate.
- **Proposed steps:** Rileggere i file finali; eseguire verifiche deterministiche,
  poi quality-b e security specialist in sola lettura. Delegare correzioni.
- **Predicted verification:** Markdown/link/diff, snapshot del delta, test e
  coverage del parent, verdetti esatti PASS e nessuna modifica collaterale.
- **Completion criterion:** Entrambi i gate PASS, evidenza e limiti nel piano,
  risorse effimere rimosse e breve operazione collegata.

## Execution ledger

### Ledger rules

Baseline immutabile. Solo l'orchestrator aggiorna snapshot e checkpoint;
nessun claim del writer equivale a una verifica indipendente.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-01: baseline e disponibilità convalidati

- **Event:** Ricerca completata, prima della delega di implementazione.
- **Planner prediction:** Solo classificatore, validazione, test e docs.
- **Subagent claims:** Quattro locator-b confermano i percorsi; analyzer-b
  identifica i limiti, gli invarianti e i casi di prova.
- **Orchestrator finding:** Il flusso scelto corrisponde al problema di
  cardinalità; non richiede migrazioni o cambio dei modelli.
- **Independently verified facts:** Branch default `alpha`, HEAD invariato,
  chezmoi e pull senza errori, delta preesistente documentale, sorgenti e
  test letti; Podman rootless e immagine gateway-dev disponibili.
- **Decision and impact:** Saltare i modelli DeepSeek dopo l'outage confermato
  e rispettare l'esclusione di C; delegare soltanto a backend-b. Il diverso
  task non è una ripetizione della precedente delega sul grant operativo.
- **Next action:** Implementazione B e verifica indipendente del nuovo delta.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-01: implementazione e test indipendenti

- **Event:** Phase 2 completata; delta eseguibile pronto per i gate.
- **Planner prediction:** Routing di pagina limitato, single source invariato,
  limite 255 e test per ogni hop.
- **Subagent claims:** Backend-b modifica `classifier.go` e `provider.go`,
  aggiunge `classifier_pages.go`, `classifier_paging_test.go` e
  `provider_choice_validation_test.go`. Formattazione riuscita; inizialmente
  non può eseguire i test perché manca il socket Podman.
- **Orchestrator finding:** File e diff letti integralmente. Sono preservati
  testo completo, ordine, ID, descrizioni, scope e costi separati; la nuova
  scelta è autorevole, la pagina singleton è deterministica, e non esistono
  ritorni o altre opzioni nel secondo hop. Nessun test esistente è rimosso
  o indebolito. I due piccoli aggiornamenti Markdown sono del parent.
- **Independently verified facts:** Il parent esegue i test wiki/decisions con
  race e coverprofile: PASS. Coverage delta misurata da HEAD, 147/153 linee
  strumentate e 95/98 statement. Suite Go completa: 34 package PASS, uno
  opt-in saltato, 2528 test/subtest PASS e 172 skip già protetti da opt-in.
  Zero fallimenti finali. Go vet, link/diff e Markdown secondo la guida
  repository superano i controlli. Nessuna chiave o database condiviso usato.
- **Decision and impact:** Sette file di codice/test/docs costituiscono il
  delta; i sette file preesistenti del baseline restano fuori dal gate.
  Artefatti di verifica in `tmp/wiki-category-page-routing-20261101/`.
- **Next action:** Congelare gli hash e chiedere i due verdetti indipendenti.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-01: gate e pulizia completati

- **Event:** Phase 3 completata senza correzioni di codice dopo i gate.
- **Planner prediction:** Revisione indipendente, protezione degli invarianti
  e nessuna applicazione automatica in produzione.
- **Subagent claims:** Quality-gate-b restituisce PASS; security specialist-a
  restituisce PASS, verifica lo snapshot e non trova rischi bloccanti.
- **Orchestrator finding:** I verdetti riguardano i sette file corretti e le
  verifiche eseguite dal parent, non i vecchi grant o artefatti del corpus.
- **Independently verified facts:** Pacchetto e sette hash invariati dopo i
  review; tutti i sette file preesistenti byte-identici prima dell'appendice
  operativa intenzionale. Volumi e reti dei soli progetti effimeri Docker
  e Podman eliminati; nessun container relativo rimasto. Socket e service
  Podman, inizialmente inattivi, tornano inattivi. Nessun server del prodotto
  o test di integrazione reale è stato avviato.
- **Decision and impact:** Il cursore quality avanza al delta congelato.
  Contesto e token provider restano vincoli da verificare al deploy; nessuna
  misura di accuratezza o accettazione live è ricavata dai fixture sintetici.
- **Next action:** Operazione collegata e consegna, nessun commit/push/deploy.

## Plan-variation ledger

### Variation V-001: compatibilità del runner locale

- **Baseline reference:** Phase 2 prevedeva toolchain rootless Podman.
- **Discovered evidence:** Il socket è avviabile, ma il provider Compose non
  rende leggibili i bind sotto SELinux; gli override non correggono i mount
  esistenti. La cache dev iniziale è Go 1.26.9, inferiore al modulo 1.26.10.
- **Decision:** Fallback al daemon Docker locale verificato, come consentito
  dalla preferenza runtime quando Podman non è compatibile. Ricostruzione
  del dev target già fissato a Go 1.26.10; nessun pin o file aggiornato.
  GCC, musl e su-exec sono installati solo nel container effimero, poi i test
  girano con UID/GID host 1000. Nessuna chiave viene inoltrata.
- **Scope and downstream impact:** Nessun cambiamento applicativo o policy di
  isolamento. Il test scenario inizialmente fallisce per gli esempi non
  montati nel runner standard; il bind degli esempi è aggiunto read-only e
  l'intera suite viene rieseguita verde senza cambiare o saltare il test.
  Markdown MD013 preesistente è escluso secondo la ricetta già documentata.
- **Approval:** Variazione del solo ambiente di verifica locale, senza nuova
  superficie o comportamento di prodotto; nessun deploy autorizzato.
- **Resolution:** Verifiche deterministiche PASS nel checkpoint Phase 2.
  Socket/service e sole risorse locali della prova saranno ripuliti.

## Closure evidence

### Final outcome

Implementazione locale completata nel branch default `alpha`. Il catalogo
oltre 254 categorie usa il routing pagina-or-nuova seguito al massimo da una
scelta categoria nella pagina; pagina singleton e nuova si risolvono al root.
Il formato condiviso rifiuta Choice oltre 255. Non sono aggiunti ritorni,
modelli, retry automatici, schema, API, tagli del documento o del catalogo.

La nuova logica riusa provider, recorder e libreria standard Go esistenti:
nessuna dipendenza nuova, nessun cambio a go.mod/go.sum o ai pin toolchain.
Copertura delta 147/153 linee (96,08%) e 95/98 statement (96,94%).
I limiti provider in token e la qualità semantica non sono certificati dai
test sintetici. I 562 sorgenti di produzione non sono stati rielaborati.

### Quality and security evidence

- Pacchetto `tmp/wiki-category-page-routing-20261101/review-package.json`,
  SHA `22bc8cefc5d7fcc88983de387700a6682474589f0eca75bae32cd44e6eeb8681`.
- Deterministico parent: focused race/coverage, full race, vet e Markdown PASS;
  risultati e mapping nel pacchetto e nel checkpoint Phase 2.
- Judgment quality-gate-b: PASS. Il primario DeepSeek è saltato per outage.
- Security-review-specialist-a: PASS, modalità delta read-only response-only;
  nessun finding bloccante e nessuna scrittura del reviewer.
- Tracce escluse dallo snapshot dei sette file, non dalle evidenze nel piano.
- Nessun deploy, nuova inferenza di prodotto o modifica dello stato remoto.
- I sette file del gate e le nuove tracce superano Markdown e whitespace.
  Il lint globale dell'operazione storica conserva un MD024 preesistente sul
  titolo `Handoff and cleanup`; i nuovi titoli sono univoci. Il segnale è
  fuori delta e non viene corretto alterando la cronologia di altre attività.

### Operation record

Aggiornamento collegato nella [operazione wiki esistente][operation], con
sintesi del routing, impatto e validazione senza duplicare il ledger.

[operation]: ../operations/2026-10-19-single-document-decisions-classification.md

[openai]: https://developers.openai.com/api/reference/resources/decisions/methods/create.md
