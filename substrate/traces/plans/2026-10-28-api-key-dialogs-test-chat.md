---
document_type: mycelium-plan
plan_id: 2026-10-28-api-key-dialogs-test-chat
status: completed
created_at: 2026-10-28
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-28
last_updated_at: 2026-10-28
---

# Popup centrati, chiavi API e credenziale automatica della chat

## Current execution snapshot

- **Status:** Completed: tre flussi implementati, test/gate passati e nuova console attiva sulla demo.
- **Baseline identity:** `2026-10-28-api-key-dialogs-test-chat`, versione 1.
- **Execution baseline:** `443f5f6b0fc4354b561f2189caf690c468255f3f`, branch `feature/user-company-projects` confermata dall'utente; remoto sincronizzato 0/0, default `alpha`.
- **Active phase:** Tutte le quattro fasi completate; chiusura e consegna, senza Git publication richiesta.
- **Last verified checkpoint:** Promozione della sola console e controllo indipendente: otto servizi healthy, sette ID preservati, HTML e 13/15 asset delle due pagine identici su VPN e loopback; dati business 53/3012 e FFS 8/5 invariati.
- **Last successful checks:** Sei target console PASS, 1270 unit e 105 Playwright; 111 Pest/1125 asserzioni, Pint 1122, Go auth race, Browser Use e statici PASS. Copertura UI 191/194 (98,45%), PHP 2/2 (100%), due classi PHP modificate al 100%. Quality e security PASS; nuova immagine console 1b8223f7... attiva, nessuna credenziale reale emessa per QA.
- **Open blockers:** Nessuno. Limiti: browser con fixture e backend privato, non un turno reale pagato; nessuna CI remota per queste modifiche non pubblicate.
- **Required approvals and gates:** Richiesta funzionale e branch approvate. Sessione umana solo per gestione chiavi, Bearer di progetto per ATP, invio pagato esplicito; nessuna migration, nuovo endpoint o diritto. Test delta/upstream, copertura almeno 80% e almeno 90% per endpoint PHP; quality e security focalizzata sulla modifica auth/sensibile. Nessun commit/push richiesto in questo task.
- **Next action:** Nessuna ulteriore modifica in questo task. Ricaricare la demo per gli asset nuovi; Apri chat emette la chiave gestita solo su gesto dell'utente e Invia resta l'unico avvio pagato. Non rilanciare il target di promozione già completato; nessun commit/push implicito.

## Planner baseline

### Problem statement

L'utente chiede popup realmente centrati, creazione di chiavi API attraverso un popup impostazioni seguito da visualizzazione/copia, ripristino della copia funzionante anche sulla demo HTTP, e una chiave gestita automaticamente per la chat di prova senza inserimento manuale.

### Research and evidence

- Il solo componente condiviso `components/ui/dialog.tsx` contiene un dialog nativo con showModal ma senza margin auto. Tailwind preflight azzera i margini UA; il side sheet Eventi è un componente distinto, volutamente ancorato a destra.
- `ApiKeysManager` mostra form e reveal inline. La risposta token è già estratta con callback da `lib/apikeys/service.ts`, lasciando soltanto metadata nella mutation cache; il manager è keyed per utente e scope.
- `ApiKeyReveal` prova Clipboard API soltanto in secure context; su VPN HTTP seleziona il campo, senza alcun tentativo legacy di copia.
- `TestChatController` mantiene la chiave in un campo privato, gestisce generation, SSE, unknown outcome e cleanup. Il flusso attuale richiede un input password e start(apiKey). Capabilities/stream/send/cancel usano Bearer e omettono cookie; la creazione chat usa sessione/CSRF.
- POST api-keys esiste già con autorizzazione umana di progetto, CSRF, scope fisso completions:write e expiry 30d/90d/1y/never. ApiKeyService mappa i preset al timestamp firmato e persistito; manca un preset breve sicuro per credenziali gestite.
- DRC tenancy e matrice dei principal non vietano che una sessione autorizzata richieda una chiave e poi un client la usi: vietano che la sessione stessa autorizzi lavoro pagato. Le regole manual-entry di AGENTS e della guida console sono un requisito precedente che questa richiesta estende esplicitamente.
- La chiusura della pagina non è Stop: revocare automaticamente una chiave mentre un turno è attivo potrebbe interrompere nuove admission del lavoro già pagato. Il lifecycle deve quindi distinguere idle da active/unknown.
- `use-test-chat.ts` è 565 righe; una dipendenza di issuing/revocation iniettata nel controller evita il rischio di un secondo hook con stato active stale al cleanup. Trasporto ATP e semantica di invio restano distinti dalla gestione credenziale.

