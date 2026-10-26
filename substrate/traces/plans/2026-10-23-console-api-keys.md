---
document_type: mycelium-plan
plan_id: 2026-10-23-console-api-keys
status: completed
created_at: 2026-10-23
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-10-23
last_updated_at: 2026-10-23
---

# Chiavi API di progetto nella console

## Current execution snapshot

- **Status:** Completed.
- **Baseline identity:** `2026-10-23-console-api-keys`, versione 1, compilata dalle ricerche read-only verificate dal leader.
- **Execution baseline:** HEAD `5a6c6d88a2bff9deedd6c4b16b84acbed08fc34b` e snapshot del worktree non committato in `/home/lorenzo/.cache/envai-console-api-keys-20261023/baseline`.
- **Active phase:** Tutte le fasi completate.
- **Last verified checkpoint:** Phase 3: demo promossa, token QA mostrato una volta, revoca reale 204 e credenziale rifiutata con 401; risorse QA rimosse.
- **Last successful checks:** Sei target console, 623 unit test, 62 browser test; 48 test helper privati; quality e security PASS. Health, binding, hash sorgenti e prova browser reale PASS.
- **Open blockers:** Nessuno.
- **Required approvals and gates:** UI e branch approvati dall'utente; segnalata l'aggiunta Redis interno per rendere operativa la revoca. Nessun nuovo diritto o backend API. Sei target console, test helper runtime, quality delegata e security focalizzata sul runtime e sul trattamento del segreto prima della promozione.
- **Next action:** Consegna all'utente della sezione sulla demo; nessun commit, push o merge richiesto.

## Planner baseline

### Problem statement

La console non ha una sezione chiavi API. Laravel espone già elenco, creazione con token una tantum e revoca per tutte le persone autorizzate sul progetto, inclusi i company user assegnati. Non va replicato il vincolo admin usato per creare progetti.

### Research and evidence

- [Tenancy directive](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md) e [aspettativa di accesso](../../../apps/control-plane/substrate/expectations/auth/EXP-company-project-access-and-accountability.md): chiavi del progetto, gestione umana, nessuna dipendenza dal creatore.
- [Auth directive](../../../apps/control-plane/substrate/directives/auth/DRC-envai-aaas-auth-and-workspace-isolation.md): token mostrato una volta, hash soltanto persistito, revoca e denylist.
- Actions, FormRequest, Resource, Policy e test ApiKey in `apps/control-plane/` confermano campi e permessi. `ApiKeyService::revoke` salva revoked_at e chiama Redis senza dipendere dal cache store Laravel.
- Contratto corrente in `packages/contracts/openapi.yaml`: elenco non paginato sotto data, creazione 201 con data.token, revoca 204; nome massimo 255, scope fisso completions:write, expires_at 30d/90d/1y/never.
- [Operazione console esistente](../operations/2026-10-23-console-management-demo-refresh.md): demo VPN privata, Makefile root e harness privato, dati e binding da preservare.

### Hypotheses, decisions, and rationale

- Riusare esclusivamente API Laravel e sessione/CSRF con header progetto; nessun bearer per gestire chiavi, nessuna chiamata a provider o modifica schema.
- Conservare il token solo in stato locale effimero. Non deve essere risultato/variabile della mutation cache, dato della query cache, storage, URL, log o stato persistito. Lo stato viene distrutto a chiusura, navigazione, cambio progetto/utente e logout; le risposte tardive non devono ripristinarlo.
- Elenco con nome, ID, scope, stato, date; nessun token ricostruito o inventato come suffisso. La revoca è esplicita e confermata. Non esporre modifica o cancellazione definitiva inesistenti.
- La VPN usa HTTP: copia clipboard automatica può essere indisponibile. Offrire selezione manuale con messaggio, senza richiedere un cambio di TLS o permessi browser.
- La revoca deve funzionare nella demo: Redis dedicato, volatile, interno e senza porte host, riusando la scelta immagine esistente del repository. Non usare Redis condivisi. Preservare database, volume, credenziali, FFS e bind; è prevista la ricreazione del control-plane per configurare il nuovo host Redis.
- Rischi principali: fuga del segreto attraverso cache o errori, risposte tardive dopo cambio identità, revoca segnalata come riuscita senza 204, segreti in screenshot, guard runtime indeboliti e uso accidentale di chiavi utente durante QA. Testare con token sintetici; nei test reali non stampare il token e revocare soltanto la chiave QA.

