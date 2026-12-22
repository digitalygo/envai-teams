---
document_type: mycelium-plan
plan_id: 2026-12-10-protected-llm-output-and-local-tool-resolution
status: in-progress
created_at: 2026-12-10
planner: planner
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-12-10T12:56:39Z
last_updated_at: 2026-12-10
---

# Risposte LLM e risoluzione locale dei segnaposto nei tool di Din Din

## Current execution snapshot

- **Status:** In progress. Fix del gateway e visualizzazione letterale integrati nel checkout locale di `feature/pii-anonymization`; nessun commit, push o nuovo riavvio. Prompt e servizi BudgetMind invariati.
- **Baseline identity:** `2026-12-10-protected-llm-output-and-local-tool-resolution`, versione 1, 2026-12-10.
- **Execution baseline:** Envai Teams `c2ffc97` e BudgetMind BE `5f1bbe4`, in copie di lavoro dedicate. Il gateway locale e i checkout condivisi non fanno parte di questa esecuzione.
- **Active phase:** Fase 4: collaudo manuale locale e verifica integrata.
- **Last verified checkpoint:** Correzione del blocco `tool_call_id` attiva e verificata nel gateway locale. Altri servizi e lavoro di cancellazione invariati.
- **Last successful checks:** Sette pacchetti Go con race detector, 89,7% dei blocchi Go del delta di attivazione, due checker formali, conformità OCR con 92 asserzioni, bridge Teams → BudgetMind → Teams con 11 asserzioni Pest, 195 test Pest mirati e Pint. Health e preflight GET-only passati dopo il riavvio.
- **Open blockers:** Resta da verificare la prova unica da PDF a risposta visibile. Il prompt non è stato sincronizzato: la procedura di scrittura non ha superato la revisione di sicurezza. La suite completa BudgetMind è scaduta senza riepilogo. La storia ripristinata non eredita la deroga per la paginazione.
- **Required approvals and gates:** L'utente ha autorizzato il refresh del solo gateway e il solo prompt. Le revisioni hanno approvato il collaudo del gateway, non la scrittura del prompt. Nessuna PR, integrazione o prova a pagamento automatica autorizzata.
- **Next action:** L'integrazione sorgente è verificata; restano separati commit, pubblicazione ed eventuale attivazione del nuovo binario per il collaudo manuale.

## Planner baseline

### Problem statement

Teams invia all'analizzatore PII anche gli argomenti della chiamata proposta dal modello. Un intero di paginazione può essere interpretato come dato personale e bloccare il turno prima che BudgetMind riceva la chiamata. Separare la validazione della risposta del modello dalla pseudonimizzazione dei dati destinati al modello. I tool BudgetMind autorizzati devono poter usare i valori originali nei soli campi che ne hanno bisogno, dopo avere verificato la chiamata firmata e la sua provenienza. L'originale può essere mostrato all'utente autorizzato mediante il percorso di visualizzazione esistente, senza reinserirlo nella cronologia del modello.

### Research and evidence

