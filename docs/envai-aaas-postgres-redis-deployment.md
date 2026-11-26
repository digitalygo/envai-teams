---
type: runbook
status: current
area: infrastructure
---

# Deploy definitivo di PostgreSQL e Redis per Envai AaaS

**Status:** Current infrastructure runbook (Italian) for PostgreSQL and Redis provisioning, least-privilege grants, and migration ordering. This document records binding repository contracts alongside deployment-specific `alpha` observations and unresolved pre-production decisions (including the demo seeding contract); it does not describe a turnkey production stack. For canonical infrastructure invariants, see [DRC-envai-aaas-control-execution-plane.md](../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md). For public self-hosting guidance, see the [documentation index](index.md), [deployment](self-hosting/deployment.md), [upgrades](self-hosting/upgrades.md), [troubleshooting](self-hosting/troubleshooting.md), and [execution usage and turn recovery](execution-usage-recovery.md).

> Handoff operativo durevole per portare PostgreSQL e Redis di Envai AaaS da alpha verificato a deploy definitivo non alpha. Separa il contratto di repository vincolante, l'implementazione alpha effettivamente verificata e le decisioni ancora obbligatorie. Non contiene valori segreti, password o token.

## Scopo e limiti

Questo documento copre solo i due datastore condivisi, PostgreSQL e Redis, e il modo in cui control plane, execution plane e fake filesystem li usano. Non copre il deploy applicativo completo, il routing edge, i provider di immagini o la fatturazione.

Tre cose vanno tenute distinte mentre si legge:

1. **Contratto di repository**: ciò che i documenti e le direttive del repository impongono oggi.
2. **Implementazione alpha verificata**: ciò che è realmente stato provisionato e verificato in alpha.
3. **Decisioni richieste prima del definitivo**: dove alpha devia dal contratto o dove il contratto non basta, e serve una scelta esplicita prima di dichiarare pronto il deploy definitivo.

Alpha è una deviazione approvata in alcuni punti, non un modello di conformità. In particolare la connessione diretta di Go a Postgres e il volume Redis trattenuto in alpha **non sono conformi** al contratto attuale e non devono essere presentati come tali.

## Contratto di repository vincolante

Queste regole valgono per il deploy definitivo così come per alpha, salvo decisione esplicita di supersessione registrata.

- Un solo DBMS PostgreSQL. Per il database AaaS, Laravel è l'unico owner dello schema: le tabelle si creano sempre e soltanto con migration Laravel in `apps/control-plane/database/migrations`. Nessun altro piano o servizio crea o altera quelle tabelle.
- Go non esegue mai DDL e non migra: solo `SELECT`, `INSERT` e `UPDATE` con un ruolo limitato.
- Go si connette tramite PgBouncer in modalità transazionale su `pgbouncer:6432`; Laravel si connette direttamente a `pgsql:5432`.
- Lo spool di execution usage e terminali usa `REDIS_URL` o `REDIS_ADDR` e un `EXECUTION_USAGE_REDIS_PREFIX` distinto per deployment (ad esempio `envai:alpha:execution-usage`), identico su tutte le repliche. Non usa più directory o volumi. La perdita Redis può lasciare costi pending e turni interrotti; i record già committati su PostgreSQL sopravvivono. Vedi [il runbook](execution-usage-recovery.md).
- Redis è uno solo, condiviso. Nessun secondo Redis, nessun datastore di chiavi durevole, nessun KMS o Vault.
- Redis gira senza RDB, AOF, volumi, snapshot e backup. Le chiavi di unwrapping dei media vivono solo in Redis con TTL assoluto, senza refresh.
- I backup di PostgreSQL sono ammessi e attesi. La riservatezza dei media dopo due ore dipende dalla cifratura dei dati su database e S3 più la scadenza volatile delle chiavi Redis, non dall'assenza di backup Postgres.
- Il fake filesystem è una api http, non una vista sul database: gli agenti non eseguono mai SQL diretto contro wiki, skills o memoria.
- `compose.yaml` non usa `env_file`: ogni variabile è dichiarata esplicitamente sotto `environment`, i valori non segreti sono hard-coded e i segreti usano placeholder `${VAR_NAME}`.

Nota sul perimetro del contratto: il repository vincola Laravel come unico owner dello schema del database AaaS e vieta a Go qualsiasi DDL su quel database. Il database separato del fake filesystem e la sua immagine goose pinnata non sono una regola della direttiva di infrastruttura: sono l'architettura alpha approvata e verificata, da confermare con una decisione prima del definitivo. La regola "un solo Postgres" vale quindi come un solo DBMS, non come un solo database.

Riferimenti: [AGENTS.md](../AGENTS.md), [.github/CONTRIBUTING.md](../.github/CONTRIBUTING.md), [envai-aaas-infra.md](envai-aaas-infra.md), [DRC-envai-aaas-control-execution-plane.md](../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md), [DRC-generation-scoped-media-retention.md](../apps/control-plane/substrate/directives/images/DRC-generation-scoped-media-retention.md).

## Implementazione alpha verificata

La topologia alpha è stata provisionata e verificata manualmente. I dati sotto sono osservativi e descrivono lo stato alpha, non costanti definitive.

### Topologia alpha

- Istanza PostgreSQL 18.4 dedicata, endpoint esposto sulla porta 5415.
- Connessioni dirette da parte di tutti i consumer, per decisione esplicita dell'operatore. Nessun PgBouncer e nessun PgDog in alpha.
- Un solo DBMS con due database: `envai_aaas_alpha` per il control plane e `envai_aaas_ffs_alpha` per il fake filesystem.
- Redis 8.8 esposto sulla porta 6415, senza autenticazione per scelta esplicita alpha. La url applicativa non contiene credenziali.
- Coda, cache e sessione su PostgreSQL (`QUEUE_CONNECTION=database`, `CACHE_STORE=database`, `SESSION_DRIVER=database`). Redis in alpha serve solo il keyring dei media e la denylist `jti`.