### Hypotheses, decisions, and rationale

- Complessità medium+: dialog condiviso ad ampio impatto, token sensibili e lifecycle asincrono, più una modifica auth di scadenza. Root cause CSS e preset backend sono meccanici e deterministici, senza race backend. Writer UI indipendenti non competono né scrivono gli stessi file.
- Nessuna dipendenza, cambio palette o asset generato. Riutilizzare Tailwind, dialog nativo, componenti e traduzioni esistenti. Non trasformare drawer e menu ancorati in modali centrate.
- Dialog comune riutilizzabile e ConfirmDialog API-compatible, centrato sul viewport, con margine di sicurezza, altezza limitata e contenuto scrollabile. Focus iniziale, confinamento nativo, ritorno al trigger, Escape e pending coerenti, tastiera e 320px senza overflow.
- La pagina chiavi mostra elenco e pulsante Crea chiave. Un dialog controllato passa da impostazioni (nome e scadenza) a reveal una tantum dopo il solo POST esplicito. Nessuna token disclosure fuori dal dialog e nessun valore segreto in cache, storage, URL o log. Chiusura/scope/utente/unmount scartano il valore; i metadata e la mutua esclusione create/revoke restano scoped.
- Copia: Clipboard API quando disponibile, poi fallback nativo document.execCommand(copy) con il campo selezionato; esito copiato soltanto su successo effettivo. Se entrambi falliscono, selezione e istruzione manuale, mai falsa conferma o modifica di TLS/permessi del browser.
- Aggiungere il preset server `1h` a POST api-keys e ApiKeyService, equivalente a 3600 secondi verificati con convert_units, mantenendo tutti i preset e default precedenti. Timestamp row e exp JWT derivano dal clock server. Nessuna migration, nuova route, claim, scope o grant.
- Il preset 1h è condiviso nei contratti e nello schema TypeScript; è disponibile anche nelle impostazioni manuali, con default manuale 30d invariato.
- La chat mostra Apri chat, non un input chiave. La sola azione esplicita apre la sessione, richiede una normale chiave progetto con nome identificabile e preset 1h, verifica capabilities, crea chat e apre SSE. Non esegue send: soltanto Invia può avviare un turno pagato.
- Preferire un provider credenziale opzionale iniettato nel TestChatController, separato dal transport ATP. Il token vive soltanto nel campo privato del controller; il provider usa il callback onToken e restituisce soltanto metadata. Nessun token nel public snapshot o in stato/cache React. Il vecchio start(apiKey) può rimanere come seam basso livello dei test, ma non nell'interfaccia utente.
- Una sola richiesta di emissione alla volta per controller/scope, niente emissioni da mount/effect o retry automatici. Conservare draft ed errori; scope/sessione/team/workspace cambiano generation e non possono ricevere una risposta tardiva.
- Tracciare soltanto l'id della chiave gestita e il progetto originario, mai selezionare o revocare chiavi già esistenti. Su inizializzazione fallita, risposta tardiva scartata, chiusura idle o unmount idle tentare la revoca esatta. Se il turno è active, submitting, stopping o outcomeUnknown, cancellare soltanto il segreto locale e affidarsi alla scadenza di un'ora, senza revoca/cancel impliciti. La revoca best-effort fallita resta limitata da exp; nessuna conservazione persistente del segreto per ritentare.
- Il controller legge il proprio stato sincrono per decidere cleanup, non una copia React potenzialmente vecchia. Nessuna ripetizione automatica di POST messaggi dal risultato ambiguo e nessun cambiamento al reconnect/cursor/Stop.
- La chiave automatica è ancora una credenziale di progetto, non un ticket di sessione o una chiave limitata al chat_id. Nessun cookie di sessione viene mandato alle API ATP e nessuna chiave può gestire chiavi. La matrice dei principal, attribution e separazione sessione/paid rimangono invariate.
- Documentare l'estensione esplicita: one-time issuance response al client autorizzato, reveal manuale una tantum nella pagina chiavi, custodia privata non visuale nella chat, cleanup idle e scadenza. Non ampliare o cancellare i divieti di paid via sessione o di paid automatico.
- Verifiche e browser con fixture o database privato; nessuna vera credenziale o paid turn creato per provare il prodotto sulla demo. Dopo PASS, refresh della sola console sulla demo già esistente, con baseline dati corrente e altri sette servizi preservati. Il PHP bind-mounted vede le normali modifiche di sorgente al nuovo preset, senza restart o schema change.

