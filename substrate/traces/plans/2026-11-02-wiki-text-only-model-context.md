---
document_type: mycelium-plan
plan_id: 2026-11-02-wiki-text-only-model-context
status: completed
created_at: 2026-11-02
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-02
last_updated_at: 2026-11-02
---

# Contesti wiki testuali senza payload immagine

## Current execution snapshot

- **Status:** Completed, codice pubblicato con CI e immagini verdi.
- **Baseline identity:** Piano omonimo, baseline versione 1, 2026-11-02.
- **Execution baseline:** `alpha`, HEAD `698fb34b004089455faed6609d1431811ba79080`.
- **Active phase:** Nessuna; tutte le fasi completate.
- **Last verified checkpoint:** Commit remoto, CI, immagini e preservazione verificati.
- **Last successful checks:** 35 package e 2557 test/subtest pass, 172 skip
  preesistenti, zero failure; vet, gofmt, Markdownlint e diff check pass;
  copertura delta 230/260 linee strumentate e 204/219 statement.
- **Open blockers:** Nessuno.
- **Required approvals and gates:** Risolti: autorizzazione diretta, membership
  e bypass verificati prima del push; quality/security PASS, CI e build PASS.
  Nessun deploy o retry a pagamento autorizzato da questo task.
- **Next action:** Nessuna implementazione pendente; eventuale deploy o
  verifica dei vecchi errori richiede un nuovo ambito operativo.

## Planner baseline

### Problem statement

L'utente accetta esplicitamente l'assenza delle informazioni visive e chiede
che i contesti dei modelli non includano immagini. La diagnosi precedente
identifica grandi data URI JPEG nel Markdown OCR, inviati come normale testo
al classificatore. La fonte canonica deve restare completa e immutata;
soltanto la rappresentazione destinata al modello diventa testuale.

### Research and evidence

- Quattro locator-b hanno ricercato direttive, aspettative, tracce e codice;
  analyzer-b e pattern-finder-b hanno ricostruito i punti di ingresso.
- `internal/wiki/classifier.go` e `classifier_pages.go` costruiscono lo stato
  Decisions piatto, root e pagina. QUERY invia metadati di catalogo separati.
- `internal/orchestrator/summary.go` verifica SHA-256 contro il contenuto
  originale, poi costruisce il messaggio per ScaleDown.
- `internal/orchestrator/managed_inbox.go` legge una fonte bound prima del
  leader e invia la stessa fonte ai tre proposer e ai retry eleggibili.
- `internal/orchestrator/wiki_tools.go` e `managed_run.go` serializzano gli
  output wiki per retrieval e outbox. Le letture canoniche e le mutazioni
  risiedono in `internal/wiki/tools.go` e devono restare invariate.
- `ChatAttachments/MessagePreparation.php` contiene un esempio di proiezione
  che mantiene alt text e rende esplicita l'omissione visiva; non va cambiato.
- DRC infrastrutturale, auth, orchestrazione, chat-context e client-tools
  richiedono isolamento, metadati senza contenuti, costo e recovery corretti.
  Le tre EXP presenti non impongono immagini nei contesti wiki. Le vecchie
  clausole team-null e route run sono superseded da AGENTS e contratti attuali.
- La precedente policy di Markdown verbatim nei prompt è aggiornata dalla
  scelta esplicita dell'utente; nessuna autorità sullo storage viene cambiata.

### Hypotheses, decisions, and rationale

- Complessità medium+: cambia una superficie centrale dei contesti modello
  e deve preservare checksum, riepiloghi pronti e recovery a esito incerto.
- Proiettare copie destinate al provider, mai il documento letto, archiviato,
  scaricato o usato per calcolare il binding canonico.
- Omettere i payload inline `data:image/...;base64,...`, inclusi i formati
  prodotti dall'OCR. Conservare testo, alt/caption, ordine, Unicode e spazi
  al di fuori delle immagini. Esplicitare che il contenuto visivo è omesso.