### Planned phases

#### Phase 1: sezione console e scope documentato

- **Objective:** Elenco, creazione e revoca disponibili a ogni sessione autorizzata sul progetto.
- **Planner predictions:** Nuova route `/api-keys/`, componenti e servizi dedicati, messaggi italiani, voce sidebar, test di pagina/API/cache/lifecycle e browser. Minimi aggiornamenti a AGENTS, DRC, EXP e guida per registrare la nuova estensione richiesta.
- **Proposed steps:**
  1. Delegare una sola implementazione frontend, preservando la base non committata.
  2. Isolare parsing metadati dal token, usare stato locale e guard sincroni per identità e scope.
  3. Aggiungere test positivi, negativi, pending, errore, revoca, copie e transizioni.
- **Predicted verification:** Sei target root console, coverage delta almeno 80%, confronto con snapshot, controllo assenza token sintetico in cache/storage/URL/log.
- **Completion criterion:** Verifica indipendente e quality PASS per il delta console.

#### Phase 2: Redis privato della demo

- **Objective:** Soddisfare la dipendenza reale della revoca senza cambiare il backend.
- **Planner predictions:** Soltanto harness privato in `/home/lorenzo/.cache/envai-console-demo-20261022/`: Compose, guard, Makefile e test. Nessuna mutazione runtime prima dei gate.
- **Proposed steps:**
  1. Preparare un Redis interno dedicato e configurazione host Laravel, con snapshot privato dei helper non segreti.
  2. Estendere i controlli di ownership, health e configurazione senza indebolire le verifiche FFS e bind già esistenti.
  3. Aggiungere target limitati e test offline per servizio, rete, esposizione e preservazione dei dati.
- **Predicted verification:** Test helper precedenti e nuovi, validazione Compose senza stampare environment risolto, test sintassi, quality e security read-only sui helper e sul segreto frontend.
- **Completion criterion:** Package privato congelato e verificato, approvato per promozione dal leader.

#### Phase 3: promozione e prova reale

- **Objective:** Nuova sezione operativa sulla stessa VPN, lasciando accesa la demo richiesta.
- **Planner predictions:** Nuovi container console e Redis e ricreazione control-plane per variabili Redis; PostgreSQL, FFS ed edge, volume, credenziali e bind invariati. Nessuna migration o seed.
- **Proposed steps:**
  1. Promuovere soltanto il package accettato tramite Makefile root e target privati limitati.
  2. Verificare health, binding, cookie/CSRF e connettività Redis; sincronizzare denylist con il comando esistente se necessario.
  3. Provare una chiave QA nella UI senza estrarne il token in output, verificare one-time reveal e revoca, poi eliminare il solo progetto QA.
  4. Preservare prove, rimuovere test resource effimere e aggiornare l'operazione esistente.
- **Predicted verification:** Prova UI reale, elenco dopo reload senza token, revoca 204, metadato revoked e mancata autorizzazione della sola chiave QA su lettura non a pagamento se il test sicuro è disponibile; confronto inventario e sorgenti congelati.
- **Completion criterion:** Gate richiesti PASS e demo verificata; eventuali limiti espressi senza dichiarazioni false. Nessun commit, push o merge.

## Execution ledger

### Ledger rules

Il baseline sopra rimane immutabile. Solo il leader aggiunge checkpoint materiali con claim distinti dai fatti verificati e registra i gate sul delta rispetto allo snapshot.

### Phase 1 execution checkpoints

#### Checkpoint iniziale: baseline e contratto verificati