### Planned phases

#### Phase 1: ricognizione e contratto

- **Objective:** Distinguere bug condiviso, workflow manuale e gestione sicura della credenziale.
- **Planner predictions:** Centramento perso per preflight; copia HTTP senza fallback; expiry breve mancante; sessione/key separation riutilizzabile.
- **Proposed steps:** Sync, branch e stato iniziale, quattro locator, analyzer per UI/controller/backend/norme, lettura sorgenti e stress test del cleanup active.
- **Predicted verification:** Source inspection e vincoli verificati, nessuna modifica o credential reale.
- **Completion criterion:** Contratto, ownership e confini di autorizzazione fissati.

#### Phase 2: implementazione delegata

- **Objective:** Implementare i tre percorsi senza duplicazioni o allargamento dei diritti.
- **Planner predictions:** Writer frontend dialog/API key, writer frontend controller chat, writer backend preset 1h, writer documentazione/governance.
- **Proposed steps:** UI writer A possiede dialog, componenti/lib apikeys, relativi unit/e2e e catalogo italiano apikeys; B possiede soltanto test-chat, relativi test/e2e e catalogo testChat; backend possiede PHP request/service/test e spec OpenAPI+mirror; documentazione gli altri Markdown inclusa la sola frase scope AGENTS. Nessun writer modifica trace o Git.
- **Predicted verification:** Diff limitato, nessun test indebolito/eliminato/skip per verde, nessuna race sui file condivisi o sullo schema TS del preset (owner UI A).
- **Completion criterion:** Componenti e contratti integrati, documentazione coerente, nessun provider/dato demo usato.

#### Phase 3: prove indipendenti, browser e gate

- **Objective:** Dimostrare geometria, flussi e assenza di fughe/retry/cleanup impropri.
- **Planner predictions:** Tutti i sei target console, backend delta/upstream, Pint, coverage, browser e security core.
- **Proposed steps:** Snapshot privati e testing preflight, Pest map preset/expiry/autorità, Vitest con coverage, build e Playwright con fixture. Browser Use su preview privata per screenshot e interazioni. Correzioni soltanto delegate e ripetizione delle prove.
- **Predicted verification:** Centri bounding box su desktop/mobile/scroll, Escape/focus/overflow; impostazioni/reveal/copy reale via API moderna e fallback, errori e scope; auto key uno per click, nessun key POST al mount, nessun send all'apertura, token mai osservabile fuori controller, late response e cleanup originale, idle revoke contro active/unknown no revoke, TTL e nessun retry pagato.
- **Completion criterion:** Tutti i test mappati passati, delta almeno 80%, endpoint PHP almeno 90%, quality e security PASS sul pacchetto frozen.

#### Phase 4: refresh demo e chiusura

- **Objective:** Rendere visibili le modifiche richieste senza alterare i dati esistenti.
- **Planner predictions:** Console nuova, sette altri container e gateway parent-skills invariati, no migration.
- **Proposed steps:** Build immagine da snapshot verificato, baseline corrente e preflight, promozione della sola console e verifica HTTP/asset/health. Nessun login/chiave/providercall reale per collaudo. Rimuovere preview e risorse effimere, conservare prove e aggiornare le operazioni esistenti.
- **Predicted verification:** Immagine e sorgente esatte, otto health, sette ID invariati, metadata/database/credenziali preservati, diff e Markdown/link checks. Nessun commit/push implicito.
- **Completion criterion:** UI aggiornata e verificata nei limiti dichiarati, piano e operazioni chiusi, nessun servizio di prova lasciato attivo.

## Execution ledger

### Ledger rules

Baseline immutabile. Checkpoint append-only del leader con distinzione tra claim e prove; trace escluse dai pacchetti frozen. Nessuna fase conclusa sul solo rapporto dei writer.

### Phase 1 execution checkpoints

