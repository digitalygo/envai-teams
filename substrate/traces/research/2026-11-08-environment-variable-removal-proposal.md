---
document_type: mycelium-research
status: proposed
created_at: 2026-11-08
source_revision: 812e8119567e3f50e2a39dc9673011306441775f
---

# Env che eliminerei dalla configurazione pubblica

## Ambito

Questa è la mia proposta per semplificare l'installazione open source di Envai Teams. Non è un elenco di rimozioni già eseguite e non autorizza modifiche al software.

La base è il [catalogo completo degli env](../../../docs/reference/environment-variables.md), confrontato con i consumer PHP, Go e Compose del worktree corrente su `feature/user-company-projects`: commit indicato nel frontmatter più le modifiche pendenti già presenti. Non è una fotografia del runtime distribuito. Non ho letto file di segreti né eseguito chiamate provider per questa analisi.

Per «eliminare un env» intendo smettere di leggerlo da `.env` e dall'ambiente dei processi, togliere le dichiarazioni e aggiornare la documentazione. Non basta nasconderlo dal template, lasciarlo con un default o rinominarlo. Quando il valore serve ancora, resta nella configurazione interna appropriata.

## Sintesi della proposta

Eliminerei prima le variabili inefficaci, quelle che espongono una sola scelta legale e quelle che permettono di cambiare nomi interni dello schema o del modello applicativo. Consoliderei poi gli alias, migrando esplicitamente le installazioni che li usano. Alcuni parametri di policy e manutenzione li trasferirei in configurazione versionata, senza eliminare i controlli che eseguono.

Non considero inutile una variabile solo perché non contiene un segreto o ha un default. Endpoint, credenziali, modelli realmente selezionabili, TLS, namespace, capacità e limiti legati all'infrastruttura possono essere necessari. Nemmeno gli opt-in dei test a pagamento o distruttivi sono flag di tutela superflui in produzione: appartengono ai test e proteggono operazioni reali.

## 1. Rimozioni prioritarie: nessun effetto operativo attuale

Queste sono le prime che toglierei. La classificazione riguarda il codice attualmente collegato, non eventuali usi futuri.

| Env | Perché lo eliminerei | Cosa preservare |
| --- | --- | --- |
| `DIRECT_DATABASE_URL` | Compose lo passa al gateway, ma nessun consumer Go lo legge | Il gateway continua a usare `DATABASE_URL` attraverso PgBouncer, mai una nuova connessione owner |
| `WIKI_LEASE_SECONDS` | Viene inserito in `wiki.lease_seconds`, ma quel campo non ha consumer applicativi | Il lease Go effettivo `WIKI_OPERATION_LEASE` e il distinto lease FFS restano invariati |
| `SPRITE_ORG` | Il valore viene letto, ma non è usato dal trasporto Sprites né per attribuire i costi nel percorso corrente | Token, autorizzazione provider e attribuzione finanziaria effettiva |
| `ENVAI_IMAGE_UPLOAD_QUOTA_LOCK_SECONDS` | Il campo `envai.images.upload_quota_lock_seconds` è dichiarato ma non consumato | Quota upload e meccanismi di concorrenza effettivamente utilizzati |
| `CHAT_TRACE_QUEUE` | Il lettore si trova in `AsyncConfigFromEnv`, che non ha call site nel prodotto | Le configurazioni e i writer effettivamente collegati |
| `CHAT_TRACE_FLUSH_INTERVAL` | Stesso lettore non collegato | Intervalli effettivi, senza affermare che questo env li controlli |
| `CHAT_TRACE_BATCH` | Stesso lettore non collegato | Batch effettivi |
| `CHAT_TRACE_WRITE_TIMEOUT` | Stesso lettore non collegato | Timeout effettivi |

Fonti verificate: [Compose](../../../compose.yaml), riga 264; [config wiki](../../../apps/control-plane/config/wiki.php), righe 15 e 22; [config Sprites](../../../apps/execution-plane/internal/sprites/config.go), righe 27-46; [config Envai](../../../apps/control-plane/config/envai.php), riga 41; [configurazione trace](../../../apps/execution-plane/internal/trace/async.go), righe 38-64. Le ricerche dei call site e dei consumer dei campi sono state incrociate con un analista indipendente.

