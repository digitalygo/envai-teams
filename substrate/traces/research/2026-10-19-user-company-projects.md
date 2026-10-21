---
document_type: mycelium-research
status: completed
created_at: 2026-10-19
baseline_commit: 2e388c28db9a2b5ffb87395459e6571cebac833b
working_branch: feature/user-company-projects
scope: Pianificazione del modello utenti multi-company, progetti e credenziali di progetto
---

# Utenti, company e progetti: analisi del modello attuale

## Ambito

Ricerca in sola lettura sul monorepo Envai Teams. Nessuna implementazione, esecuzione di test applicativi, chiamata a provider, modifica di database o pubblicazione. Il branch è stato aggiornato in fast-forward rispetto a `origin/alpha` prima dell'analisi. `.ai-telemetry/` e `apps/execution-plane/coding-load-test` rimangono non tracciati e fuori dal task.

Fonti normative: [AGENTS.md](../../../AGENTS.md), [contribuzione](../../../.github/CONTRIBUTING.md), direttive in `apps/control-plane/substrate/directives/`, aspettative in `apps/control-plane/substrate/expectations/`. I vecchi documenti di progetto e le operazioni storiche non sostituiscono codice e contratti attuali.

## Requisiti confermati nella conversazione

- Una company possiede più progetti. Un progetto richiede un nome; la descrizione è facoltativa.
- Un utente può appartenere a più company. `user` e `admin` sono ruoli della singola membership; `super admin` è globale.
- Ogni utente può creare company e ne diventa admin. La registrazione pubblica crea insieme profilo e company.
- L'ingresso in una company esistente richiede invito e accettazione. Registrarsi per accettare un invito non crea automaticamente un'altra company.
- Gli admin gestiscono utenti, inviti, ruoli, assegnazioni e progetti della propria company. I super admin possono operare su tutte le company.
- Gli user accedono soltanto ai progetti assegnati. Al loro interno possono creare, leggere, modificare ed eliminare le risorse condivise e creare API key.
- API key, agenti, team e workspace appartengono al progetto. Le chat appartengono al progetto tramite il workspace. Un team contiene soltanto agenti dello stesso progetto.
- L'API key è una credenziale del progetto, non dell'utente. Il creatore è un dato di audit; la perdita della sua membership non invalida la key.
- Consumi e log di esecuzione devono essere attribuiti alle API key e quindi ai progetti.
- L'autenticazione umana parte da email/password. Si realizzano API destinate al frontend, non un nuovo pannello web in questa fase.
- I dati attuali possono essere eliminati. Questo evita un backfill di business, ma non identifica l'ambiente da svuotare né autorizza un reset durante la pianificazione.

## Sintesi

Il confine attuale è `users.id`, non il workspace come tenant di primo livello. La conversione richiede modifiche coordinate a schema, guard Laravel, policy, query Go, cache delle chat, contratti interni, job asincroni e contabilizzazione. Aggiungere tre tabelle e filtrare le liste non basta: la key oggi risolve direttamente il suo proprietario `User`, mentre il suo identificativo si perde prima dell'avvio del turno.

## Fonti esaminate

- Laravel: `routes/api.php`, `bootstrap/app.php`, `config/auth.php`, `composer.json`, modelli `User` e `Chat`, `ApiKeyGuard`, `ApiKeyService`, `SigningKeyService`, schema principale e wiki, policy e Form Request individuate dagli analisti.
- Go: `internal/auth/{database,middleware}.go`, `internal/gateway/handlers.go`, `internal/chat/manager.go`, `internal/usage/recorder.go`, `internal/completions/record.go`; analisi delegata dei relativi store, journal, registry e test.
- Superfici collaterali: `WikiActor`, `ChatAttachments/MessagePreparation`, `Image/Upload`, risorse Filament delle API key, seed legacy e seeders.
- Verifica: [Makefile](../../../Makefile), [guida ai test](../../../docs/contributing/testing.md), skill repository `action-request-development`, test schema PostgreSQL, test di isolamento, scenario consumer e harness cross-runtime.
- Quattro ricerche `locator-a`, analisi separate per direttive, aspettative, tracce e tre aree del codice, poi controverifica indipendente `pattern-finder-a`. Le proposte degli analisti sono state distinte dai requisiti dell'utente e dai fatti verificati.