### Ruoli PostgreSQL alpha

Tutti i ruoli sono `LOGIN` e nessuno ha `SUPERUSER`, `CREATEDB`, `CREATEROLE` o `REPLICATION`.

| ruolo | uso | note |
| --- | --- | --- |
| `envai_aaas_laravel_alpha` | owner del database control plane, esegue le migration Laravel | owner, quindi può fare DDL solo sui propri oggetti |
| `envai_aaas_go_alpha` | runtime Go, solo query applicative | nessun DDL, nessun accesso cross-database |
| `envai_aaas_ffs_migrate_alpha` | owner del database fake filesystem, esegue goose | crea e possiede l'estensione `ltree` |
| `envai_aaas_ffs_runtime_alpha` | runtime fake filesystem, CRUD sui propri oggetti | nessun DDL, nessun accesso cross-database |

Proprietà verificate in alpha:

- Accesso `PUBLIC` ai database revocato.
- Runtime cross-database negato: il ruolo Go non si connette al database fake filesystem e viceversa.
- `CREATE` sullo schema negato ai ruoli runtime.
- `search_path` impostato a `public`, necessario perché le query Go usano nomi di tabella non qualificati.
- `ltree` posseduta dal ruolo di migrazione fake filesystem.

### Grant Go esatti in alpha

Il set sotto è il risultato dell'intersezione tra le query Go reali e le tabelle del control plane.

| tabella | privilegi Go |
| --- | --- |
| `chats` | `SELECT`, `UPDATE` di colonna su `title` e `updated_at` |
| `workspaces` | `SELECT` |
| `teams` | `SELECT` |
| `agent_definitions` | `SELECT` |
| `team_agents` | `SELECT` |
| `models_defaults` | `SELECT` |
| `models` | `SELECT` |
| `user_tools` | `SELECT` |
| `signing_keys` | `SELECT` |
| `api_keys` | `SELECT` |
| `chat_contexts` | `SELECT`, `INSERT`, `UPDATE` |
| `chat_events` | `INSERT`, `SELECT` di colonna su `chat_id` e `seq` |
| `completions` | `SELECT`, `INSERT`, `UPDATE` |

Il percorso managed inbox `report_problem` richiede inoltre `SELECT` di colonna su `wiki_category_entries.workspace_id`, `type` e `target_id`: `SetFileReportedProblem` verifica l'assenza di un riferimento RAW già committato. Applicare il grant della Sessione B e verificarlo esplicitamente; la presenza di `SELECT/UPDATE` su `wiki_operation_files.error_message` non copre questa lettura. Non concedere `SELECT` di tabella, accesso a `description` o scritture sul catalogo.

Nessun `CREATE` sullo schema per il ruolo Go e nessun `UPDATE` di tabella intera su `chats`: l'unica scrittura Go sulla tabella è il grant di colonna su `title` e `updated_at`, che alimenta il titolo della chat (evento `chat.title.updated`).

I due `SELECT` servono alla semantica upsert delle scritture Go. `chat_events` scrive con `INSERT ... ON CONFLICT (chat_id, seq) DO NOTHING`: PostgreSQL legge le colonne del conflict target per inferire l'indice, quindi serve `SELECT` di colonna su `chat_id` e `seq`, non un `SELECT` di tabella. `completions` scrive con `INSERT ... ON CONFLICT (id) DO UPDATE` e campi `EXCLUDED`: PostgreSQL richiede `SELECT` sulle colonne referenziate dall'upsert, `id` del conflict target compreso, quindi il set verificato è `SELECT` di tabella, che copre le 15 colonne metadata-only riferite dall'upsert. Il set è stato verificato con un turno reale eseguito in locale su un ruolo limitato dedicato: con i soli privilegi di scrittura la prima esecuzione falliva su entrambe le tabelle, con i due `SELECT` esatti la seconda è passata. Ruoli, segreti e identificatori della prova restano fuori dal repository e non servono in questo documento.

Il set segue le fonti SQL correnti: `internal/orchestrator/store.go`, `internal/orchestrator/chattitle.go`, `internal/auth/database.go`, `internal/chatcontext/store.go`, `internal/completions/writer.go`, `internal/trace/writer.go`, `internal/clienttools/registry.go` e `internal/clienttools/signer.go`. Non esiste ancora un generatore automatico di grant nel repository: il set va rigenerato a mano dalle fonti SQL prima di ogni release definitiva che aggiunga tabelle, istruzioni o colonne. Il `SELECT` di colonna su `chat_events` non copre colonne aggiunte dopo; il `SELECT` di tabella su `completions` copre anche colonne future e va rivalutato a ogni migration che la tocca. Un grant mancante rompe il gateway a runtime, un grant in più allarga la superficie di privilegio. La traccia resta metadata-only: i campi di contenuto sono sanificati prima della scrittura e il privilegio non li espone.

Nota di hardening per il definitivo: `api_keys` è concesso a livello di tabella in alpha, ma Go legge solo `id`, `user_id` e `revoked_at`. Un grant a livello di colonna su quei tre campi riduce l'esposizione dell'hash del token ed è coerente con [envai-aaas-infra.md](envai-aaas-infra.md) §6.

### Default privileges fake filesystem

Il ruolo di migrazione fake filesystem imposta i default privileges per il proprio ruolo, così che gli oggetti creati da goose siano utilizzabili dal runtime senza grant manuali ripetuti:

- tabelle: `SELECT`, `INSERT`, `UPDATE`, `DELETE`
- sequenze: `USAGE`, `SELECT`
- tipi: `USAGE`
- schema: `USAGE`