Per i trace non propongo di cancellare una coda funzionante: propongo di togliere un'interfaccia env non cablata. Se si vuole invece rendere configurabile quel writer, sarebbe una funzionalità distinta, non una pulizia.

## 2. Scelte interne che non esporrei come env

### Wiki e riassunti

| Env | Proposta | Vincolo |
| --- | --- | --- |
| `WIKI_SUMMARY_MODEL` | Usare il modello approvato nella configurazione interna condivisa, senza override env | Mantenere tutti i controlli che ammettono solo `scaledown/summarize` e verificano il modello della risposta |
| `WIKI_SUMMARY_PROMPT_VERSION` | Versionare l'identificatore insieme al prompt, non farlo scegliere all'installatore | Mantenere i binding di nonce, modello, versione, contenuto e invocazione; riusare i checkpoint storici senza nuova inferenza |
| `WIKI_INBOX_BATCH_SIZE` | Togliere l'override env di un valore conservato soltanto per compatibilità | Non cancellare automaticamente la colonna o il campo API `batch_sizes.inbox`; il raggruppamento inbox rimane singleton |

La prima variabile è realmente limitata a un solo modello legale. La seconda ha invece effetto sui binding persistiti: non è una variabile senza effetto, ma un dettaglio di versione del software. Il testo del prompt è già nel codice.

Fonti: [servizio riassunti PHP](../../../apps/control-plane/app/Services/Wiki/SourceSummaryService.php), righe 383-410; [riassunti Go](../../../apps/execution-plane/internal/orchestrator/summary.go), righe 17-35; [config wiki Go](../../../apps/execution-plane/internal/gateway/wiki.go), righe 71-100; [creazione operazione](../../../apps/control-plane/app/Services/Wiki/OperationService.php), riga 48; [risorsa operazione](../../../apps/control-plane/app/Http/Resources/v1/Wiki/WikiOperationResource.php).

Non applicherei questa motivazione a `WIKI_DECISIONS_MODEL`: oggi è configurabile, non validato come valore unico. Una futura decisione di fissarlo richiede una modifica esplicita del contratto di configurazione, non la falsa affermazione che sia già costante.

### Database e schema applicativo

| Env | Proposta | Perché |
| --- | --- | --- |
| `DB_CONNECTION` | Fissare `pgsql` nella configurazione del prodotto | Il prodotto e le suite con database richiedono PostgreSQL; non offrire una scelta di driver che il sistema completo non supporta |
| `DB_FOREIGN_KEYS` | Rimuovere il ramo di configurazione SQLite non supportato | Non riguarda il database di produzione del prodotto |
| `DB_SOCKET` | Rimuovere l'opzione dei rami MySQL/MariaDB | Non è usata da PostgreSQL |
| `DB_COLLATION` | Rimuovere l'opzione dei rami MySQL/MariaDB | Non è usata dal ramo PostgreSQL corrente |
| `MYSQL_ATTR_SSL_CA` | Rimuovere l'opzione dei rami MySQL/MariaDB | Non è il controllo TLS PostgreSQL, che deve restare |
| `DB_CHARSET` | Rendere esplicita la policy UTF-8 nella configurazione PostgreSQL | È usato anche da PostgreSQL: questa è una scelta di policy, non rimozione di codice morto |
| `DB_CACHE_CONNECTION` | Usare il collegamento applicativo appropriato nella configurazione interna | Non chiedere all'installatore il nome di una connessione Laravel interna |
| `DB_CACHE_TABLE` | Tenere il nome della tabella coerente con le migrazioni | Non esporre lo schema come parametro di installazione |
| `DB_CACHE_LOCK_CONNECTION` | Configurazione interna del collegamento dei lock | Conservare la semantica dei lock e il backend condiviso |
| `DB_CACHE_LOCK_TABLE` | Nome della tabella definito dal software | Conservare tabella e comportamento effettivi |
| `DB_QUEUE_CONNECTION` | Configurazione interna della connessione della coda database | Non eliminare la scelta del backend di coda |
| `DB_QUEUE_TABLE` | Nome della tabella definito dal software | Le migrazioni creano la struttura attesa |
| `SESSION_TABLE` | Nome della tabella definito dal software | La revoca delle sessioni deve continuare a colpire la tabella corretta |
| `REDIS_CLIENT` | Fissare `phpredis` nel profilo ufficiale delle immagini | È l'estensione installata dalle immagini attuali; un altro client richiede un profilo realmente supportato |
| `ENVAI_MEDIA_KEY_CONNECTION` | Fissare la connessione interna dedicata al keyring | Non consentire la selezione accidentale di una connessione con prefissi o proprietà incompatibili |