- Il [turno PDF delle 12:36](../research/2026-12-10-protected-pdf-stream-reset-and-numeric-rewrite.md) ha superato S3, OCR Mistral, PII locale e OpenRouter. Il blocco è `numeric_rewritten` su un intero con meno di sette cifre in uno dei due argomenti della proposta client. Il nome, il campo e il valore non sono noti. Il test offline con lo stesso modello PII riproduce sia la classificazione di numeri innocui, sia il riuso di una corrispondenza nel dizionario. `limit: 10` è una fixture proposta, non una deduzione sul turno storico.
- In [Teams `privacy.go`](../../../apps/execution-plane/internal/orchestrator/privacy.go), `Chat` e `ChatStream` proteggono la richiesta e poi rivalutano l'`AssistantMessage` restituito dal provider. `protectRequest` esamina nuovamente la cronologia a ogni invocazione; rimuovere solo il passaggio in uscita non risolve un eventuale blocco del medesimo argomento nel secondo giro. Il [loop](../../../apps/execution-plane/internal/orchestrator/loop.go) aggiunge proposta e risultati alla cronologia. Il [sink della chat](../../../apps/execution-plane/internal/chat/chat.go) ha un ulteriore passaggio di protezione sugli eventi e salva il testo finale nella cronologia. Occorre distinguere emissione SSE, dispatch firmato, contesto durevole e richiesta successiva.
- In BudgetMind BE, `app/Services/Chat/Tools/ChatClientToolExecutor.php` collega l'evento a chat e turno e usa il runner SDK con verifica `signature.scoped`. `app/Services/Chat/Tools/PlaceholderArguments.php` risolve solo token che occupano l'intero valore dei campi dichiarati, con scope del turno protetto. `GetCounterpartyInfo::handle` risolve già `name`, `vat`, `tax_code`; `ListContracts::handle` risolve `code` e `title` e filtra per `counterparty_id`, non per nome. La ricerca per nome può quindi riusare i due tool esistenti: risolvere la controparte, usare l'identificativo autorizzato per la lista. Verificare che la proiezione protetta mantenga utilizzabile l'identificativo senza esporre altri dati.
- La [direttiva PII](../../../apps/control-plane/substrate/directives/security/DRC-opt-in-pii-anonymization.md) richiede protezione di ogni nuovo payload destinato al modello e vieta la risoluzione in uscita dal gateway verso client tool e destinazioni esterne. Prima dell'implementazione va esplicitata l'eccezione lato destinatario verificato, senza retroattività e senza modificare la [firma dei client tool](../../../apps/control-plane/substrate/directives/streaming/DRC-envai-aaas-client-tools.md). La [separazione dei progetti](../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md) e le [regole di spesa](../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md) restano vincolanti.
- BudgetMind dispone già di `RevealChatPlaceholderAction` e del resolver frontend per la visualizzazione autorizzata. Prevedere verifica di regressione del percorso, non nuove API o modifiche al frontend. Se la verifica dimostra che serve una modifica frontend o SDK, non estendere il perimetro senza approvazione.
- Conservare la [diagnostica già attivata](../operations/2026-12-10-protected-turn-diagnostics.md) come baseline operativa distinta: non copiare il worktree candidato nel checkout, non promuovere file estranei o placeholder di montaggio. Il `stream_reset` del turno delle 12:33, il piano OCR, routing PII/Verda, fatturazione e mutazioni finanziarie non fanno parte di questo piano.

### Hypotheses, decisions, and rationale

- **Testo dell'assistente:** niente seconda riscrittura semantica della risposta del modello. Validare senza modificare il testo, conservare i segnaposto noti e non risolverli in Teams. Se si toglie l'analisi semantica a valle, il modello può comunque introdurre dati sensibili nuovi, che la sola validazione strutturale non riconosce. Per lo streaming e il contesto durevole, la decisione prudente da approvare è non accettare regresso di riservatezza: prevedere un controllo che possa fermare la pubblicazione senza riscrivere il testo. Se il controllo non può essere dimostrato affidabile per il caso richiesto, lasciare invariata quella parte anziché abilitare la pubblicazione indiscriminata. I frammenti SSE non devono precedere il controllo applicabile, inclusi segnaposto divisi tra frammenti.
- **Proposta del tool:** convalidare la struttura e l'abilitazione del tool senza trasformare i suoi valori. Preservare i tipi; numeri come `limit: 10` e `offset: 0` restano interi e rispettano il range dichiarato. Il percorso iniziale è limitato a controlli numerici di paginazione sui tool di lettura autorizzati, con schema registrato e limiti server verificati. Non esentare da protezione ogni `integer` arbitrario, importo, identificativo o campo sconosciuto. La proposta che viaggia sul canale firmato contiene i token, non gli originali ripristinati; gli argomenti liberi non vanno inoltrati indiscriminatamente a destinazioni non autorizzate.
- **Esecuzione locale:** BudgetMind verifica firma, abilitazione, sessione operativa, chat, turno e scope azienda/progetto. Risolve sul server una copia dei soli campi testuali dichiarati. Un token sconosciuto, scaduto, fuori scope, o presente in un campo non risolvibile produce un rifiuto controllato: niente lookup esterno, cambio tipo o esecuzione parziale. Nessuna risoluzione di query esterne, codice o prompt di subagenti. La ricerca usa il normale controllo di accesso anche dopo la risoluzione.
- **Rientro al modello:** risultati e cronologia che rientrano verso il provider attraversano ancora il confine PII. La copia locale in chiaro non deve finire negli eventi pubblici, nel contesto persistito, nella cronologia del modello o nei log. Se il controllo di rientro riblocca la paginazione, gestirla sulla base di provenienza e schema attendibili, non disabilitando `protectRequest` o confidando nel nome del campo fornito dal modello.
- **Ordine:** definire e testare prima il confine di fiducia, cambiare poi Teams e riusare infine l'esecutore BudgetMind. In questo modo la correzione del falso positivo non dipende da mandare gli originali sul canale firmato o da allargare le autorizzazioni.