- Non trattare normali stringhe base64 o allegati chat come immagini wiki.
  Nessuna conversione/OCR supplementare o nuovo asset/provider è richiesto.
- Un helper coeso e stdlib deve essere condiviso tra i punti di costruzione
  dei contesti; nessuna nuova dipendenza, tassonomia, fallback o retry.
- Applicare i limiti byte alla rappresentazione effettivamente inviata.
  Continuare a rifiutare testo ancora troppo grande, senza troncatura.
- La summary deve verificare l'hash originale prima di derivare il testo
  modello; la provenienza mantiene checksum e revisione della fonte intera.
- Preservare i checkpoint ready senza nuove chiamate e quelli unknown senza
  replay; non cambiare versioni prompt, modelli, nonce o dati esistenti.
- Leader e proposer, compresi i retry consentiti, ricevono il medesimo testo
  derivato dalla medesima fonte bound. Il prepared summary resta autorevole.
- I risultati dei tool possono avere una proiezione esplicita per il modello,
  ma non devono presentare il checksum canonico come hash del testo derivato.
  Le API e le letture canoniche restano integre e autorizzate come prima.
- Non cambiare la policy delle immagini native nelle chat, dei client tools
  o della generazione immagini. I payload wiki restano dati non attendibili.
- A è indisponibile per il provider DeepSeek nella sessione e C è escluso
  dall'utente. Una sola implementazione B evita un race non praticabile.

### Planned phases

#### Phase 1: baseline e contratto

- **Objective:** Confermare ambito, branch e invarianti.
- **Planner predictions:** Delta Go con test sintetici e piccola documentazione.
- **Proposed steps:** Status record, sincronizzazione alpha, quattro ricerche,
  analisi call-chain e controllo dell'eccezione repo-admin per pubblicazione.
- **Predicted verification:** Git status/diff/hash, GitHub membership e ruleset,
  lettura sorgenti e standard. Nessuna operazione su produzione.
- **Completion criterion:** Otto file preesistenti preservati e contratto chiaro.

#### Phase 2: proiezione e test

- **Objective:** Escludere immagini da tutti i contesti wiki applicabili.
- **Planner predictions:** Nuovo helper Go e test; collegamenti in classifier,
  summary, managed inbox e serializzazione tool, senza nuovi campi pubblici.
- **Proposed steps:** Delegare a B; verificare con fixture normali, Unicode,
  immagini multiple, payload grandi, errori, replay e integrità degli originali.
- **Predicted verification:** Root Make, test race dei package wiki/orchestrator
  e dipendenze; suite Go completa, vet, copertura delta almeno 80%.
- **Completion criterion:** Nessun payload immagine nelle chiamate fake, testo
  non immagine completo e fonti originali/binding intatti, test verdi.

#### Phase 3: gate, documentazione e push

- **Objective:** Verificare e pubblicare il solo delta autorizzato su alpha.
- **Planner predictions:** Documentazione minima in wiki e validation; tracce
  escluse dai pacchetti quality/security e modifiche preesistenti non staged.
- **Proposed steps:** Parent esegue deterministic pass, quality-b e security-a;
  correggere soltanto tramite B; rifare hash/policy prima del commit e push.
- **Predicted verification:** Copertura, diff/Markdown, nessuna nuova skip;
  tutti i gate PASS, push normale senza force e attesa CI/release/build.
- **Completion criterion:** Commit remoto verificato con CI verde; nessuna PR,
  deploy, nuovo OCR o indicizzazione a pagamento impliciti.

## Execution ledger

### Ledger rules

Baseline immutabile; appendere soltanto evidenze materiali. I claim del writer
non equivalgono a test indipendenti. Solo l'orchestrator aggiorna il piano.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-02: baseline e autorizzazione verificati