Fonti: [database](../../../apps/control-plane/config/database.php), righe 20-115 e 149; [cache](../../../apps/control-plane/config/cache.php), righe 44-47; [coda](../../../apps/control-plane/config/queue.php), righe 40-41 e 106-125; [sessioni](../../../apps/control-plane/config/session.php), riga 89; [invalidazione sessioni](../../../apps/control-plane/app/Services/Auth/HumanSessionInvalidator.php), righe 12-21; [config media](../../../apps/control-plane/config/envai.php), righe 44-57.

Non basta cancellare `DB_CONNECTION` dal template: oggi il fallback Laravel è `sqlite`, e lo stesso env è letto anche dalla configurazione delle code. La proposta richiede fissare correttamente PostgreSQL in tutti quei consumer e adeguare i test e la CI. Non richiede convertire o ricreare il database esistente.

Le scelte del backend cache, della coda o delle sessioni non sono la stessa cosa dei nomi interni delle loro connessioni e tabelle. Non le cancellerei in blocco sotto l'etichetta «default Laravel».

### Modello di autenticazione

| Env | Proposta | Cosa non deve cambiare |
| --- | --- | --- |
| `AUTH_GUARD` | Default applicativo interno `web` | Rimangono distinti il guard della sessione umana e quello delle API key |
| `AUTH_MODEL` | Modello applicativo `App\Models\User` | Nessun cambiamento agli utenti, ai ruoli o alla verifica email |
| `AUTH_PASSWORD_BROKER` | Broker applicativo interno `users` | Flusso di recupero password |
| `AUTH_PASSWORD_RESET_TOKEN_TABLE` | Nome della tabella definito dalle migrazioni | Token esistenti, scadenza e throttling |

Fonte: [configurazione autenticazione](../../../apps/control-plane/config/auth.php), righe 19-20, 71 e 102. Sono dettagli del modello applicativo, non credenziali di installazione.

Non includo qui `AUTH_PASSWORD_TIMEOUT`, `BCRYPT_ROUNDS` o le opzioni dei cookie: hanno effetti di sicurezza reali. Eventuali policy più rigide vanno decise e verificate separatamente.

## 3. Alias che consoliderei

Questi env funzionano: eliminarli senza migrare la configurazione può rompere un'installazione.

| Env da ritirare | Canonico da mantenere | Passaggio necessario |
| --- | --- | --- |
| `WIKI_MAINTENANCE_MODEL` | `WIKI_SUPERVISOR_MODEL` e `WIKI_SUBAGENT_MODEL` | Rendere espliciti i due ruoli prima di rimuovere il fallback legacy |
| `EXA_API_TOKEN` | `EXA_API_KEY` | Trasferire la credenziale nel nome canonico; non eliminare l'accesso a Exa |
| `WIKI_FFS_API_URL` | `FAKESYSTEM_API_URL` nel processo PHP | Verificare che i due percorsi usino lo stesso backend FFS; conservare gli eventuali indirizzi diversi necessari nelle reti dei due piani |

Fonti: [config wiki Go](../../../apps/execution-plane/internal/gateway/wiki.go), righe 49-77; [Exa](../../../apps/execution-plane/internal/orchestrator/exa.go), righe 41-44; [config wiki PHP](../../../apps/control-plane/config/wiki.php), riga 18. Non unificherei insieme a questi URL i token: scopi e diritti restano distinti.

## 4. Parametri che sposterei dall'env alla configurazione versionata

Questi **non sono no-op**. La mia preferenza è non far configurare all'installatore i dettagli del connector, della paginazione e del recupero interno. Toglierei la lettura env, ma manterrei valori, limiti, controlli ed eventuali profili avanzati nella configurazione del software.

Questa scelta comporta un costo: alcune personalizzazioni richiederebbero una configurazione versionata o un'immagine personalizzata invece di un semplice override di processo. Se vogliamo supportare la regolazione di un parametro per singola installazione senza cambiare immagine, quell'env ha uno scopo reale e va conservato. Non propongo di rendere inefficaci configurazioni esistenti senza documentarlo.