### Planned phases

#### Fase 1: confermare i confini di fiducia e aggiornare le direttive

- **Objective:** Approvare il perimetro esatto di pubblicazione, chiamata firmata, esecuzione e ritorno al modello.
- **Planner predictions:** Delta alla direttiva PII esistente ed eventuale chiarimento nella direttiva client tool; nessun nuovo endpoint, formato di firma, schema DB o autorizzazione al rilascio. Occorre una decisione sulla risposta che introduce nuovo PII e sulla gestione dei frammenti SSE.
- **Proposed steps:** Confermare i due repository prima di modificarli. Identificare i tool di lettura e i campi consentiti; registrare l'eccezione locale con firma/permessi prima della risoluzione. Rendere esplicita la separazione fra output del modello, copia di esecuzione e dati inviati al modello. Fissare comportamento fail-closed e compatibilità per chiamate non protette, ATP v2 e task scollegati.
- **Predicted verification:** Revisione della direttiva e della matrice dei destinatari rispetto alle regole PII, tenancy e ATP v3; controlli Markdown e link. Test eseguibili non applicabili a questa sola fase documentale.
- **Completion criterion:** Decisione registrata, nessuna ambiguità su dove possono apparire i valori originali e su cosa accade se il controllo in uscita non può garantire il confine approvato.

#### Fase 2: separare il confine in Envai Teams

- **Objective:** Lasciare intatti gli argomenti strutturati validi restituiti dal modello, senza perdere la protezione nei passaggi successivi.
- **Planner predictions:** `internal/orchestrator/privacy.go`, `loop.go`, e i test `privacy*`/`clienttools*`; `internal/chat/privacy.go` o `chat.go` se il sink ripete l'analisi. Controllare parent/subagent, modalità streaming e non streaming, e storia ripristinata. Non cambiare algoritmo firma, contratti pubblici o statistiche contabili. Conservare log solo per fase, motivazione e conteggi.
- **Proposed steps:** Inventariare i punti in cui `AssistantMessage`, delte testuali, argomenti e risultati sono analizzati o persistiti. Introdurre la validazione non mutante nei punti approvati, separare le copie per le diverse destinazioni e verificare la paginazione sia prima della firma sia nel rientro del contesto. Rifiutare i casi non concordati senza ricadere nel passaggio in chiaro.
- **Predicted verification:** `make go ARGS='test -race -count=1 ./internal/orchestrator ./internal/chat ./internal/pii ./internal/clienttools ./internal/gateway'` e `go vet` tramite Makefile. Fixture con tool client, due argomenti e analizzatore simulato che riscrive il numero: nessuna nuova analisi della proposta, numeri invariati, stessa firma sul payload ricevuto, risultato protetto nella seconda richiesta. Regressioni su JSON malformato, tool non offerto, segnaposto sconosciuto, text streaming frammentato, output non pubblicabile, errori del provider, ripristino cronologia e turno non protetto. Eseguire anche il [checker OCR e la conformità esistente](../../../docs/contributing/protected-ocr-model.md): il percorso preflight/primo provider è già modellato.
- **Completion criterion:** Proposta valida emessa una volta, firma verificabile, regola PII conservata verso i provider e nessuna nuova esposizione su stream, contesto o log. Copertura delle righe eseguibili modificate almeno all'80% e revisione qualità/sicurezza superata.

#### Fase 3: verificare la risoluzione locale in BudgetMind