## Risultati

### Identità umana e API key sono oggi la stessa identità autorizzativa

`apps/control-plane/app/Auth/ApiKeyGuard.php:84-94` cerca `api_keys.id = jti` e `user_id = sub`, poi restituisce `User::find(sub)`. `ApiKeyService.php:24-40` associa la key all'utente; `SigningKeyService.php:36-59` firma `sub = apiKey.user_id`.

La migration `2026_08_13_000001_create_api_keys_table.php` collega la key all'utente con cancellazione a cascata. Non basta rinominare il campo: la verifica crittografica, il lookup del principal e il comportamento alla cancellazione del creatore devono cambiare insieme. Una key creata da un super admin non deve acquisirne i poteri globali.

La membership serve ad autorizzare la persona che gestisce il progetto, non a validare una credenziale già appartenente al progetto. La proposta di un analista di verificare la membership del creatore durante l'uso della key è stata respinta perché contraddice il requisito esplicito di sopravvivenza della credenziale.

### L'integrità del grafo è anche nel database

Le migration `create_workspaces_table`, `create_agent_definitions_table`, `create_teams_table`, `create_team_agents_table`, `create_chats_table` e `create_completions_table` usano `user_id`, unique composite e foreign key composite per impedire relazioni tra proprietari diversi.

Il nuovo equivalente è l'identità di progetto: workspace, chat, team, orchestratore e membri devono concordare sullo stesso `project_id`. Anche `project_memberships` deve provare l'appartenenza alla company del progetto. Una semplice foreign key separata verso utente e progetto non garantisce questo vincolo.

I ruoli umani devono chiamarsi esattamente `user` e `admin`. `team_agents.role` descrive invece ruoli degli agenti e non è riutilizzabile. Non è stato concordato un ruolo umano `member`, né un ruolo umano per progetto aggiuntivo.

### La condivisione richiede una nuova identità del runtime

`apps/execution-plane/internal/auth/database.go:67` autorizza il target con una join `chats/workspaces` su `user_id`. Lo stesso presupposto è nelle query di `internal/orchestrator/store.go` e nei controlli del manager.

`internal/chat/manager.go:197-291` conserva un oggetto per `chat_id` e respinge un `userID` diverso dal primo. La nuova cache deve rappresentare la conversazione di progetto, non il primo utente o la prima key. Ogni richiesta deve comunque essere autorizzata prima di usare un oggetto già in memoria.

Fork, restore, replay SSE, cancel, steer, tool output e risoluzione degli allegati rientrano nel confine, non solo l'invio del messaggio. Il fork resta limitato allo stesso workspace; condividere un progetto non autorizza copie tra workspace arbitrari.

### La key viene letta ma non portata nei consumi

`internal/auth/middleware.go:27-29,177` contiene `Identity{UserID, KeyID}`. `internal/gateway/handlers.go:52-63,130,146` usa soltanto l'utente o il proprietario della chat. `internal/usage/recorder.go:14-31,101-116` richiede utente/workspace/origine; `internal/completions/record.go:37-55` non ha progetto o key.

Il punto di acquisizione corretto è l'ammissione di ogni turno o job. La coppia progetto/key deve diventare un dato immutabile di quell'esecuzione e raggiungere `ai_usage_scopes`, `ai_invocations`, journal dei turni, completions, trace e spool Redis. Due turni successivi sulla stessa chat possono usare key diverse; un abbonato SSE o una key che cancella il turno non ne diventa il pagatore.

Recovery e callback devono ricostruire l'attribuzione dall'intent persistito, non da un utente ancora membro, dalla key dell'ultimo accesso o da un campo dichiarato dal provider. I metadati già ammessi devono poter essere riconciliati anche dopo la revoca della key, senza autorizzare nuovo lavoro a pagamento.

### Wiki, allegati, tool e immagini sono superfici reali del cambio