`ALTER DEFAULT PRIVILEGES` non è retroattivo. L'ordine corretto è: impostare i default privileges come ruolo di migrazione, eseguire la migrazione goose con l'immagine pinnata, poi verificare i grant sugli oggetti già esistenti e ripararli in modo esplicito se la migrazione ha creato tabelle prima che i default fossero attivi.

### Ordine di migrazione alpha

1. Provisioning di ruoli e database.
2. Migrazione fake filesystem con immagine goose pinnata, one-shot, sul database separato.
3. Migrazione Laravel con immagine pinnata, one-shot, come `envai_aaas_laravel_alpha`.
4. Applicazione e verifica dei grant Go, incluso il grant di colonna su `chats`.
5. Deploy delle repliche applicative.

Il grant `UPDATE (title, updated_at)` su `chats` dipende dalla migration Laravel che crea la colonna: applicarlo dopo la migration e prima del gateway.

Le migration girano a repliche zero. I consumer si avviano solo dopo che le migration sono complete, altrimenti il gateway può leggere tabelle che non esistono ancora. In alpha il fake filesystem ha raggiunto goose v3 e il control plane 37 migration Laravel: sono conteggi osservativi, non costanti finali. Un deploy definitivo deve derivare i conteggi attesi dal codice al momento del rilascio.

### Redis alpha

- Redis 8.8, porta esterna 6415.
- Nessuna autenticazione per scelta esplicita alpha.
- Argv condiviso esatto: `redis-server --save "" --appendonly no`.
- Bind mount `/data` trattenuto ma vuoto, nessun backup.
- Un vecchio dump viene comunque caricato all'avvio anche con la persistenza disattivata. In alpha esisteva un dump da 88 byte senza chiavi reali, eliminato dopo consenso esplicito.

## Decisioni richieste prima del definitivo

### Connessione diretta di Go a PostgreSQL

- **Contratto**: [DRC-envai-aaas-control-execution-plane.md](../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md) e [AGENTS.md](../AGENTS.md) impongono PgBouncer su `pgbouncer:6432` con transaction pooling per Go, ed elencano esplicitamente come respinta una connessione diretta del gateway a `pgsql`.
- **Alpha**: Go si connette direttamente all'endpoint Postgres sulla porta 5415. Deviazione approvata dall'operatore per alpha, non conformità al contratto.
- **Decisione obbligatoria**: prima del definitivo, o si deploya un pooler transazionale davanti a Postgres e si aggiorna `DATABASE_URL`, oppure si supersede e aggiorna la direttiva di infrastruttura e la relativa regola in `AGENTS.md`. Fino a quella decisione, Go diretto non va descritto come conforme.

### Volume Redis e persistenza

- **Contratto**: la direttiva critica di retention richiede Redis senza RDB, AOF, volumi, snapshot o backup, con un solo Redis condiviso e nessun secondo datastore.
- **Alpha**: bind mount `/data` trattenuto, vuoto, nessun backup. Compromesso approvato per alpha.
- **Decisione obbligatoria**: il deploy definitivo deve rimuovere del tutto il volume Redis, oppure supersedere la direttiva critica di retention. Il definitivo deve inoltre preferire Redis raggiungibile solo su rete privata e preferibilmente con ACL e autenticazione, purché la url applicativa resti gestita come segreto. Nessun secondo Redis.

### Database fake filesystem e ownership delle migration

- **Contratto**: la direttiva di infrastruttura mantiene Laravel come unico owner delle migration del database AaaS e vieta a Go qualsiasi DDL. Non disciplina un database separato per il fake filesystem.
- **Alpha**: il fake filesystem usa un database separato, `envai_aaas_ffs_alpha`, con migration goose eseguite da un'immagine pinnata e un ruolo owner dedicato. Architettura alpha approvata e verificata, non una regola della direttiva.
- **Decisione obbligatoria**: confermare esplicitamente per il definitivo il database separato del fake filesystem con la sua immagine goose pinnata, oppure riallineare il fake filesystem al contratto vigente. In entrambi i casi Go e il runtime fake filesystem non eseguono DDL.

### Seeding credenziali demo

La migration `2026_08_23_000001_seed_default_team.php` in `apps/control-plane/database/migrations/` mantiene il nome storico ma è inerte: non scrive e non elimina righe in nessun ambiente. Utente, agent definition, team e membri demo sono stati spostati nel seeder `Database\Seeders\DemoTeamSeeder`, invocato esplicitamente, no-op fuori da `APP_ENV=local` e idempotente sulle righe esistenti. `php artisan migrate --force` non provisiona più le credenziali demo note. Altre migration storiche possono comunque scrivere dati, per esempio il catalogo modelli in `2026_08_23_000002_seed_models.php`: questa nota riguarda solo i fixture demo. Non riportare qui la password demo: verificare il fix sul codice.

### TLS verso PostgreSQL

`DB_SSLMODE=disable` era specifico di alpha su rete privata. Il definitivo deve usare TLS se la connessione attraversa un confine non fidato. La decisione va presa in preflight e riflessa sia in `DB_SSLMODE` per Laravel sia nel `sslmode` della `DATABASE_URL` di Go. Per Go il valore va passato nella query string della url di connessione.

### Naming e segregazione dei segreti

In alpha i segreti sono divisi per consumer:

- AaaS comune: `REDIS_URL`.
- Laravel: `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD`, `DB_SSLMODE` (letti da `config/database.php`).
- Go: `DATABASE_URL` in `internal/auth/config.go`; `DIRECT_DATABASE_URL` è dichiarato in `compose.yaml` ma non ha consumer nel codice Go.
- Fake filesystem: `POSTGRES_DSN` separato per migrazione e runtime.