#### Checkpoint 2026-10-28: ricerca e stress test del lifecycle

- **Event:** Contratto congelato e avvio fase 2.
- **Planner prediction:** Recuperare UI esistente senza introdurre nuovi principal o paid automatico.
- **Subagent claims:** Locator e analyzer individuano primitive native, token callback, stato privato del controller, preset e regole manuali precedenti.
- **Orchestrator finding:** La diagnosi CSS deve ancora essere renderizzata; la copia attuale effettivamente non tenta fallback. Minting autorizzato via sessione non è paid via sessione: la matrice resta identica. La revoca alla chiusura active sarebbe invece un cambiamento improprio del lavoro in corso, perciò viene esclusa e il preset 1h limita le chiavi orfane.
- **Independently verified facts:** File UI, ApiKeyService/Request/Action e DRC letti; expire presets chiusi a quattro, request 1h respinta attualmente. Il controller corrente cancella il segreto ma non cancella il lavoro server alla chiusura. Branch e baseline confermati, status ignorato scritto, nessuna modifica al prodotto ancora effettuata.
- **Decision and impact:** Single writer per responsabilità, nessuna race. Espansione minima del preset server per rendere sicura l'auto-emissione richiesta. Test reali della geometria e del fallback necessari, non sostituibili da soli snapshot DOM.
- **Next action:** Deleghe disgiunte e verifica del risultato.

### Phase 2 execution checkpoints

#### Checkpoint 2026-10-28: slice integrate e correzioni confermate

- **Event:** UI dialog/chiavi, controller chat, preset PHP e documentazione implementati in file distinti.
- **Planner prediction:** Quattro responsabilità senza race; riuso dei principal e delle primitive esistenti.
- **Subagent claims:** Due writer frontend e un backend producono le slice; documentation-writer-a termina con errore di abort del provider senza edit. In assenza di cancellazione utente e dopo la terminazione, fallback documentale b completa gli otto documenti. Nessun altro ruolo usato per aggirare il fallback.
- **Orchestrator finding:** M-auto ripristina la centratura nativa, due step nello stesso dialog e copia legacy sono presenti. La credenziale automatica usa il controller privato e lo stato sincrono per cleanup idle contro active/unknown; 1h è firmato e persistito dal server. DRC/AGENTS estendono solo il vecchio vincolo manuale, senza indebolire la separazione paid/sessione. Una precisazione Markdown finale distingue retry automatico da nuova azione esplicita e issuance da visualizzazione.
- **Independently verified facts:** Lettura sorgenti e diff. Individuati e corretti: click sul bordo/scrollbar del dialog non deve essere backdrop; canStart deve continuare a rifiutare anche scope vuoti, non soltanto null; Tab/ShiftTab deve restare nel modal anche quando il comportamento UA portava su BODY. Prima suite leader: 1262 unit PASS, tre FAIL. Due fixture nuove sbagliavano timing/onToken della mutation e una risolveva Axios 500 invece di rifiutare con AxiosError; correzioni preservano conteggi e status/error sanitizzati, senza cambiare produzione per adattarla ai mock.
- **Decision and impact:** Tutti i fallimenti dei writer appartengono al task complessivo anche quando fuori dalla loro ownership. I loro run host non sono usati come prova di completamento: il leader riesegue i sei target root Make su snapshot immutabili. Nessuna palette o dipendenza nuova, nessuna migration o nuovo endpoint.
- **Next action:** Prove indipendenti e gate.

### Phase 3 execution checkpoints

#### Checkpoint 2026-10-28: prove deterministiche e browser completate