- `app/Services/Wiki/WikiActor.php:18-47` verifica utente/workspace, lease, fence, turno o operazione. Il contratto interno deve mantenere queste prove, sostituendo l'ownership con il progetto e l'attribuzione persistita.
- `app/Services/ChatAttachments/MessagePreparation.php:14-71` filtra per utente e salva input idempotenti per chat. Il replay deve mantenere il pagatore originale; una seconda key non deve riscriverlo.
- `2026_10_13_100000_create_wiki_platform_tables.php` contiene ownership utente in sorgenti, operazioni, categorie, artefatti, mutation intents, invocations e usage scopes. Le categorie hanno anch'esse `user_id`, diversamente da una prima sintesi del locator.
- Il fake filesystem resta partizionato per workspace. Non va accorpato per progetto. Gli storage prefix di sorgenti e allegati contengono oggi l'utente e devono essere riconsiderati insieme ai loro job di cleanup.
- `internal/clienttools/registry.go` usa `user_tools WHERE user_id = $1` e cache per utente. Mantenere questo registro legato al creatore renderebbe la key di progetto dipendente da una persona. La proposta è un registro di progetto, ma serve approvazione perché l'utente non ha nominato separatamente questi tool e la direttiva attuale prescrive esplicitamente lo scope utente.
- Le immagini hanno `user_id`, ma non un workspace. `app/Actions/v1/Image/Upload.php:62-122` gestisce una quota con lock advisory PostgreSQL per utente. Il rescope proposto riguarda anche upload, generazioni, lookup e quota, senza cambiare formati, provider o conversioni.
- I download media firmati sono capability preesistenti, utilizzabili dal possessore del link entro la scadenza, non prove di membership. Un eventuale requisito di download esclusivamente autenticato richiede una decisione distinta e compatibile con i fetch dei provider.

### Email/password non significa che esista già una API di login

`config/auth.php` definisce il guard `web` a sessione. `composer.json` non include Sanctum, Fortify, Breeze o Jetstream. `bootstrap/app.php:22-35` non abilita middleware stateful o sessione per il gruppo API. `auth:web,api-key` nelle route non costituisce da solo un flusso browser funzionante.

I test con `actingAs()` non provano una sequenza HTTP login-cookie-CSRF. Il piano deve includere questi test reali di middleware, oltre a hashing password, session rotation, logout, rate limiting e credenziali malformate senza fallback verso un altro principal.

`User.php:75-77` permette oggi a ogni utente persistito di accedere a Filament. `ApiKeyResource.php:86,100` e la pagina di creazione restano user-scoped. Dopo la registrazione pubblica questa superficie va disabilitata o riallineata, senza costruire il nuovo pannello richiesto soltanto in futuro.

### Il CRUD richiesto non è tutto già presente

`routes/api.php:93-138` espone create/list/get/update dei workspace, ma non delete; per le chat espone create/list/get, ma non update/delete. Non è sufficiente modificare le policy esistenti per soddisfare il CRUD completo confermato. L'update chat deve lasciare invariato il team scelto alla creazione.

### Reset consentito non significa migrazioni senza rischi

`2026_08_23_000001_seed_default_team.php:73-140` inserisce demo identity e credenziali note salvo in testing. `2026_08_23_000002_seed_models.php` inserisce catalogo e corregge dati. `DatabaseSeeder.php:19-27` crea un utente senza guardia local-only. La direttiva infrastrutturale segnala già il seed delle credenziali come blocker per migrazioni non locali.

Un database inizialmente vuoto non rimane privo di risorse dopo la catena legacy. Il problema non è che oggi `migrate` fallisca sul vuoto, ma che nuove colonne obbligatorie di progetto incontrerebbero righe demo senza progetto. Non è accettabile aggirarlo con backfill di dati in una migration, tenant predefiniti, `migrate:fresh --seed` automatico o cancellazioni implicite.

La bonifica del seed legacy richiede uno step esplicito e limitato: non riscrivere lo schema storico; spostare seed in classi Laravel, rendere innocua la precedente esecuzione DML e proteggere tutti i seed con credenziali fuori da `local`. Lo schema nuovo resta incrementale e senza inserimenti di dati.

### Retention media e fatturazione non hanno la stessa durata

La [direttiva media](../../../apps/control-plane/substrate/directives/images/DRC-generation-scoped-media-retention.md) impone deadline immutabile, hard-delete del grafo e nessun audit per generazione dopo il purge, in particolare righe 115-121 e 212. Billing è escluso dal suo ambito alla riga 230, ma questo non permette di conservare una copia permanente della generazione.