Per il definitivo i nomi devono perdere il suffisso `_alpha`. Porte e host sono specifici dell'ambiente e non vanno copiati da alpha. Non riusare database, prefissi di chiave o chiavi di alpha: il database definitivo parte vuoto e le chiavi di firma e di cifratura sono nuove.

Il contratto di `compose.yaml` resta senza `env_file` e con placeholder espliciti sotto `environment`, ma la materializzazione operativa può avvenire fuori da questo repository: lo stack Swarm può separare i segreti in file dedicati. La separazione dei file di secret è un dettaglio operativo dello stack, non un permesso a inserire valori segreti nel repository.

## Preflight

1. Confermare che la migration demo sia inerte e che il seeder demo resti locale ed esplicito, così che le migration definitive non creino credenziali note.
2. Confermare i nomi definitivi di ruoli e database senza suffisso `_alpha` e senza riuso di oggetti alpha.
3. Confermare la decisione PgBouncer o la supersessione della direttiva.
4. Confermare la rimozione totale del volume Redis o la supersessione della direttiva critica.
5. Confermare la decisione TLS e i valori `DB_SSLMODE` e `sslmode`.
6. Confermare che i segreti siano materializzati fuori dal repository, in file di secret Swarm, e che `compose.yaml` contenga solo placeholder espliciti senza `env_file`.
7. Confermare pin per digest delle immagini di runtime e della immagine di migrazione fake filesystem.
8. Confermare che i backup PostgreSQL siano attivi e che Redis sia escluso da ogni backup, snapshot e replica.
9. Confermare che i database, l'istanza e la rete siano raggiungibili solo da dove serve, senza esposizione pubblica non necessaria.
10. Confermare che il database fake filesystem sia separato e che le sue migration siano affidate alla sola immagine di migrazione pinnata.

## Provisioning

Gli esempi sotto sono parametrizzati con variabili psql e non contengono password reali. Eseguire con `ON_ERROR_STOP=1`. Leggere le password dall'ambiente con `\getenv` per non passarle come argomenti di processo.

Le istruzioni sono divise in tre sessioni, da eseguire in un'unica sessione psql con `\connect` oppure come invocazioni separate:

- **Sessione A, database di amministrazione** (`postgres` o equivalente): ruoli, database e revoca dell'accesso `PUBLIC`.
- **Sessione B, database control plane** (`app_db`): privilegi sullo schema `public` e grant Go.
- **Sessione C, database fake filesystem** (`ffs_db`): default privileges fake filesystem e riparazione dei grant.

Il provisioning copre due coppie ruolo-migrazione/ruolo-runtime, ognuna con il proprio database e le proprie password. La Sessione A va quindi eseguita una volta per coppia, sempre sul database di amministrazione; le Sessioni B e C lavorano ciascuna sul database della propria coppia.

| coppia | ruolo migrazione/owner | ruolo runtime | database | password owner/migrazione | password runtime |
| --- | --- | --- | --- | --- | --- |
| control plane | `owner_role` | `runtime_role` | `app_db` | `ENVAI_DB_OWNER_PASSWORD` | `ENVAI_DB_RUNTIME_PASSWORD` |
| fake filesystem | `ffs_migrate_role` | `ffs_runtime_role` | `ffs_db` | `ENVAI_FFS_MIGRATE_PASSWORD` | `ENVAI_FFS_RUNTIME_PASSWORD` |

Un'istruzione su schema o default privileges agisce sempre sul database a cui la sessione è connessa. Dopo `CREATE DATABASE` bisogna riconnettersi al database target prima di toccare lo schema `public`.

### Sessione A, database di amministrazione

Il blocco seguente provisiona una coppia. Eseguirlo due volte, una per la coppia control plane e una per la coppia fake filesystem, cambiando solo le due righe `\getenv` e i valori passati con `-v` come indicato sotto.

```sql
\getenv owner_password ENVAI_DB_OWNER_PASSWORD
\getenv runtime_password ENVAI_DB_RUNTIME_PASSWORD

SET password_encryption = 'scram-sha-256';

SELECT format('CREATE ROLE %I LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION', :'owner_role', :'owner_password')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'owner_role')
\gexec

SELECT format('CREATE ROLE %I LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION', :'runtime_role', :'runtime_password')
WHERE NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = :'runtime_role')
\gexec

SELECT format('CREATE DATABASE %I OWNER %I TEMPLATE template0 ENCODING %L', :'app_db', :'owner_role', 'UTF8')
WHERE NOT EXISTS (SELECT 1 FROM pg_database WHERE datname = :'app_db')
\gexec

REVOKE ALL ON DATABASE :"app_db" FROM PUBLIC;
GRANT CONNECT ON DATABASE :"app_db" TO :"owner_role";
GRANT CONNECT ON DATABASE :"app_db" TO :"runtime_role";
```

Le variabili `owner_role`, `runtime_role` e `app_db` vanno passate al comando con `-v`. I valori `:'app_db'` e `:"app_db"` sono rispettivamente un letterale e un identificatore: usare l'identificatore per i nomi di oggetto.

Ripetizione per la coppia fake filesystem. Lo stesso blocco va eseguito una seconda volta, sempre nella Sessione A sul database di amministrazione, con i nomi di ruolo e database della seconda riga della tabella e con password distinte. Cambiano solo le due righe `\getenv`, che leggono le variabili d'ambiente della coppia fake filesystem:

```sql
\getenv owner_password ENVAI_FFS_MIGRATE_PASSWORD
\getenv runtime_password ENVAI_FFS_RUNTIME_PASSWORD
```