### Connector del catalogo modelli

| Env | Dove lo terrei | Comportamento da preservare |
| --- | --- | --- |
| `ENVAI_MODEL_CATALOG_MAX_ATTEMPTS` | Policy del connector | Budget di retry, senza richieste infinite |
| `ENVAI_MODEL_CATALOG_RETRY_DELAY_MS` | Policy del connector | Backoff fra richieste |
| `ENVAI_MODEL_CATALOG_MAX_RETRY_AFTER` | Policy del connector | Gestione limitata del `Retry-After` |
| `ENVAI_MODEL_CATALOG_PAGE_SIZE` | Policy di paginazione | Importazione completa e compatibilità con il provider |
| `ENVAI_MODEL_CATALOG_MAX_PAGES` | Policy di paginazione | Limite tecnico senza disattivazioni parziali del catalogo |
| `ENVAI_MODEL_CATALOG_SHRINK_PERCENT` | Policy di riconciliazione | Protezione dalle riduzioni anomale del catalogo |
| `ENVAI_MODEL_CATALOG_LOCK_SECONDS` | Policy di esclusione concorrente | Lock sufficientemente lungo per la durata massima del sync |

Terrei invece configurabili `ENVAI_MODEL_CATALOG_CONNECT_TIMEOUT` e `ENVAI_MODEL_CATALOG_TIMEOUT`, perché rispondono a condizioni di rete reali. Non fisserei globalmente `ENVAI_MODEL_CATALOG_LOCK_KEY` senza una strategia di namespace sicura. Retry, pagine, timeout e durata del lock devono essere valutati insieme.

Fonte: [config del catalogo](../../../apps/control-plane/config/envai.php), righe 96-106.

### Reporting

| Env | Perché lo renderei interno |
| --- | --- |
| `ENVAI_REPORTING_MAX_DAYS` | Policy dell'interfaccia di reporting e protezione delle query |
| `ENVAI_REPORTING_DEFAULT_DAYS` | Default funzionale, non dato di installazione |
| `ENVAI_REPORTING_PER_PAGE` | Default funzionale della paginazione |
| `ENVAI_REPORTING_MAX_PER_PAGE` | Limite delle risposte |
| `ENVAI_REPORTING_MAX_LOG_PER_PAGE` | Limite delle risposte dei log |

Fonte: [config reporting](../../../apps/control-plane/config/envai.php), righe 60-65. I limiti restano applicati. Un'esigenza esplicita di policy differenti per installazione giustificherebbe mantenerli come opzioni avanzate.

### Journal media