- **Objective:** Dimostrare che la ricerca di un contratto per persona funziona senza mandare il nome originale al modello o cambiare la chiamata firmata.
- **Planner predictions:** Riutilizzare `ChatClientToolExecutor`, `PlaceholderArguments`, `GetCounterpartyInfo`, `ListContracts` e il dizionario esistente. Modificare soltanto ciò che il test dimostra mancante, presumibilmente istruzioni in `envai/agents/budgetmind_orchestrator.md` e test di integrazione. Non aggiungere un filtro generale per nome a `list_contracts`, né estendere i tool di scrittura.
- **Proposed steps:** Verificare in un turno protetto che il resolver usi un dizionario correttamente legato e già riconciliato. Ricercare la controparte con il nome risolto localmente, trattare più risultati come ambigui e usare soltanto un identificativo proveniente dal risultato autorizzato nel filtro `counterparty_id` di `list_contracts`. Non inventare, convertire o risolvere come testo gli ID strutturali. Se il rientro protetto rende l'ID inutilizzabile, fermarsi e concordare un riferimento opaco limitato allo scope prima di cambiare il contratto. Verificare la visualizzazione esistente dei segnaposto nella risposta finale, senza salvare il testo rivelato.
- **Predicted verification:** Suite Pest mirate `PlaceholderResolutionTest`, `ChatClientToolScopedSignatureTest`, `ChatClientToolRuntimeTest`, `GetCounterpartyInfoTest`, `ListContractsTest`, `EnvaiDefinitionsTest`, attraverso Sail e su PostgreSQL di test isolato; Pint e copertura delle modifiche secondo `AGENTS.md`. Positivi con fixture sintetiche e chiamata effettivamente firmata. Negativi per firma assente/alterata, progetto/chat/turno errati, mapping sconosciuto o scaduto, scope revocato, ID esterno allo scope, duplicato, annullamento, risultati omonimi e argomenti fuori schema. Verificare che un rifiuto non esegua la ricerca del tool e che gli originali risolti non vengano copiati in argomenti sul wire, log o richieste LLM. Rieseguire i test di proiezione e visualizzazione esistenti; nessuna modifica frontend prevista.
- **Completion criterion:** Il backend esegue soltanto il lookup autorizzato e la lista corretta. La copia firmata rimane identica e i controlli di isolamento, visualizzazione e rientro PII passano.

#### Fase 4: verifica formale e prova integrata isolata

- **Objective:** Dimostrare il comportamento composto senza riusare documenti, credenziali o credito dei test esistenti.
- **Planner predictions:** Serve un modello deterministico aggiuntivo perché la proprietà dipende dall'ordine di verifica, risoluzione, esecuzione e riconsegna. Estensione separata dal modello OCR, con percorso Go previsto `internal/protectedclienttoolsformal/` e mappa alle interfacce di produzione. Non modellare l'accuratezza del classificatore, la crittografia dentro il checker o la qualità delle risposte del modello.
- **Proposed steps:** Modellare un turno e una chiamata legati a uno scope, un secondo scope non autorizzato, un tentativo duplicato e la revoca/annullamento prima della verifica, prima della risoluzione o prima della consegna. Imporre che non avvengano risoluzione o esecuzione prima di firma e scope validi, che non si ripeta l'esecuzione per lo stesso riferimento, e che il ritorno al modello non preceda la protezione. Affiancare casi equivalenti sul percorso Go e sul runner Laravel reali. Eseguire in locale un test end-to-end con fixture PDF, storage privato isolato, deterministici sostituti OCR/LLM e payload registrati soltanto in memoria con dati inventati. Usare PostgreSQL e Redis isolati; nessun provider reale, nessuna migrazione sul runtime esistente. La prova deve vedere la proposta firmata, il lookup locale, il ritorno protetto al provider simulato e la risposta finale ancora a segnaposti sul canale prima della presentazione.
- **Predicted verification:** `make go ARGS='test -race -count=1 -v ./internal/protectedclienttoolsformal'` per il nuovo checker e prove di conformità mirate alle interfacce `Chat`/`ChatStream`/client-tool dispatch, runner `handleScoped` e `PlaceholderArguments::resolveForChat`, più `make COMPOSE='docker compose' test-protected-ocr-conformance` con profilo isolato secondo la guida. Registrare comandi effettivi, bounds, contatori, copertura e differenze rispetto al percorso reale. Seguire checklist PR e registrare qualità e sicurezza prima dell'handoff.
- **Completion criterion:** Checker e conformità superati, test cross-stack riproducibili, nessuna modifica a saldo o instradamento. Eventuale refresh locale solo dopo approvazione specifica, su servizi nominati, con configurazione precedente ripristinabile. Nessun replay automatico dei turni storici.