I nomi delle variabili psql restano `owner_role`, `runtime_role` e `app_db`: cambiano solo i valori, passati con `-v owner_role="$FFS_MIGRATE_ROLE" -v runtime_role="$FFS_RUNTIME_ROLE" -v app_db="$FFS_DB"`. Da quei valori derivano anche `CREATE DATABASE ... OWNER ffs_migrate_role` e `GRANT CONNECT` verso `ffs_migrate_role` e `ffs_runtime_role`. La revoca dell'accesso `PUBLIC` va ripetuta per il database fake filesystem: `REVOKE ALL ON DATABASE :"app_db" FROM PUBLIC` agisce sul database corrente della coppia in uso. Nessuna password è condivisa tra le due coppie.

Il blocco `CREATE ROLE ... WHERE NOT EXISTS` non ruota la password di un ruolo già esistente: se il ruolo c'è, la password resta quella precedente e il valore letto dall'ambiente viene ignorato. Per ruotarla serve un `ALTER ROLE ... PASSWORD` esplicito, che questo runbook non esegue.

### Sessione B, database control plane

Riconnettersi al database target prima di qualsiasi istruzione sullo schema:

```text
\connect :"app_db"
```

Poi revocare `CREATE` e concedere solo `USAGE`:

```sql
GRANT USAGE ON SCHEMA public TO :"runtime_role";
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE CREATE ON SCHEMA public FROM :"runtime_role";
```

Grant Go sul database control plane, da eseguire dopo le migration Laravel e sempre nella sessione connessa a `app_db`:

```sql
GRANT SELECT ON
  chats, workspaces, teams, agent_definitions, team_agents,
  models_defaults, models, user_tools, signing_keys, api_keys
TO :"runtime_role";

GRANT SELECT, INSERT, UPDATE ON chat_contexts TO :"runtime_role";
GRANT INSERT ON chat_events TO :"runtime_role";
GRANT SELECT (chat_id, seq) ON chat_events TO :"runtime_role";
GRANT SELECT, INSERT, UPDATE ON completions TO :"runtime_role";
GRANT SELECT, INSERT, UPDATE ON pii_dictionary_scopes, pii_dictionary_turns TO :"runtime_role";

GRANT UPDATE (title, updated_at) ON TABLE public.chats TO :"runtime_role";
GRANT SELECT (workspace_id, type, target_id) ON TABLE public.wiki_category_entries TO :"runtime_role";
```