Per consumi storici per key/progetto la proposta compatibile è un aggregato senza contenuto e senza identificatori di generazione, prodotto atomicamente prima del purge. Callback duplicate, fallback e polling non devono incrementarlo due volte; costi ignoti restano ignoti. Un audit media permanente per generazione non è parte di questo piano.

## Conflitti normativi da chiudere

| Fonte | Stato attuale | Conseguenza per il piano |
| --- | --- | --- |
| Auth/workspace DRC | JWT con subject utente, risorse di quell'utente | Revisione per principal di progetto e sessione umana distinta |
| Client tools DRC | Registro utente esplicito | Approvare eventuale scope progetto prima del cambio |
| Infrastruttura DRC | DML Go scoped per utente, singolo PostgreSQL | Aggiornare predicate e grant, conservare restrizioni e PgBouncer |
| Orchestrazione/auth DRC | Alcuni paragrafi citano default team e run | Non ripristinarli: EXP team e infrastruttura più recenti li vietano |
| Streaming DRC | Parti con `/v1` e tool workspace-scoped | Allineare solo parti toccate al contratto ATP v3 e al nuovo scope |
| Media DRC | Hard-delete entro la finestra, niente audit per generazione dopo purge | Aggregati billing separati, nessuna estensione del contenuto |

Le tre EXP esistenti non definiscono company, membership o progetti. Restano vincolanti: team esplicito e stabile, protezione dei team in uso, un turno per chat, storia continua, formati supportati normalizzati automaticamente. Occorre formalizzare le aspettative di tenancy prima dell'implementazione.

## Controverifica e limiti

La controverifica indipendente ha confermato la perdita di `KeyID`, il guard che restituisce `User`, i vincoli composite, i buchi CRUD, l'assenza del middleware sessione API e il confine media. Ha distinto il futuro bypass Filament da una vulnerabilità attualmente dimostrata: la registrazione pubblica oggi non esiste.

Una successiva critica read-only del piano ha portato a precisare: reset obbligatorio prima delle constraint finali se restano righe legacy senza progetto, rimozione delle cascade contabili, approvazioni separate per lavoro a consumo e gestione delle key, bootstrap esplicito del catalogo, disposizione concreta di Filament e classificazione normativa dei metadati media. Non era un quality/security gate di implementazione.

È stata respinta, dopo lettura diretta, l'affermazione del reviewer secondo cui i servizi interni sarebbero privi di autenticazione: `app/Http/Requests/v1/Wiki/DispatchWikiRequest.php:12-16` e `app/Http/Requests/v1/ChatAttachment/ResolveChatAttachmentRequest.php:12-16` verificano già il bearer configurato con `hash_equals`. L'assenza di middleware sulla route non prova l'assenza di auth. Il nuovo piano mantiene questi controlli e aggiunge la provenance di progetto alle prove applicative, senza introdurre una seconda autenticazione equivalente.

Non sono accettate come decisioni alcune proposte dei subagent: ruolo `member`, verifica della membership del creatore della key, backfill in migration, dedupe degli idempotency key tra workspace già distinti o rescope del provider account. Gli ID delle origini sono già globali o scoped al loro parent; non serve aggiungere il progetto a ogni chiave Redis per principio, ma serve validarlo nel payload e nelle query.

`git ls-files` non mostra implementazioni PII né scheduled chat wakeups al baseline. Non vengono importati branch o lavori precedenti. Esistono scheduler Laravel per manutenzione e recovery, che rientrano invece nell'inventario.

Non sono state verificate disponibilità dei container, invio email reale, provider live o dati dei database. I risultati sono analisi del codice, non prove di esecuzione. La fonte operativa per test PostgreSQL, `DB_DATABASE=testing`, `DB_URL`, config cache e serializzazione `-p 1` rimane la guida ai test.

## Raccomandazione

Separare prima principal e autorizzazioni, quindi schema e API di gestione, poi propagare progetto/key attraverso il runtime e le superfici asincrone. Chiudere con scenari reali cross-plane a provider simulato e vincoli PostgreSQL, non soltanto test che impostano il guard artificialmente. Il [piano di implementazione](../plans/2026-10-19-user-company-projects.md) esplicita le scelte proposte ancora da approvare e conserva i requisiti già confermati.