## Execution ledger

### Ledger rules

### Fase 1 execution checkpoints

#### Checkpoint 2026-12-10T12:56:39Z: baseline e isolamento

- **Event:** Avvio su conferma dell'utente, con divieto di interferire con il lavoro di cancellazione chat.
- **Planner prediction:** Due repository, una policy di visualizzazione da decidere, verifica dei confini prima dell'attivazione.
- **Subagent claims:** L'analisi ha confermato il percorso di verifica firmata e la precedenza della direttiva PII esistente.
- **Orchestrator finding:** La decisione dell'utente riguarda il testo generato destinato all'utente autenticato. Non amplia le autorizzazioni dei tool né il contenuto consentito nelle richieste al modello.
- **Independently verified facts:** `git status`, `git diff --check`, `git worktree list` e `git ls-remote` hanno confermato le baseline. La sessione parallela ha modifiche in `fix/chat-synchronous-document-delete`. Le nuove copie di lavoro in `~/artifacts/din-din-output-20261210/` sono separate da entrambi i checkout condivisi e da quella sessione.
- **Decision and impact:** Non unire, pubblicare o attivare modifiche sul runtime in uso in questa fase. Nessuna riscrittura o blocco semantico del testo solamente perché il modello vi ha generato un dato apparentemente personale.
- **Next action:** Allineare la direttiva e verificare separatamente pubblicazione, chiamate firmate, risoluzione e rientro al modello.

### Fase 2 execution checkpoints

#### Checkpoint 2026-12-10T14:31:08Z: separazione degli output nel candidato Teams

- **Event:** Implementazione e verifiche mirate concluse nel worktree `~/artifacts/din-din-output-20261210/teams`, ramo `fix/din-din-output-boundary`.
- **Planner prediction:** Validazione non mutante della risposta, firma invariata e copia separata per il rientro protetto.
- **Subagent claims:** L'output destinato agli utenti autorizzati è convalidato senza riclassificazione PII; la deroga per proposte client di lettura richiede un progetto approvato dal server.
- **Orchestrator finding:** Lo streaming protetto valida il testo assemblato prima di pubblicarlo, con limite di memoria. Le correzioni richieste dalla revisione mantengono separati testo visibile, cronologia durevole, argomenti firmati e copia protetta. Le chiamate che non rientrano nella deroga continuano a usare i controlli precedenti.
- **Independently verified facts:** `go test -p 2 -race -count=1` su orchestrator, chat, pii, clienttools, gateway e i due checker; `go vet`, `gofmt`, `git diff --check` e lettura della configurazione Compose passati. Copertura Go 562/630 blocchi modificati (89,2%). Giudizio qualità e revisione difensiva `PASS` per il perimetro di componente, dopo correzioni su cronologia e token multi-parola. Il secondo candidato non ha prodotto un delta utilizzabile. Riferimento del pacchetto di revisione finale: `cd7860d321621927237e5bb1cd8b8e09ea46810097930d420978bf01b2ddfde1`.
- **Decision and impact:** Il candidato è preservato senza integrazione. La deroga dei tool è spenta di default con `PRIVACY_APPROVED_BUDGETMIND_PROJECT_ID` vuota. Nessuna promozione della diagnostica locale preesistente.
- **Next action:** Verifica congiunta isolata, senza riavvio del runtime abituale.

### Fase 3 execution checkpoints

#### Checkpoint 2026-12-10T14:31:08Z: esecutore BudgetMind verificato