Le tabelle `pii_dictionary_scopes` e `pii_dictionary_turns` (create da `2026_10_17_000001_create_pii_dictionary_tables` e spostate a tenancy di progetto da `2026_11_06_000001_move_pii_dictionary_to_project_tenancy`, con scope `project_id`/`workspace_id`/`chat_id` e `api_key_id` attribuito su `pii_dictionary_turns`; la migration di cutover blocca l'esecuzione in preflight se esistono righe legacy, senza eliminare né migrare righe automaticamente) ospitano i dizionari cifrati AES-256-GCM (AAD `envai-pii-record-v2`) della anonimizzazione PII opt-in. Il ruolo Go riceve solo `SELECT`, `INSERT` e `UPDATE`, mai `DELETE` né DDL: la pulizia delle righe scadute è un job Laravel giornaliero (`App\Jobs\PrunePiiDictionaries`). La chiave `PII_DICTIONARY_KEK` va custodita nel gestore dei segreti e salvata separatamente dai dump PostgreSQL e dagli archivi WAL, non in Redis e non nel keyring media volatile. La retention applicativa (14 giorni di default) non cancella crittograficamente i backup storici. Prima di attivare la funzione, drenare tutte le repliche gateway precedenti, perché un binario vecchio ignora `anonymize` ed eseguirebbe il turno senza protezione.

Il grant di colonna su `chats` è additivo e idempotente, e va applicato dopo la migration Laravel che aggiunge `title` e prima del deploy del gateway: la migration crea la colonna, il gateway è il primo lettore e scrittore. Non concedere `UPDATE` sull'intera tabella `chats`.

Il `SELECT` di colonna su `chat_events` copre il conflict target di `INSERT ... ON CONFLICT ... DO NOTHING` e non va allargato a `SELECT` di tabella. Il `SELECT` su `completions` è di tabella e copre le colonne lette dall'upsert `ON CONFLICT (id) DO UPDATE`, `id` compreso. Entrambi i `GRANT` sono additivi e idempotenti.

#### Aggiunta per il rilascio corrente: skill condivise di progetto (`project_skills`)

Il blocco `GRANT` sopra conserva lo snapshot storico osservato in alpha (prima del cutover tenancy che ha rinominato `user_tools` in `project_tools` e introdotto le tabelle di progetto, usage e wiki). Per il set canonico corrente dei grant del ruolo runtime Go dopo il cutover tenancy, fare riferimento a [Tenancy cutover and migration runbook](self-hosting/tenancy-cutover-runbook.md) e [Production deployment](self-hosting/deployment.md) (oltre a `scripts/scenario-testing/provision-role.php`).

Quando si rilascia la funzionalità delle skill condivise e fisse di progetto (`2026_10_27_000001_create_project_skills_table.php`, non ancora presente nello snapshot storico alpha), applicare la migration Laravel one-shot prima di concedere il privilegio e prima di avviare le repliche `gateway`, quindi aggiungere per il ruolo runtime Go il solo privilegio di lettura sulla nuova tabella (sempre nella Sessione B connessa a `app_db`):

```sql
GRANT SELECT ON project_skills TO :"runtime_role";
```

Non concedere `INSERT`, `UPDATE`, `DELETE` o `TRUNCATE` su `project_skills` al ruolo runtime Go: le skill di progetto sono lette una sola volta per turno dal gateway attraverso PgBouncer (`:6432` in modalità `transaction`) e restano in sola lettura per il piano di esecuzione (qualsiasi tentativo di scrittura con il ruolo runtime deve fallire con SQLSTATE `42501`).

### Sessione C, database fake filesystem

Riconnettersi al database fake filesystem come ruolo di migrazione fake filesystem, con le credenziali di quel ruolo (`PGPASSWORD`, `.pgpass` o prompt interattivo, mai argomenti di processo):

```text
\connect :"ffs_db" :"ffs_migrate_role"
```

Impostare i default privileges prima della migrazione goose:

```sql
ALTER DEFAULT PRIVILEGES FOR ROLE :"ffs_migrate_role" IN SCHEMA public
  GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO :"ffs_runtime_role";

ALTER DEFAULT PRIVILEGES FOR ROLE :"ffs_migrate_role" IN SCHEMA public
  GRANT USAGE, SELECT ON SEQUENCES TO :"ffs_runtime_role";

ALTER DEFAULT PRIVILEGES FOR ROLE :"ffs_migrate_role" IN SCHEMA public
  GRANT USAGE ON TYPES TO :"ffs_runtime_role";

GRANT USAGE ON SCHEMA public TO :"ffs_runtime_role";
```

Dopo la migrazione goose, riparare eventuali oggetti creati prima dei default privileges, sempre nella sessione connessa a `ffs_db`:

```sql
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO :"ffs_runtime_role";
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO :"ffs_runtime_role";
```

L'estensione `ltree` va creata dal ruolo di migrazione fake filesystem nel proprio database e deve restare di sua proprietà. Verificare l'owner dopo la creazione.

Caution su idempotenza e least privilege:

- `CREATE ROLE` e `CREATE DATABASE` non sono idempotenti: usare il pattern con `WHERE NOT EXISTS` e `\gexec` mostrato sopra.
- Il pattern `CREATE ROLE ... WHERE NOT EXISTS` non ruota la password di un ruolo già esistente.
- `GRANT`, `REVOKE` e `ALTER DEFAULT PRIVILEGES` sono idempotenti: ripeterli è sicuro.
- `GRANT ... ON SCHEMA public` e `ALTER DEFAULT PRIVILEGES` agiscono sul database corrente: eseguirli solo dopo essersi riconnessi al database target.
- `ALTER DEFAULT PRIVILEGES` non è retroattivo: senza il blocco di riparazione il runtime fake filesystem non vede le tabelle preesistenti.
- Non concedere mai `CREATE` sullo schema ai ruoli runtime, né `SUPERUSER`, `CREATEDB`, `CREATEROLE`, `REPLICATION`.
- Non attivare `log_statement=all` durante il provisioning: le password passano nelle istruzioni generate.
- Non salvare le istruzioni generate con password in file di storico o in transcript condivisi.
- Ogni ruolo ha una password distinta. Non condividere la password tra Laravel e Go.

## Migrazione

1. Provisionare ruoli e database come sopra, prendendo le decisioni di naming definitivo.
2. Impostare i default privileges fake filesystem come ruolo di migrazione.
3. Eseguire la migrazione goose one-shot con l'immagine di migrazione fake filesystem pinnata, sul database fake filesystem separato. Il fake filesystem possiede le proprie migration: nessun altro piano le esegue.
4. Eseguire la migrazione Laravel one-shot con l'immagine pinnata, come ruolo owner, con le repliche applicative a zero. Usare `php artisan migrate --force` nell'immagine, non `sail`.
5. Applicare i grant Go, incluso il grant di colonna `UPDATE (title, updated_at)` su `chats`, poi riparare e verificare i grant fake filesystem sugli oggetti esistenti.
6. Avviare le repliche applicative solo a migration concluse.

Le migration Laravel sono tracciate dalla tabella `migrations` e goose ha la propria tabella di versione: entrambe rendono l'esecuzione ripetibile senza riapplicare le stesse modifiche. Non introdurre strumenti di migrazione alternativi e non far mai migrare Go o il fake filesystem runtime.

## Verifica

Verifiche PostgreSQL:

1. Attributi dei ruoli: `rolsuper`, `rolcreatedb`, `rolcreaterole`, `rolreplication` tutti falsi e `rolcanlogin` vero.
2. Accesso `PUBLIC` ai database assente.
3. Matrice dei privilegi con `has_table_privilege` e `has_column_privilege` per ogni tabella del set Go, confrontata con la tabella attesa. Per `chats`, `has_table_privilege(runtime_role, 'chats', 'UPDATE')` deve essere falso e `has_column_privilege(runtime_role, 'chats', 'title', 'UPDATE')` e `has_column_privilege(runtime_role, 'chats', 'updated_at', 'UPDATE')` veri. Per `chat_events`, `has_table_privilege(runtime_role, 'chat_events', 'SELECT')` deve essere falso, `has_column_privilege(runtime_role, 'chat_events', 'chat_id', 'SELECT')` e `has_column_privilege(runtime_role, 'chat_events', 'seq', 'SELECT')` veri. Per `completions`, `has_table_privilege(runtime_role, 'completions', 'SELECT')` vero. Per `pii_dictionary_scopes` e `pii_dictionary_turns`, `has_table_privilege` con `SELECT`, `INSERT` e `UPDATE` vero e con `DELETE` falso.
4. Per `wiki_category_entries`, `has_column_privilege` per `SELECT` su `workspace_id`, `type` e `target_id` deve essere vero; `has_table_privilege` per `SELECT`, `SELECT` su `description` e privilegi `INSERT/UPDATE/DELETE` devono restare falsi.
5. `has_schema_privilege(runtime_role, 'public', 'CREATE')` falso.
6. Connessione del ruolo Go al database fake filesystem rifiutata e viceversa.
7. `CREATE TABLE` come ruolo runtime rifiutato con errore di privilegio.
8. `search_path` include `public` e non è più ampio del necessario.
9. Owner di `ltree` uguale al ruolo di migrazione fake filesystem.
10. Conteggio migration Laravel e versione goose coerenti con il rilascio atteso.

Verifiche Redis:

1. `PING` riuscito.
2. `INFO persistence` senza snapshot attivi e `dir` senza volume persistente nel definitivo.
3. Assenza di `dump.rdb` e di `appendonlydir` nel percorso dati nel definitivo.
4. `DBSIZE` e keyspace coerenti con l'uso previsto: solo keyring media e denylist `jti` (chiave `envai-auth:denied-jti`, prefisso keyring `envai:media:key:`).
5. Redis escluso dai backup e raggiungibile solo dalla rete prevista.

Verifiche applicative:

1. Il gateway si avvia con le nuove credenziali e completa un turno reale scrivendo su `completions` e su `chat_events`.
2. La revoca di una api key scrive il `jti` in denylist e il gateway la rifiuta subito.
3. Il fake filesystem risponde alle chiamate http degli agenti e non riceve SQL dagli agenti.

## Rollback e limiti

- Le migration Laravel girano in avanti con immagine one-shot. Un `down()` non è una strategia di rollback di produzione: alcune migration distruggono dati e non sono reversibili.
- `DROP DATABASE` e `DROP ROLE` sono distruttivi. Un ruolo non si elimina finché possiede oggetti: serve prima riassegnare o eliminare gli oggetti.
- `REVOKE` inverte un grant in modo pulito, ma revocare privilegi a runtime attivo rompe il gateway. Applicare le modifiche di privilegio a repliche applicative ferme o durante una finestra controllata.
- Redis non ha rollback. Un `FLUSHALL` elimina il keyring media e rende irrecuperabili le generazioni attive prima della scadenza: è un evento di disponibilità, non di riservatezza, e non esiste fallback durevole. La denylist si ricostruisce con il comando schedulato `api-keys:sync-deny-list`.
- Non fare rollback puntando il definitivo ai database o ai prefissi di chiave di alpha. I due ambienti restano separati.
- Dopo un restore del database, riconciliare il grant set Go con lo schema ripristinato e riapplicare i grant se le tabelle sono cambiate.

## Redis: dump stale e pulizia

`--save ""` disattiva gli snapshot periodici, ma Redis carica comunque un `dump.rdb` già presente nella propria directory dati all'avvio. `--appendonly no` ferma solo l'AOF. Se un bind mount porta un dump vecchio, Redis ripristina quelle chiavi all'avvio, comprese eventuali chiavi di unwrapping scadute o voci `jti` obsolete.

Regole operative:

1. Il deploy definitivo non deve montare alcun volume Redis, così non esiste un dump da caricare.
2. Se un volume era stato montato per errore, fermare Redis e ispezionare il percorso dati per `dump.rdb` e `appendonlydir`.
3. Confermare che il contenuto sia realmente non segreto, oppure considerarlo potenzialmente contenente chiavi di unwrapping di generazioni attive.
4. Eliminare un dump solo con consenso esplicito, dopo aver valutato l'impatto sui media attivi: se il dump contiene chiavi ancora vive, la loro rimozione rende quelle generazioni irrecuperabili prima della scadenza, in fail closed.
5. In alpha il dump era da 88 byte senza chiavi reali ed è stato eliminato dopo consenso. Un dump successivo può contenere chiavi reali: non ripetere la cancellazione per analogia.

## Backup e restore

- I backup PostgreSQL sono attesi e ammessi. Eseguirli per entrambi i database e proteggerli come dati cifrati: un `pg_dumpall` include anche definizioni e hash delle password dei ruoli, quindi il backup stesso è materiale sensibile.
- Non fare mai backup, snapshot o replica di Redis. Un Redis ripristinato resusciterebbe chiavi di unwrapping oltre il TTL e riporterebbe in vita uno stato denylist obsoleto, rompendo la garanzia di riservatezza dei media dopo due ore.
- WAL, PITR e copie del database contengono solo ciphertext dei media: restano undecipherabili dopo la scadenza delle chiavi, quindi non violano la direttiva di retention.
- Dopo un restore, la denylist Redis può risultare incompleta: il comando schedulato la riconcilia dal database, ma nel frattempo Go ricade sulla riga della api key per il verdetto di revoca.
- Dopo un restore, il journal `media_storage_objects` può contenere righe orfane: si riconciliano e si eliminano in modo idempotente, non si decifrano.
- Un restore a un punto precedente può riportare righe di generazioni le cui chiavi sono già scadute: la lettura fallisce in fail closed e non serve alcun recupero.

## Checklist definitiva

- [ ] Nessun oggetto alpha riusato: database, ruoli, porte, prefissi di chiave e chiavi sono nuovi.
- [ ] Migration demo inerte e seeder demo locale esplicito confermati: nessuna credenziale demo provisionata da `migrate`.
- [ ] Nomi definitivi senza suffisso `_alpha`.
- [ ] Ruoli, database e revoca `PUBLIC` provisionati con la Sessione A per entrambe le coppie, control plane e fake filesystem, con password distinte.
- [ ] Decisione PgBouncer presa e direttiva aggiornata, oppure pooler transazionale deployato.
- [ ] Volume Redis rimosso del tutto, oppure direttiva critica superseded con motivazione.
- [ ] Decisione TLS presa e applicata a Laravel e Go.
- [ ] Decisione sul database separato del fake filesystem presa e registrata.
- [ ] Grant Go rigenerati dalle fonti SQL correnti e verificati uno a uno, inclusi `SELECT (chat_id, seq)` su `chat_events` per il conflict target, `SELECT` di tabella su `completions` per l'upsert, il grant di colonna `UPDATE (title, updated_at)` su `chats` e nessun `UPDATE` di tabella intera, più `SELECT`, `INSERT`, `UPDATE` (senza `DELETE`) su `pii_dictionary_scopes` e `pii_dictionary_turns` e backup della chiave dizionario separato da PostgreSQL e Redis.
- [ ] Grant fake filesystem verificati su tabelle, sequenze, tipi e schema dopo la migrazione.
- [ ] `ltree` di proprietà del ruolo di migrazione fake filesystem.
- [ ] Migration eseguite a repliche applicative zero, in ordine: fake filesystem, Laravel, grant (incluso il grant di colonna su `chats`), repliche.
- [ ] Backup PostgreSQL attivi per entrambi i database, Redis escluso da ogni backup.
- [ ] Segreti materializzati fuori dal repository; `compose.yaml` con placeholder espliciti, nessun `env_file`.
- [ ] Immagini di runtime e di migrazione fake filesystem pinnate per digest.
- [ ] Verifiche di privilegio, cross-database e search path superate.
- [ ] Turno reale end-to-end completato con scrittura di completion metadata.

## Troubleshooting

- **`permission denied for table X` sul gateway**: grant mancante o tabella nuova non coperta. Rigenerare il set dalle fonti SQL e riapplicare.
- **`permission denied for table chats` in scrittura sul titolo**: manca il grant di colonna. Riapplicare `GRANT UPDATE (title, updated_at) ON TABLE public.chats TO ...` senza allargare a `UPDATE` di tabella intera.
- **`permission denied for table chat_events` o `completions` al primo turno reale**: manca il `SELECT` richiesto dalla semantica upsert. Riapplicare `GRANT SELECT (chat_id, seq) ON chat_events` e `GRANT SELECT ON completions`, senza allargare `chat_events` a `SELECT` di tabella.
- **`internal_error` dopo `report_problem`, con SQLSTATE `42501`**: verificare il `SELECT` delle sole colonne `workspace_id`, `type`, `target_id` di `wiki_category_entries`. Il guard di `SetFileReportedProblem` deve leggerle prima di salvare il messaggio; il permesso sul campo `error_message` da solo non basta. Non rimuovere il guard e non allargare a letture o scritture di tabella intera.
- **`permission denied for schema public`**: manca `USAGE` sullo schema per il ruolo runtime.
- **`permission denied for database Y` da Go**: url di connessione che punta al database sbagliato. Il ruolo Go non deve avere accesso cross-database.
- **Go non si avvia per DDL**: comportamento atteso. Go non migra e non deve avere `CREATE`.
- **Chiavi Redis ripristinate all'avvio**: volume o `dump.rdb` residuo caricato nonostante `--save ""`. Seguire la sezione sulla pulizia dump.
- **Media attivi illeggibili prima delle due ore**: chiave di unwrapping persa per riavvio o errore Redis. Fail closed accettato, nessun fallback durevole.
- **Revoca api key non immediata**: controllare Redis e la chiave `envai-auth:denied-jti`, poi il comando di riconciliazione.
- **Credenziali demo attese dopo `migrate`**: il seeding demo non è più una migration; eseguire esplicitamente `php artisan db:seed --class=DemoTeamSeeder` solo su un database locale.
- **goose fallisce su `ltree`**: permessi o ownership dell'estensione. Verificare che la creazione avvenga come ruolo di migrazione fake filesystem.
- **Runtime fake filesystem senza permessi su tabelle esistenti**: default privileges non retroattivi. Rieseguire il blocco di riparazione.
- **Gateway che legge tabelle prima delle migration**: avvio delle repliche fuori ordine. Fermare le repliche e completare le migration.
- **Grant incoerenti dopo un restore**: riapplicare il grant set Go e riconciliare il journal `media_storage_objects`.

## Riferimenti

Autoritativi nel repository:

- [AGENTS.md](../AGENTS.md) per la regola single Postgres e seed vs migration.
- [.github/CONTRIBUTING.md](../.github/CONTRIBUTING.md) per il vincolo su `env_file` e segreti.
- [docs/envai-aaas-infra.md](envai-aaas-infra.md) per il modello a un solo Postgres e il ruolo limitato Go.
- [apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md](../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md) per PgBouncer obbligatorio e ownership delle migration.
- [apps/control-plane/substrate/directives/images/DRC-generation-scoped-media-retention.md](../apps/control-plane/substrate/directives/images/DRC-generation-scoped-media-retention.md) per Redis senza persistenza e chiavi volatili.
- [compose.yaml](../compose.yaml) per i servizi e i placeholder di configurazione.
- [apps/execution-plane/internal/auth/config.go](../apps/execution-plane/internal/auth/config.go) per `DATABASE_URL` e denylist Go.
- [apps/execution-plane/internal/orchestrator/store.go](../apps/execution-plane/internal/orchestrator/store.go) per le query Go di orchestrazione.
- [apps/control-plane/database/migrations/2026_08_23_000001_seed_default_team.php](../apps/control-plane/database/migrations/2026_08_23_000001_seed_default_team.php) e [apps/control-plane/database/seeders/DemoTeamSeeder.php](../apps/control-plane/database/seeders/DemoTeamSeeder.php) per la migration demo inerte e il seeder locale esplicito.

Riferimenti esterni come percorsi di repository:

- `digitalygo/swarm/stacks/envai-aaas-alpha/docker-compose.yml` per la materializzazione operativa alpha dei segreti e dei volumi.
- `digitalygo/swarm/substrate/traces/operations/2026-09-16-envai-aaas-alpha-deployment.md` per la traccia operativa dello stack alpha.
- `digitalygo/fake-filesystem-for-agents` per il fake filesystem, le sue migration e la sua immagine di migrazione pinnata.