- **Event:** Phase 1 completata senza modifiche applicative.
- **Planner prediction:** Solo rappresentazione modello, non storage canonico.
- **Subagent claims:** Call-chain e helper esistenti localizzati; nessun helper
  Go wiki equivalente trovato, suggeriti punti di proiezione dopo il binding.
- **Orchestrator finding:** L'hash summary va calcolato sul contenuto originale;
  normalizzare le letture canoniche romperebbe i vincoli di provenienza.
- **Independently verified facts:** Alpha sincronizzato a HEAD baseline; otto
  hash preservati; account lucanori maintainer attivo del team repo-admin
  ID 17562211; ruleset organizzativo 13725978 attivo su alpha con bypass
  always dello stesso team. L'utente autorizza esplicitamente push diretto.
- **Decision and impact:** Procedere con singolo writer B; mantenere modelli,
  checkpoint, API, storage e visione chat invariati. Il race è escluso dai
  vincoli di disponibilità, non da una delega a ruoli generici.
- **Next action:** Implementazione B, verifiche indipendenti e gate.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-02: proiezione e preservazione verificate

- **Event:** Phase 2 completata dopo una correzione specializzata di edge case.
- **Planner prediction:** Proiettare solo le copie per i modelli, preservando
  contenuto canonico, binding e politiche di recovery.
- **Subagent claims:** B introduce helper stdlib, integrazioni nei quattro
  percorsi modello e test sintetici; nessun file di storage viene cambiato.
- **Orchestrator finding:** Diff e file completi confermano la verifica
  checksum summary prima della proiezione e serializzazione tool su copia
  con UseNumber. Una continuazione bare-URI poteva consumare testo successivo:
  la correzione delegata rende la continuazione multilinea delimiter-aware.
- **Independently verified facts:** Root Make suite Go completa con race e
  coverprofile: 35 package, 2557 test/subtest pass, 172 skip esistenti, zero
  failure. Vet su tutti i package, gofmt sui 15 file Go delta, Markdownlint
  con eccezione MD013 documentata e git diff --check passano. Delta coverage
  indipendente 230/260 linee (88.46%) e 204/219 statement (93.15%).
- **Decision and impact:** Accettare il delta implementato, senza nuove skip,
  dipendenze o modifiche di storage. I due test di policy aggiornano solo
  stringhe conformi alla nuova scelta utente e mantengono le altre asserzioni.
- **Next action:** Congelare 17 file per review, escludendo tutte le tracce.

La verifica usa il fallback Docker dopo l'incompatibilità Podman/SELinux
stabilita nella sessione. Il progetto locale è `envai-text-only-context`;
GCC e musl sono installati solo nel container effimero di test e i test
girano con UID/GID dell'host. Nessuna chiave provider, DB condiviso, chiamata
live o risorsa di produzione è usata. Le risorse effimere vanno rimosse
alla chiusura. Evidenza privata in `tmp/wiki-text-only-context-20261102/`.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-02: gate indipendenti PASS

- **Event:** Quality e security chiusi sul pacchetto congelato v1.
- **Planner prediction:** Nessuna trasformazione dello storage canonico né
  ampliamento di scope, con revisioni indipendenti dopo i test del parent.
- **Subagent claims:** Quality-gate-b PASS; security-review-specialist-a PASS,
  entrambi read-only e response-only, con verifica degli hash dei 17 file.
- **Orchestrator finding:** Nessun finding bloccante. L'eventuale perdita di
  contenuto visivo nei risultati o nelle future riscritture di artifact è
  il rischio semantico accettato, non una modifica dello storage da parte
  della proiezione. Non è una garanzia di preservazione semantica delle
  future riscritture autorizzate dagli agenti.
- **Independently verified facts:** Il pacchetto
  `tmp/wiki-text-only-context-20261102/review-package.json`, SHA-256
  `cc69dff372246db58564e08851951aaf17fc9ac60437cc9f59758e16410d5533`,
  contiene 15 file Go e due documenti, esclusi tutti i trace e i dati privati.
  Full race, vet, gofmt, Markdown/diff e copertura sono quelli verificati
  nel checkpoint precedente. Nessuna modifica è intervenuta durante i gate.