- **Event:** Prompt e test isolati in `~/artifacts/din-din-output-20261210/budgetmind`, ramo `fix/din-din-tool-local-resolution`.
- **Planner prediction:** Riusare il resolver esistente e la ricerca con due tool senza aggiungere rotte o privilegi.
- **Subagent claims:** La firma copre i segnaposto originali del protocollo; il destinatario risolve i soli campi dichiarati.
- **Orchestrator finding:** Il nuovo test esegue il runner e i due tool reali con trasporto simulato. Il delta di produzione BudgetMind è soltanto il prompt. Nessuna sovrapposizione con i file della cancellazione chat.
- **Independently verified facts:** `vendor/bin/sail pest --compact` sui sei file indicati nella traccia BudgetMind: 195 test e 1.726 asserzioni, exit 0. `vendor/bin/sail bin pint --dirty --format agent` e `git diff --check` passati. Pacchetto di codice e test: `c624f4a473cd69e87badd5af8d56423ba7a01856103c2975a078718ad1751fda`. La suite completa Sail parallela con copertura è scaduta dopo 130 s, exit 124, senza riepilogo. Risorse per i test arrestate e rimosse.
- **Decision and impact:** Conformità del ricevitore verificata in isolamento; non pronta per PR. Traccia `substrate/traces/operations/2026-12-10-protected-client-tool-local-resolution.md` nel candidato BudgetMind contiene la checklist.
- **Next action:** Concludere la suite completa prima di aprire la PR.

### Fase 4 execution checkpoints

#### Checkpoint 2026-12-10T14:31:08Z: checker e conformità dei componenti

- **Event:** Evidenza formale e di conformità raccolta per i componenti, non per il percorso unico da PDF a UI.
- **Planner prediction:** Nuovo checker limitato e prove di conformità Go e Laravel, più prova congiunta isolata.
- **Subagent claims:** Il checker modella verifica, risoluzione, dispatch unico, replay, revoca, annullamento e rientro protetto al modello.
- **Orchestrator finding:** Il checker non dimostra l'affidabilità del classificatore, l'atomicità interna delle operazioni o la catena intera. Le prove Go e Laravel verificano punti reali del percorso con ingressi sintetici, separatamente.
- **Independently verified facts:** `protectedclienttoolsformal`: 55 stati e 1.045 transizioni nello start valido, due start non validi di uno stato, nessuna violazione. `protectedocrformal`: 13.996 stati e 531.848 transizioni, nessuna violazione. `make test-protected-ocr-conformance`, con rete e database temporanei, 92 asserzioni, exit 0. Nessun provider effettivo chiamato; servizi condivisi rimasti in uso.
- **Decision and impact:** La fase resta aperta. Non integrare né attivare sulla sola base dei test separati. La provenienza del numero approvato è conservata soltanto nella memoria del percorso verificato; import e restore non possono attribuirsi quella fiducia.
- **Next action:** Prova unica con PDF sintetico e provider simulati inviato al gateway isolato, tool firmato nel ricevitore BudgetMind, ritorno protetto al modello e verifica di presentazione. Acquisire separatamente la decisione di attivazione.

#### Checkpoint 2026-12-10T14:36:07Z: richiesta di collaudo nello stack esistente

- **Event:** L'utente vuole collaudare il candidato nell'ambiente locale abituale, senza interferire con la sessione sulla cancellazione chat.
- **Planner prediction:** Attivare solo dopo le verifiche applicabili e l'approvazione specifica, con rollback e senza replay automatici.
- **Subagent claims:** L'unica modifica applicativa BudgetMind è il prompt dell'agente. È possibile preparare e controllare il piano di sincronizzazione senza riavviare BudgetMind.
- **Orchestrator finding:** L'attivazione proposta è limitata al gateway Teams con deroga per il solo progetto di test, e all'aggiornamento del solo prompt di Din Din se il piano di sincronizzazione conferma l'assenza di altri cambiamenti.
- **Independently verified facts:** `git diff --check` passato in entrambi i candidati e nei checkout condivisi. Il delta BudgetMind contiene prompt e test, non codice PHP applicativo. Il gateway in uso è ancora quello della diagnostica; i controlli HTTP locali di Teams e della pagina di login BudgetMind rispondono 200.
- **Decision and impact:** Nessuna modifica al runtime in questo checkpoint. Il riavvio del gateway può interrompere stream attivi o rendere inutilizzabile il cursore di una chat precedente. Usare una chat nuova con dati sintetici per il collaudo.
- **Next action:** Ottenere conferma sul perimetro del riavvio e della sincronizzazione; completare le verifiche prima dell'attivazione.