| Env | Perché lo renderei interno |
| --- | --- |
| `ENVAI_MEDIA_JOURNAL_WRITE_LEASE_SECONDS` | Parte della policy coordinata dei lease |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_LEASE_SECONDS` | Parte della policy di recupero concorrente |
| `ENVAI_MEDIA_JOURNAL_PENDING_GRACE_SECONDS` | Parte della prova di recuperabilità degli oggetti |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_BATCH` | Dettaglio del reclaimer |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_OVERLAP_MINUTES` | Dettaglio della scansione del journal |

Fonte: [config media](../../../apps/control-plane/config/envai.php), righe 53-57. Questi valori hanno effetti reali su concorrenza e recupero; non li tratterei come un'eliminazione meccanica. Restano invariati il TTL assoluto dei media, le prove di proprietà e i criteri per cancellare un oggetto. Il tuning per storage particolarmente lento potrebbe richiedere un profilo avanzato invece di costanti universali.

### Parametri contabili legacy

| Env | Proposta |
| --- | --- |
| `SPRITE_CPU_USD_PER_HOUR` | Parametro contabile controllato e versionato, non prezzo liberamente modificabile nell'env |
| `SPRITE_RAM_USD_PER_GB_HOUR` | Stessa policy, senza cambiare la formula |
| `TOOL_CALL_USD` | Eliminare l'override env, mantenendo il comportamento contabile previsto nel percorso che lo usa |

Fonti: [pricing Go](../../../apps/execution-plane/internal/completions/pricing.go), righe 18-23; [consumer nel lifecycle](../../../apps/execution-plane/internal/orchestrator/lifecycle.go), righe 429-437; [direttiva billing](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md).

Sono input reali del calcolo dei costi dei completamenti, non variabili inattive. La rimozione non deve cambiare costi già registrati, formule o settlement, né confondere il calcolo legacy Go con il ledger finanziario Laravel. La politica Sprites approssimata già approvata e le tariffe congelate restano quelle normative.

### Percorsi dei tool nel profilo container ufficiale

| Env | Proposta |
| --- | --- |
| `WIKI_FFMPEG_BINARY` | Nome del tool nella configurazione interna del profilo ufficiale |
| `WIKI_FFPROBE_BINARY` | Stessa scelta |
| `WIKI_PDFINFO_BINARY` | Stessa scelta |
| `WIKI_QPDF_BINARY` | Stessa scelta |

Fonte: [config conversione](../../../apps/control-plane/config/wiki_conversion.php), righe 11-14, e [immagine di produzione](../../../Dockerfile.control-plane).

Le immagini ufficiali installano già questi tool. Prima di togliere gli override bisogna decidere come supportare installazioni fuori dai container o percorsi personalizzati. Non propongo di cancellare tool, introdurre renderer alternativi o saltare la validazione PDF; in un profilo bare metal questi env possono restare giustificati.

### Cap di MEMORY.md

| Env | Proposta |
| --- | --- |
| `FAKESYSTEM_MAX_MEMORY_CHARS` | Portare il cap previsto dal prodotto nella configurazione interna, senza un override env capace di ampliarlo |

Fonte: [config fake filesystem](../../../apps/control-plane/config/envai.php), riga 33; [istruzioni del repository](../../../AGENTS.md), vincolo di 12.000 caratteri su `MEMORY.md`. Il cap rimane, non viene rimosso né alzato.

## 5. Consolidamenti possibili, non rimozioni automatiche

### Un solo origin interno del control plane

Valuterei il ritiro di questi env separati se confermiamo che tutti puntano allo stesso servizio Laravel:

- `WIKI_CONTROL_PLANE_URL`.
- `CHAT_ATTACHMENTS_CONTROL_URL`.
- `CRON_CONTROL_PLANE_URL`.
- `BILLING_CONTROL_PLANE_URL`.

L'idea è una sola impostazione dell'origin interno, non un URL pubblico ricavato da `APP_URL` o `JWKS_URL`: quei due possono avere scopi e percorsi di rete diversi. Questo è un consolidamento architetturale da approvare, non una nuova variabile già esistente da impostare oggi. Se servono upstream diversi per scopo, gli env separati hanno una ragione e vanno mantenuti. I secret HMAC e i bearer non si unificano.

### Un unico profilo di storage privato

Valuterei anche questi selettori:

- `WIKI_SOURCE_DISK`.
- `CHAT_ATTACHMENTS_DISK`.
- `FILESYSTEM_DISK`.

Nel profilo ufficiale gli originali e i media richiedono storage S3 privato. Preferirei una configurazione del profilo che imposti i dischi corretti, senza chiedere all'installatore nomi interni Laravel. Non eliminerei però i selettori finché non è verificato l'impatto su alias di dischi, test e storage separato per subsystem. `FILESYSTEM_DISK` è consumato anche dalle immagini: lasciarlo ricadere su `local` rompe il requisito di produzione.

Fonti: [selettore disco immagini](../../../apps/control-plane/app/Services/AI/Lifecycle/ImageStorageDiskResolver.php), righe 21-53; [config wiki](../../../apps/control-plane/config/wiki.php), riga 7; [config allegati](../../../apps/control-plane/config/chat_attachments.php), riga 7.

Questi due consolidamenti sono una seconda decisione, non fanno parte delle rimozioni inequivoche della sezione 1.

## 6. Env che non eliminerei con questa pulizia

| Area | Env o famiglia | Motivo |
| --- | --- | --- |
| Segreti | `APP_KEY`, `APP_PREVIOUS_KEYS`, `EXECUTION_SIGNING_KEK`, chiavi provider, password, secret webhook e token interni | Sono credenziali o materiale crittografico reali; non vanno unificati per ridurre il numero di righe |
| Attribuzione | `WIKI_MISTRAL_ACCOUNT_ID`, `WIKI_ELEVENLABS_ACCOUNT_ID`, `OPENROUTER_ACCOUNT_ID` | Servono a binding e contabilità; il fatto che un ID non sia trasmesso al provider non lo rende inutile |
| Modelli | `WIKI_SUPERVISOR_MODEL`, `WIKI_SUBAGENT_MODEL`, `WIKI_INBOX_PROPOSER_1_MODEL`, `WIKI_INBOX_PROPOSER_2_MODEL`, `WIKI_INBOX_PROPOSER_3_MODEL`, `WIKI_DECISIONS_MODEL`, `WIKI_FALLBACK_SUBAGENT_MODEL` | Costi e qualità dipendono dalle scelte reali dei modelli; non li confondo con il riassuntore a valore unico |
| Funzioni | `WIKI_ENABLED`, `CHAT_ATTACHMENTS_ENABLED`, `BILLING_ENABLED`, `BILLING_PAYMENTS_ENABLED`, `ENVAI_MEDIA_ENCRYPTION_ENABLED` | Sono controlli funzionali effettivi, non attestazioni manuali. La decisione corrente è lasciarli; non si abilita nulla implicitamente |
| Rete | `APP_URL`, `DATABASE_URL`, `DB_URL`, `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD`, `DB_SSLMODE`, URL Redis e provider | Rete, database e TLS variano davvero tra installazioni |
| S3 | `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, `AWS_DEFAULT_REGION`, `AWS_BUCKET`, `AWS_ENDPOINT`, `AWS_USE_PATH_STYLE_ENDPOINT` | Regione, bucket, endpoint e compatibilità sono scelte di installazione reali |
| Isolamento | `EXECUTION_USAGE_REDIS_PREFIX`, `DENY_LIST_KEY`, `ENVAI_MEDIA_KEY_PREFIX`, `ENVAI_MEDIA_STORAGE_PREFIX`, `CACHE_PREFIX`, `REDIS_PREFIX`, `ENVAI_MODEL_CATALOG_LOCK_KEY` | Non si sostituiscono con nomi globali fissi rischiando collisioni o perdita di revoche/spool/keyring |
| Backend | `QUEUE_CONNECTION`, `CACHE_STORE`, `SESSION_DRIVER`, `MAIL_MAILER` e credenziali delle alternative supportate | Le alternative hanno effetti reali. Limitare formalmente i backend supportati è una decisione separata |
| Sicurezza e sessioni | `BCRYPT_ROUNDS`, `AUTH_PASSWORD_TIMEOUT`, `SESSION_LIFETIME`, `SESSION_DOMAIN`, `SESSION_COOKIE`, `SESSION_SECURE_COOKIE`, `SESSION_HTTP_ONLY`, `SESSION_SAME_SITE` | Non fissare valori meno sicuri o rompere deployment HTTPS e convivenza di applicazioni |
| Risorse | `CHAT_CONTEXT_WINDOW_TOKENS`, `CHAT_COMPACTION_THRESHOLD`, `SUBAGENT_DEPTH`, limiti byte/durata di wiki e allegati, `COMPLETION_BODY_LIMIT` | Limiti e capacità hanno effetti reali su memoria, provider e consumo |
| Retry wiki | `WIKI_FILE_MAX_ATTEMPTS`, `WIKI_FILE_TIMEOUT`, `WIKI_RETRY_BACKOFF`, `WIKI_FALLBACK_COOLDOWN`, `WIKI_CIRCUIT_FAILURES` | Influenzano lavoro, retry e costo. Non sono no-op e non autorizzano il replay di esiti ignoti |
| Retention | `ENVAI_CHAT_EVENT_RETENTION_DAYS`, `ENVAI_CHAT_CONTEXT_RETENTION_DAYS`, `CHAT_CRON_TERMINAL_RETENTION_DAYS`, `CHAT_ATTACHMENTS_DRAFT_RETENTION_HOURS`, `CHAT_ATTACHMENTS_RETENTION_DAYS` | Cambiano la conservazione e cancellazione dei dati, non soltanto la presentazione |
| Scelte d'infrastruttura | Timeout HTTP, tuning Redis, capacità/lease delle code, porte e parametri dei servizi nativi | Non li cancellerei solo perché hanno già un default |
| Test e CI | `WIKI_SMOKE_DISPOSABLE_DATABASES`, `ENV101_BILLING_CROSSPLANE`, `ENVAI_VFS_TEST`, `ENVAI_SPRITES_TEST`, `LAB_LIVE_MAX_REQUESTS`, `LAB_LIVE_MAX_COST_USD`, configurazione degli harness e segreti CI | Non sono prerequisiti di produzione. Proteggono test distruttivi o a pagamento e devono restare separati |