- **Event:** Inizio implementazione dopo conferma utente.
- **Planner prediction:** Riuso API esistenti e protezione del token.
- **Subagent claims:** Locator-b e analyzer-b confermano contratti e mancanza Redis.
- **Orchestrator finding:** Endpoint e policy sufficienti, scope UI prima escluso ma ora richiesto esplicitamente; la demo non può completare la revoca senza Redis.
- **Independently verified facts:** Letti Action, Request, Resource, Policy, ApiKeyService, contratti, test e harness; snapshot sorgenti salvato senza segreti.
- **Decision and impact:** Implementazione frontend e preparazione runtime in parallelo con ownership disgiunte, nessuna promozione prima dei gate.
- **Next action:** Delegare le due implementazioni.

#### Checkpoint verifiche console: Phase 1 completata

- **Event:** Sezione implementata e gate superati.
- **Planner prediction:** API esistenti, segreto effimero, scope di progetto e diritti umani invariati.
- **Subagent claims:** Frontend e test consegnati; prima sintesi riportava erroneamente otto nuovi browser test.
- **Orchestrator finding:** Confronto sorgenti e test con snapshot, tutti i vecchi spec E2E byte-identici. Aggiunti sette casi nel nuovo spec, incluso mobile. Corrette prima del gate navigazione e risposta tardiva della revoca, font mobile del token, successo solo su 204 e copy che limitava falsamente la chiave ai soli turni chat.
- **Independently verified facts:** Sei target root rieseguiti dopo le correzioni finali, 623 unit test e 62 browser test PASS, lint pulito. Coverage frontend del delta 186/189 linee eseguibili, 98,41%; complessiva 96,72%. JSON, HTML e log nella directory verification privata.
- **Decision and impact:** Phase 1 accettata. Delta pubblico di 28 file congelato a `d03e0239eb115e2ed7b899e01496ed381a72554b2658b0ea30239ef4b49b4f59`.
- **Next action:** Promuovere soltanto insieme al runtime necessario verificato in Phase 2.

### Phase 2 execution checkpoints

#### Checkpoint verifiche runtime: Phase 2 completata

- **Event:** Package Redis preparato e verificato, senza modificare i container attivi.
- **Planner prediction:** Configurazione privata isolata e nessuna modifica a backend o database.
- **Subagent claims:** Otto file privati modificati o aggiunti, baseline non segreto e rollout limitato a Redis e control-plane.
- **Orchestrator finding:** Letti config, guard, target Make, rollout verifier e test; diff Compose limitato al nuovo Redis e alla connettività del control-plane. Network dedicato interno, nessuna porta o volume Redis persistente, hardening e risorse limitate. Ownership, FFS e guard listener prima delle credenziali mantenuti.
- **Independently verified facts:** Target root/privato demo-api-keys-prepare-checks PASS: 16 test FFS, 13 HTTP guard e 19 Redis. Trace Python indipendente: 255/279 nuove o modificate linee eseguibili coperte, 91,40%. Configurazione e bash-n PASS. Demo ancora con i cinque container originali.
- **Decision and impact:** Phase 2 accettata. Package privato `31bb33c40e305c192db33aa474a4add75c2c0a7a349029ac2c1503ec56671fd4`; combinato di 36 file `360d0a59b274e21dcd78376c74810797e8fc9eab96d55a6f1c87963af828f91f`. Quality-gate-b PASS e security-review-specialist-b PASS sul package combinato. Entrambe le review read-only e response-only; security motivata da segreti nuovi e configurazione runtime auth, non da UI generica.
- **Next action:** Leader autorizza il flag CLI di promozione del solo package congelato; poi prova reale con una chiave QA, senza stamparla.

### Phase 3 execution checkpoints

#### Checkpoint consegna: Phase 3 completata