#### Checkpoint 2026-12-10T15:49:48Z: collaudo locale abilitato sul solo gateway

- **Event:** Su approvazione esplicita, ricreato solo il gateway locale quando non risultavano turni o OCR in corso. Non è stato applicato alcun aggiornamento del prompt.
- **Planner prediction:** Attivare soltanto la modifica autorizzata, con rollback e senza replay automatici.
- **Subagent claims:** L'immagine mantiene i log senza contenuto e limita la modifica di visualizzazione e proposta firmata al progetto Din Din. La prova in isolamento con proposta firmata, esecutore BudgetMind reale e ritorno protetto al modello simulato è passata.
- **Orchestrator finding:** La build precedente perdeva diagnostica ed è stata esclusa. Il candidato finale conserva la diagnostica e non estende l'eccezione a progetti, produttori in background o task scollegati. Il controllo indipendente ha approvato il gateway, ma ha bloccato la sincronizzazione del prompt, in particolare perché la scrittura non può ancora garantire di non sovrascrivere una modifica concorrente.
- **Independently verified facts:** `go test -p 2 -race -count=1` su sette pacchetti e `go vet` passati, 504/562 blocchi modificati coperti. Conformità OCR 92 asserzioni; bridge finale Pest 11 asserzioni. Giudizi qualità e sicurezza `PASS` per il solo gateway. Hash binario in esecuzione `2e789abf9fc852bebf52e8555d265e0ad5c4c23d6a657e092bf914add6ee264c`; overlay `9be76234437f0f6cea67b0d8d5ea77485422e827338c29f2417d46c5c44f6f84`. Check HTTP locali 200, preflight autenticato ATP v3 e OCR passati, nessun invio o addebito generato dall'attivazione.
- **Decision and impact:** Il gateway è disponibile per collaudo manuale nel progetto dedicato. Nessun riavvio BudgetMind, nessuna migrazione e nessuna modifica al progetto di cancellazione chat. Resta in vigore il prompt precedente. Il bridge non include la presentazione nel browser né il PDF nello stesso percorso.
- **Next action:** Verifica manuale dal PDF alla risposta visibile. La sincronizzazione, l'integrazione nei rami condivisi e la PR restano aperte.

#### Checkpoint 2026-12-10T16:45:08Z: correzione degli identificativi delle proposte

- **Event:** Corretto il rifiuto `tool_call_id` confermato nel [turno di prova](../research/2026-12-10-din-din-tool-call-id-rewritten.md). Riavviato soltanto il gateway locale, con autorizzazione esplicita e zero turni attivi.
- **Planner prediction:** Validare la proposta senza riscrittura semantica, mantenendo la firma e il rientro protetto verso il modello.
- **Subagent claims:** Nel percorso foreground autorizzato del progetto Din Din, le proposte dei tool client di lettura approvati non inviano ID, nome o argomenti all'analizzatore. Teams valida la struttura, usa un riferimento interno opaco corrispondente tra chiamata e risultato e protegge le copie di storico destinate al modello.
- **Orchestrator finding:** Prima della correzione, la validazione semantica dell'ID precedeva quella degli argomenti. La build aggiornata separa i due controlli; firma del broker, risoluzione locale dei segnaposto e comportamento fuori dal perimetro di prova restano invariati.
- **Independently verified facts:** Sette pacchetti Go con `-race`, `go vet` e `gofmt`, copertura delta 139/160 (86,9%), due checker formali senza violazioni e conformità OCR con 92 asserzioni. Il test multigiro sintetico verifica la proposta e il risultato associati con copie protette verso il modello. Review qualità e sicurezza `PASS`. Binario in esecuzione `e71c5b23fcd1d52a6702a7c99c2d8414f435402f536fae7d57b4b50beebb450e`, overlay `fca0e9d6e238ae6c49b223828ad6371431f4c5f22695ed497eb7c81c401b0fa2`; health locale e preflight GET-only passati.
- **Decision and impact:** Attivazione locale del solo gateway. Prompt, altri servizi e sessione di cancellazione invariati. Nessun replay, migrazione o invio a pagamento eseguito. La prova finale da PDF a risposta visibile resta manuale.
- **Next action:** Ripetere il collaudo con PDF sintetico in una chat nuova.