- **Decision and impact:** Gate accettati; cursore quality avanzato al delta
  v1. Pubblicazione ancora subordinata a refetch e riverifica membership,
  bypass, account e hash. Nessuna PR, force-push o cambio delle policy.
- **Next action:** Cleanup, commit selettivo e push normale su alpha, quindi CI.

#### Checkpoint 2026-11-02: pubblicazione e chiusura verificate

- **Event:** Phase 3 completata su alpha senza PR.
- **Planner prediction:** Pubblicare soltanto il delta verificato dopo tutti
  i gate, senza coinvolgere modifiche precedenti o sistemi di produzione.
- **Subagent claims:** Nessun ulteriore claim; la pubblicazione è del parent.
- **Orchestrator finding:** I 17 file del commit sono esattamente quelli
  congelati e revisionati, e i loro hash coincidono con snapshot e worktree.
- **Independently verified facts:** Account lucanori, membership attiva del
  team 17562211 e bypass always 13725978 sono stati riverificati prima del
  push normale. HEAD remoto alpha e locale sono
  `f1a34ae89414c0c6696888f28366f11caf14ae4a`. Release CI `41450887220`
  passa tutti gli otto job, incluso golangci-lint. Docker publish
  `41451533305` passa build, vulnerability/secret scan e promozione dei tre
  componenti, pubblicando `v2.0.1-alpha.2`. Registry execution image
  `sha256:80d0e561a20811df41ab3df58cbcfbf695ed5e9568fa95d0ebfba0d254f6604c`
  espone versione e revisione esatte. Risorse effimere dei due progetti
  locali di test eliminate, altri vecchi progetti/caches non toccati.
- **Decision and impact:** Codice pubblicato e task chiuso. I sette file
  preesistenti non correlati restano byte-identici; il contenuto originale
  dell'operation record è ricostruibile con lo SHA baseline dopo aver tolto
  solo la nuova estensione/frontmatter. Tutti sono esclusi dal commit.
- **Next action:** Nessuna; non eseguire deploy o retry senza nuovo ambito.

## Plan-variation ledger

Nessuna variazione dei requisiti approvati.

## Closure evidence

### Final outcome

Completato e pubblicato su alpha nel
[commit f1a34ae](https://github.com/digitalygo/envai-teams/commit/f1a34ae89414c0c6696888f28366f11caf14ae4a).
La [release v2.0.1-alpha.2](https://github.com/digitalygo/envai-teams/releases/tag/v2.0.1-alpha.2)
è disponibile, non deployata da questo task. Non è stata riprovata nessuna
fonte reale o chiamata provider. Il successo dei test sintetici non certifica la
risoluzione di tutti i precedenti HTTP 400 a runtime.

### Quality and security evidence

- Pacchetto v1, SHA-256
  `cc69dff372246db58564e08851951aaf17fc9ac60437cc9f59758e16410d5533`.
- Deterministic pass del parent: full Go race, vet, gofmt, Markdown e diff
  PASS; 230/260 linee (88.46%), 204/219 statement (93.15%).
- Quality-gate-b PASS, focused read-only response-only.
- Security-review-specialist-a PASS, focused read-only response-only.
- CI release e immagini PASS, nessun test o gate quality/security saltato.
- Nessun test rimosso/saltato, nuova dipendenza, schema o segreto modificato.
- Gli strumenti standalone mancanti localmente restano un limite dichiarato;
  il golangci-lint obbligatorio in CI è passato.

### Operation record

Aggiornata la
[traccia esistente del classificatore](../operations/2026-10-19-single-document-decisions-classification.md)
con la nuova scelta testuale e la verifica. L'estensione resta locale per
non includere nel commit i delta preesistenti della medesima traccia.