- **Event:** Package promossi senza modifiche ai sorgenti congelati, demo operativa.
- **Planner prediction:** Nuovo Redis interno, ricreazione control-plane e console, preservazione PostgreSQL, FFS, edge e dati; verifica reale senza mostrare token negli output.
- **Subagent claims:** Promozione e controlli runtime riusciti. Il report dell'operatore ha riportato un ID PostgreSQL troncato e non affidabile, non accettato dal leader.
- **Orchestrator finding:** La configurazione runtime soddisfa la dipendenza della revoca senza cambiare il backend. La sezione è raggiungibile sulla VPN e il flusso completo funziona.
- **Independently verified facts:** Eseguiti demo-check e demo-check-edge-bindings; sei servizi healthy, rete denylist interna con esattamente Redis e control-plane, nessuna porta host Redis e bind edge invariati. docker inspect e confronto con snapshot confermano PostgreSQL `2e3fb8c1aedcba80b96c0fdf382155f6d0e54b4f7d10dcc1f55c130207d6e163`, FFS ed edge invariati. Console `01d4c6f0305b45b2e42b0d39ee361fcbdc21a78bb0a025b8577e14d17967c308`, control-plane `4002cac9e3dfe5dc912af3798cdd987e0b2a1ed3dc1a3ebcb6ea213a5165deb5`, Redis `56876938ec9e93087ed97c6a1d0b56369365f417b7792b1fbf6eca18a01ad164`.
- **Independently verified facts:** Login reale, progetto QA dedicato, creazione chiave via UI 201, unico campo token e nessuna persistenza in storage/URL. A 320 px documento largo 320 e input token 16 px, selezione manuale disponibile su HTTP. Dismiss e reload non ripristinano il token; GET elenco 200 senza campo token. La sola credenziale QA autorizzava GET workspaces 200 prima della revoca e riceve 401 dopo; UI con conferma, DELETE 204 verificato nel performance log e metadato revoked persistito. Il token non è stato stampato o salvato; rimossa la sua copia temporanea dalla memoria del test. Il solo progetto QA è stato eliminato previa verifica ID, nome e company, cleanup completed 200. I due progetti rimasti non sono stati modificati.
- **Decision and impact:** Phase 3 accettata. Il leader ha riconfrontato tutti i 36 file con i manifest dei gate, conservato 161 artefatti di verifica senza match di token reali, rimosso workspace/dipendenze/rete dei test e lasciato i sei servizi demo accesi. Nessuna migration, seed, reset, chiamata a provider o modifica dei vecchi segreti.
- **Next action:** Aggiornare operazione esistente e consegnare il link alla sezione.

## Plan-variation ledger

Nessuna variazione dal baseline.

## Closure evidence

### Final outcome

Elenco, creazione con token mostrato una volta e revoca disponibili su [Chiavi API della demo VPN](http://100.115.67.57:8111/console/api-keys/). Matrice dei permessi invariata, inclusi company user assegnati. Nessun commit, push o merge. Implementazione e runtime verificati; risorse QA rimosse e demo utente lasciata accesa.

### Quality and security evidence

- Package combinato `360d0a59b274e21dcd78376c74810797e8fc9eab96d55a6f1c87963af828f91f`, pubblico `d03e0239eb115e2ed7b899e01496ed381a72554b2658b0ea30239ef4b49b4f59`, privato `31bb33c40e305c192db33aa474a4add75c2c0a7a349029ac2c1503ec56671fd4`. Ricomputati dopo rollout e prova reale, senza drift.
- Deterministic pass indipendente: sei target console PASS, 623 unit e 62 browser test; coverage esatta delta frontend 98,41%, delta helper privati 91,40%; 48 test helper, Compose e sintassi PASS. Nessun test rimosso o saltato.
- Judgment quality-gate-b PASS e security-review-specialist-b PASS, entrambi read-only e response-only. Non-blocking hardening: Redis senza password solo su rete dedicata interna con unico peer control-plane; HTTP rimane limitato a VPN e loopback, senza nuovo TLS in questo scope.
- E2E simulano Laravel; la successiva prova browser con API reali dimostra creazione, one-time reveal, reload, revoca 204 e rifiuto 401 della sola chiave QA su una lettura non a pagamento. Nessuna prova di esecuzione a pagamento, provider o stream ATP.
- Coverage HTML, riepiloghi, mapping delta, log e snapshot runtime conservati in `/home/lorenzo/.cache/envai-console-api-keys-20261023/verification/`. Revisione finale Markdown, link relativi e git diff --check PASS; 30 file repository nel delta autorizzato, incluso piano e aggiornamento operativo, e nessun cambiamento a HEAD o indice.

### Operation record

Aggiornata l'[operazione console gestionale](../operations/2026-10-23-console-management-demo-refresh.md) con questa estensione e collegamento al piano.