Alcune opzioni di backend meritano una verifica prima di essere pubblicizzate come liberamente intercambiabili: ad esempio [HumanSessionInvalidator](../../../apps/control-plane/app/Services/Auth/HumanSessionInvalidator.php) revoca le sessioni persistite soltanto quando il driver è `database`. Non trasformerei questa osservazione in una rimozione silenziosa di `SESSION_DRIVER`; prima si deve scegliere e documentare il contratto delle sessioni supportate.

## 7. Già rimossi o inattivi: non contarli come nuove rimozioni

| Env | Stato |
| --- | --- |
| `WIKI_MISTRAL_LIMITS_VERIFIED` | Già eliminato: non va reintrodotto, nemmeno con default |
| `WIKI_ELEVENLABS_LIMITS_VERIFIED` | Già eliminato: stesso vincolo |
| `WIKI_SUMMARY_MAX_DESCRIPTION_CHARS` | Già obsoleto e non letto; non riproporre un limite sostitutivo |
| `EXECUTION_USAGE_SPOOL_DIR` | Già ritirato; spool attuale su Redis |
| `DB_ENCRYPT` | Solo riga commentata della configurazione SQL Server |
| `DB_TRUST_SERVER_CERTIFICATE` | Solo riga commentata della configurazione SQL Server |
| `POSTMARK_MESSAGE_STREAM_ID` | Solo riga commentata della configurazione mail |