#### Checkpoint 2026-12-10T18:11:55Z: integrazione sorgente Envai Teams verificata

- **Event:** Integrati i fix già collaudati del gateway nel checkout `feature/pii-anonymization` e rimosso il blocco dei riferimenti sconosciuti dalla sola copia mostrata in chat.
- **Planner prediction:** Separare testo pubblicato, proposte firmate e copie protette inviate al modello.
- **Subagent claims:** L'integrazione preserva le modifiche locali preesistenti; il bridge sintetico verifica firma, risoluzione lato BudgetMind e rientro protetto.
- **Orchestrator finding:** Lo stream e il testo finale conservano i riferimenti letterali; i controlli UTF-8, dimensione e contenuti binari restano attivi. Il contesto del modello usa la copia protetta, che non viene salvata se non supera i suoi controlli. La configurazione dell'eccezione resta disattivata per impostazione predefinita.
- **Independently verified facts:** Go 1.26.10, nove pacchetti con `-race`, `go vet`, copertura delta 1233/1344 righe (91,7%), e due modelli senza violazioni. Conformità OCR 92 asserzioni; bridge e suite ricevitore isolate 64 test e 447 asserzioni sul sorgente identificato da `afcec8ca00a16994173dd6df6f242b21ac2135848c30b0de98e30f58a90d5bae`. Review qualità e sicurezza `PASS`. La suite più ampia segnala un timeout JWKS riprodotto anche sul baseline `c2ffc97`, fuori dal delta.
- **Decision and impact:** Modifiche presenti come diff locale di Envai Teams. Checkout BudgetMind, stack in esecuzione e lavoro preesistente invariati.
- **Next action:** Tenere distinti l'integrazione del sorgente e i prossimi passaggi di pubblicazione e collaudo runtime.

## Plan-variation ledger

### Variation V-001: la visualizzazione non blocca il testo generato

- **Baseline reference:** Fase 1 e previsione prudente del planner sul blocco semantico del testo generato.
- **Discovered evidence:** Il chiarimento pre-esecuzione e la conferma esplicita dell'utente rifiutano quel blocco per la risposta all'utente autorizzato.
- **Decision:** Non riscrivere né bloccare una risposta mostrata all'utente solamente per un nuovo dato che sembra personale.
- **Scope and downstream impact:** Verificare anche la consegna di testo sintetico con questa caratteristica. Restano separati l'output ad altri destinatari, lo storico e i dati inviati al modello, gli originali risolti localmente e le verifiche di struttura e permessi.
- **Approval:** Confermata; i checkout condivisi e la sessione di cancellazione restano esclusi.
- **Resolution:** Checkpoint di apertura della Fase 1; nessuna attivazione eseguita.

### Variation V-002: testo letterale e integrazione del gateway nel ramo Teams

- **Baseline reference:** Fasi 1, 2 e 4: separare presentazione, proposte firmate e copie destinate al modello.
- **Discovered evidence:** Il test CSV ha raggiunto l'output finale e il controllo del testo ricomposto ha restituito `placeholder_conflict`. Il gateway locale usa un artefatto che non è integrato in `feature/pii-anonymization`; il ramo è a `c2ffc97`, allineato al remoto, con modifiche preesistenti non relative al gateway.
- **Decision:** L'utente ha autorizzato l'integrazione dei fix del gateway direttamente in `feature/pii-anonymization` e ha revocato il rifiuto dei riferimenti sconosciuti per il testo visualizzato. I riferimenti si lasciano letterali se non risolti; protezione del modello, firma, autorizzazioni e risoluzione nei tool restano distinte.
- **Scope and downstream impact:** Solo Envai Teams. Preservare le modifiche preesistenti e non copiare overlay, PHP diagnostico locale o artefatti. Verifiche Go, modello/check di conformità e review indipendenti prima di qualsiasi rilascio.
- **Approval:** Ramo e integrazione sorgente confermati. Nessuna autorizzazione nuova di pubblicazione remota o di attivazione di questa build.
- **Resolution:** Ripresa dell'esecuzione dal ramo Teams autorizzato; integrazione in corso.

## Closure evidence

### Final outcome

### Quality and security evidence

### Operation record