- **Event:** Delta corretto su source-v19, verifiche complete PASS.
- **Planner prediction:** Geometria reale, clipboard HTTP, isolamento e nessun avvio paid all'apertura.
- **Subagent claims:** Un helper privato limitato prepara Clover sui medesimi otto suite PHP e un preview HTTP solo sintetico; l'operatore prepara immagine prebuilt e baseline readonly senza promuoverla.
- **Orchestrator finding:** Le prime esecuzioni parallele fallivano per crun rootless ping_group_range/attach 500. La causa PHP distinta era il nuovo helper con filtro Docker privo di label=, corretto senza indebolire guard o cambiare l'harness storico. Verifiche serializzate risolvono il limite del runtime senza riavviare daemon o demo. Nessuna race del prodotto viene ignorata.
- **Independently verified facts:** Root Make: console lint (due warning preesistenti), formato, typecheck, 1270 unit test/65 file, export 16 route e 105 Playwright PASS. Otto suite Pest: 111 PASS/1125 asserzioni su PG18 testing privato, Pint 1122 PASS; Clover reale delta 2/2 e entrambe le classi modificate al 100%. Go auth -race PASS. UI delta 191/194, 98,45%, misurato per-linea HTML Istanbul e confrontato esattamente con summary JSON per ogni file. Due test mock dei guard privati PASS, nessuno skip nuovo. Otto Markdown, OpenAPI mirror e diff check PASS.
- **Decision and impact:** Browser Use su server sintetico separato mostra impostazioni e reveal centrati (0px di errore), mobile 320x568 con 16px input, scroll interno e nessun overflow orizzontale. Copy in contesto simulato HTTP esegue un evento legacy con selezione completa e successo. Chat apre con una sola chiave 1h, zero password/credenziale nel DOM o storage, capabilities/SSE ready e zero messaggi; chiusura idle revoca soltanto la propria chiave, lasciando attiva quella manuale. Conferma centrale anche su pagina scrollata (centro riferito all'area utile senza scrollbar). Screenshot e counters privati conservati. Preview fermato e testing DB/volume rimossi. Nessuna chiave, login o paid turn reale per collaudo.
- **Next action:** Judgment sul pacchetto e, solo dopo PASS, console-only rollout. Metadata baseline live corrente 53 tabelle/3012 righe, FFS 8/5, immagine nuova 1b8223..., sette container protetti inclusi gateway parent-skills e PHP invariati; costruita soltanto la console, non ancora attivata.

#### Checkpoint 2026-10-28: quality e security PASS

- **Event:** Entrambi i judgment read-only/response-only passano sul delta frozen.
- **Planner prediction:** Fase 3 richiede conformità, copertura e chiusura proporzionata della modifica auth/sensibile.
- **Subagent claims:** Quality-gate-a e security-review-specialist-a dichiarano PASS dopo verifica degli hash e del flusso sessione-emissione-Bearer distinto da paid via sessione.
- **Orchestrator finding:** Nessuna deroga necessaria. TTL 1h mantiene standard JWT/progetto e diritti precedenti, cleanup non interrompe un turno attivo o ambiguo, nessun token in cache/storage/URL/log. I test manual-entry eliminati appartengono alla UI rimossa su richiesta, non a una riduzione per ottenere verde: 53 casi controller restano invariati e i nuovi scenari coprono lifecycle/permessi. Tre righe UI non coperte non scendono sotto il gate.
- **Independently verified facts:** Pacchetto `/home/lorenzo/.cache/envai-api-key-dialogs-20261028/evidence/api-key-dialogs-review-package.json`, SHA-256 `86573d262d37005091fee4c1fc1d73126f41bd29dbd6d3f2e8197adecdfe1011`; 39 file presenti e uno eliminato confermati dal leader dopo i verdict, profili privati e immagine esatta invariati. Solo tre chiarimenti Markdown in due DRC dopo S19, nessuna modifica eseguibile. Advisory non bloccanti: centratura rispetto a clientWidth utile, una revoca fallita resta limitata da exp, browser non equivalgono a un provider reale. Copertura raw riarchiviata da una ripetizione indipendente di 1270 test identici; mapping cambiato 191/194 e righe scoperte identiche all'originale.
- **Decision and impact:** Quality cursor al contenuto identificato da 86573d26..., security PASS; autorizzata dal leader la sola promozione console, con confronto completo righe extra rispetto al semplice riepilogo conteggi del target.
- **Next action:** Console-only up e postflight indipendente, senza minting reale o DML.

### Phase 4 execution checkpoints

#### Checkpoint 2026-10-28T14:12:05+01:00: demo aggiornata, dati preservati

- **Event:** Console nuova servita sulle due origini; task completato.
- **Planner prediction:** Fase 4 sostituisce solo la console e preserva sette servizi, dati e credenziali.
- **Subagent claims:** Operatore esegue un solo root Make console-demo-up con approvazione CLI, poi utility di confronto completo dei metadata; nessuna DML o credential test.
- **Orchestrator finding:** Non basta lo stato healthy o il conteggio delle righe: il leader legge i due full-compare e confronta anche tutti gli asset referenziati delle pagine richieste attraverso HTTP reale.
- **Independently verified facts:** Container console `0ad97d5300e9d4b4a89f8d041aadea98c6c29eff648a883f618d4215651a8d8d`, immagine `sha256:1b8223f708209a70c73a3d2ca85faa7fd093cd63e3b40a85ef9c6acd3407dda2`; export 125 file, tree SHA-256 `8969c149fe79efd1d6d223fc9d5e65b2e838050be24eaaa9cd9c369ffc23ed0a`. Otto health e sette ID protetti invariati, incluso gateway 35549... con parent skill fix. PHP live-bind uguale S19 per i due file 1h, senza restart. Ledger 63 e grant 52/12 invariati. Full compare business: equal true, 53 tabelle/3012 righe; FFS equal true, 8/5; zero audit aggiunti, api_keys sette prima/dopo. Il leader verifica su VPN e loopback HTML esatto e 13 asset per api-keys, 15 per team/test. Sorgenti frozen invariati, Git HEAD/indice invariati.
- **Decision and impact:** Solo console aggiornata, nessuna migration/seed/reset/key mint/login/provider/paid turn reale. Data e modifiche utente preservate. Console, gateway e altri servizi lasciati accesi; preview e testing rimossi. Copie temporanee dipendenze eliminate, raw coverage e export congelato conservati, alias browser temporaneo rimosso.
- **Next action:** Aggiornare le due operazioni pertinenti già esistenti e consegnare; commit/push non richiesti.

## Plan-variation ledger

### Variation V-001: verifiche serializzate sul runtime disponibile

- **Baseline reference:** Fase 3, snapshot privati e verifica indipendente.
- **Discovered evidence:** Avvii Podman paralleli falliscono con crun EINVAL su ping_group_range e attach 500; limite di memoria/cgroup conferma l'opportunità di non sommare i tre carichi. Il filtro errato del solo helper Clover è un difetto distinto e riprodotto con Docker readonly.
- **Decision:** Serializzare PHP, console e Go, mantenendo Podman dove compatibile; correggere soltanto il prefisso label= del nuovo helper, con due regressioni mock. Nessuna modifica al runtime globale.
- **Scope and downstream impact:** Nessun cambiamento al prodotto o ai test richiesti, tutti i casi vengono eseguiti; soltanto sequenza e tooling privato.
- **Approval:** Entro il piano già approvato, nessuna nuova capacità o operazione sulla demo.
- **Resolution:** Chiusa nel checkpoint deterministico PASS.

## Closure evidence

### Final outcome

Completato e attivo sulla demo: popup centrati e contenuti raggiungibili, chiavi manuali in due step con copia moderna/legacy/manuale veritiera, chat con emissione automatica di una chiave progetto 1h soltanto su Apri chat e invio pagato separato. Nessuna nuova capacità o autenticazione paid via sessione. Aggiornata soltanto la console; dati, sette servizi e gateway parent-skills preservati. Codice locale non committato né pubblicato in questo task.

### Quality and security evidence

Quality-gate-a PASS e security-review-specialist-a PASS sul pacchetto SHA-256 `86573d262d37005091fee4c1fc1d73126f41bd29dbd6d3f2e8197adecdfe1011`, entrambi read-only/response-only. Prove sotto `/home/lorenzo/.cache/envai-api-key-dialogs-20261028/evidence/`: log dei sei target, Clover reale, coverage delta e raw HTML/summary in console-coverage-final, screenshot/counters Browser Use, full metadata compare e leader-live-http-proof.json. UI 98,45%, PHP 100%; 1270 unit, 105 browser, 111 Pest/1125 asserzioni, Pint e Go auth PASS. Nessun nuovo skip o test indebolito. Sole chiusure Markdown: test e coverage eseguibili N/A, lint/link/diff statici.

Nessun test con nuova chiave reale della demo, turno SSE pagato o provider live, nessuna CI remota dichiarata. Browser con fixture e HTTP statici reali restano prove distinte. Il fallimento iniziale e le correzioni non sono cancellati dal ledger.

### Operation record

Aggiornate le operazioni [console e chiavi API](../operations/2026-10-23-console-management-demo-refresh.md) e [chat di prova](../operations/2026-10-24-console-team-test-chat.md), senza creare una terza operazione parallela o duplicare il ledger del piano.