`DIRECT_DATABASE_URL` resta nella sezione 1 perché la dichiarazione attiva in Compose è ancora da togliere, anche se il gateway non la usa.

## Priorità che seguirei

1. Eliminare le dichiarazioni e i lettori inefficaci della sezione 1, rettificando anche le descrizioni del catalogo che oggi possono farli sembrare configurabili.
2. Togliere gli env a scelta unica e i nomi interni di modello/schema, mantenendo configurazione effettiva, compatibilità dei dati e controlli.
3. Migrare gli alias verso i nomi canonici, senza interrompere installazioni che usano ancora quelli legacy.
4. Decidere quali parametri della sezione 4 debbano essere configurazione versionata e quali debbano rimanere avanzati per esigenze concrete di deployment.
5. Valutare separatamente consolidamento degli origin e selettori storage. Non mischiare queste decisioni con una cancellazione massiva di env.

Non farei una ricerca/sostituzione globale. La futura implementazione deve ricontrollare i consumer, misurare il comportamento su configurazione standard e personalizzata, preservare le richieste già ammesse e dimostrare con test che default, binding, isolamento, limiti e contabilità non siano cambiati per errore.

## Vincoli e verifiche

Queste sono proposte di interfaccia di configurazione, non richieste di disabilitare autenticazione, finanziamento, cap, controlli PDF, keyring, retention o isolamento. Restano autoritative la [direttiva billing](../../../apps/control-plane/substrate/directives/billing/DRC-company-credit-and-spend-limits.md), la [direttiva di tenancy](../../../apps/control-plane/substrate/directives/auth/DRC-envai-company-project-tenancy.md), la [direttiva infrastrutturale](../../../apps/control-plane/substrate/directives/infrastructure/DRC-envai-aaas-control-execution-plane.md) e le [aspettative billing](../../../apps/control-plane/substrate/expectations/billing/EXP-company-credit-and-spend-limits.md).

Le indicazioni sono state incrociate con analisi indipendenti e verificate sui consumer effettivi. Ho distinto dichiarazioni senza consumer, alias funzionanti, metadati di compatibilità, singoli valori ammessi e vere opzioni operative. Il documento non è un piano di esecuzione approvato e non afferma che il catalogo o il runtime siano già stati modificati secondo queste proposte.

Test eseguibili, copertura e gate automatici: N/A, ricerca e Markdown soltanto. Verifiche applicabili: confronto con il catalogo e i sorgenti, correttezza dei riferimenti, lint Markdown e assenza di modifiche al codice o ai segreti.
