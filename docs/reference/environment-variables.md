# Catalogo delle variabili d'ambiente

Elenco ricercabile delle variabili d'ambiente di configurazione per operatori lette dal codice versionato di Envai Teams: control plane Laravel, execution plane Go, Compose, build, edge, resendbox e harness di test. Una variabile per riga. Non è l'elenco di ogni variabile locale di script o fixture (vedi [Fuori scope](#come-vengono-risolti-i-valori)). Le fonti sono in [Fonti](#fonti). Per semantica estesa, vincoli e procedure vedi [Configuration](configuration.md) (in inglese).

Colonne: **Segreta** indica se il valore è un segreto (non committare mai valori reali); **Default** è il default effettivo del codice, oppure `Compose:` quando il default sta in `compose.yaml` (`${VAR:-default}`), oppure `.env.example:` quando è solo il valore del template. `vuoto` significa stringa vuota o non impostata.

## Come vengono risolti i valori

- **Template**: copia `.env.example` in `.env` nella root del repository. Non inserire segreti reali in file versionati.
- **Standard di `.env`**: `.env` contiene solo segreti. Le impostazioni non segrete vivono nella configurazione versionata (`config/*.php`, default Go) o nei valori espliciti di Compose. Questo catalogo non chiede di valorizzare ogni variabile elencata: impostane solo una quando devi cambiare il default.
- **Control plane (PHP)**: `config/*.php` legge `env()`. Laravel carica `.env` ma una variabile già presente nell'ambiente del processo ha la precedenza. Quindi le variabili passate dal blocco `environment` di Compose vincono su `.env`.
- **Execution plane (Go)**: il gateway riceve solo le variabili elencate in modo esplicito nel servizio `gateway` di `compose.yaml`. Compose le interpola da `.env` o dalla shell con `${VAR:-default}`. Una variabile non elencata lì (ad esempio `JWKS_REFRESH_COOLDOWN`) non arriva al gateway anche se presente in `.env`.
- **Valori letterali in Compose**: righe senza `${...}` (ad esempio `WIKI_INBOX_PROPOSER_1_MODEL`, `CRON_GATEWAY_URL`, `DATABASE_URL`, `REDIS_URL`, `JWKS_URL`, `CHAT_CRON_MAX_DURATION_DAYS`, `BILLING_CONTROL_PLANE_URL`) non possono essere sovrascritte da `.env`. Si modificano nel file Compose.
- **`MAX_TOKENS`**: non esiste come variabile e non è configurabile per agente. I limiti si applicano per turno nel runtime.
- **Variabili `_FILE`**: supportate solo dove indicato nella sezione [Scenario e harness di test](#scenario-e-harness-di-test). Il gateway normale (`cmd/gateway`) non generalizza `_FILE`.
- **Fuori scope**: variabili di terze parti non lette dal nostro codice (ad esempio quelle di Swarm esterno), variabili generiche del sistema operativo (`HOME`, `PATH`, `XDG_*`) e documentazione storica in `docs/envai-aaas-*.md`. I default fissi non-env (ad esempio la tariffa di billing) non sono variabili.
- **Console**: il frontend Next.js è un export statico che non legge variabili runtime dal browser e non deve mai esporre segreti o chiavi lato client. Esiste solo l'argomento di build non segreto `NEXT_PUBLIC_IMAGE_NOTIFICATIONS_ENABLED` (default `false`, solo sullo stage `console-build`) e `PORT` per il server e2e.

## Client API

Queste sono variabili di comodo dei tutorial per `curl` e SDK, non configurazione del server. Nessun container applicativo legge `BASE_URL` o `ENVAI_API_KEY`.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `BASE_URL` | No | nessuno | Origin del servizio chiamato dal client, senza suffisso `/api/v1` |
| `ENVAI_API_KEY` | Sì | nessuno | Chiave API di progetto inviata dal client come Bearer; distinta dalle chiavi dei provider |

## Applicazione Laravel

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `APP_NAME` | No | `Laravel` (template `Laravel`) | Nome applicazione, usato anche nei prefissi cache, Redis e sessione |
| `APP_ENV` | No | `production` (template `local`) | Ambiente. I seeder con credenziali note sono no-op fuori da `local` |
| `APP_KEY` | Sì | vuoto | Chiave di cifratura Laravel |
| `APP_PREVIOUS_KEYS` | Sì | vuoto | Chiavi precedenti separate da virgola per la rotazione |
| `APP_DEBUG` | No | `false` (template `true`) | Modalità debug. Mai `true` in produzione |
| `APP_URL` | No | `http://localhost` | URL pubblico, base dei callback asincroni dei provider immagini e del link inviti |
| `APP_LOCALE` | No | `en` | Locale |
| `APP_FALLBACK_LOCALE` | No | `en` | Locale di riserva |
| `APP_FAKER_LOCALE` | No | `en_US` | Locale di Faker per seeder e factory |
| `APP_MAINTENANCE_DRIVER` | No | `file` | Driver modalità manutenzione |
| `APP_MAINTENANCE_STORE` | No | `database` | Store usato se il driver di manutenzione è `cache` |
| `BCRYPT_ROUNDS` | No | `.env.example: 12` | Round bcrypt (letto dalla configurazione hashing di Laravel) |
| `BROADCAST_CONNECTION` | No | `.env.example: log` | Connessione broadcast |
| `VITE_APP_NAME` | No | `.env.example: ${APP_NAME}` | Nome esposto a Vite |

## Autenticazione Laravel

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `AUTH_GUARD` | No | `web` | Guard predefinito |
| `AUTH_MODEL` | No | `User` | Modello utente |
| `AUTH_PASSWORD_BROKER` | No | `users` | Broker reset password |
| `AUTH_PASSWORD_RESET_TOKEN_TABLE` | No | `password_reset_tokens` | Tabella token di reset |
| `AUTH_PASSWORD_TIMEOUT` | No | `10800` | Secondi di validità della conferma password |
| `ENVAI_PASSWORD_RESET_URL` | No | vuoto | URL pubblico per il reset password |
| `ENVAI_INVITATION_EXPIRY_DAYS` | No | `7` | Giorni di validità di un invito aziendale |
| `ENVAI_INVITATION_LANDING_URL` | No | `${APP_URL}/console/invitations/accept` | URL di atterraggio degli inviti (il token viaggia nel fragment) |

## Database (Laravel)

Il prodotto richiede PostgreSQL (`DB_CONNECTION=pgsql`, template), anche nelle suite di test che usano il database. `sqlite` è il fallback della configurazione Laravel ereditata, non un'alternativa di deployment o un'autorizzazione a eseguire i test Pest su SQLite. Le connessioni `mysql`, `mariadb` e `sqlsrv` sono alternative di configurazione fornite dal framework Laravel: elencarle qui non rende MySQL, MariaDB o SQL Server database supportati né autorizza un deploy su di essi.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `DB_CONNECTION` | No | `sqlite` (template `pgsql`) | Driver predefinito. Anche usato dalla coda e dai failed jobs |
| `DB_URL` | Sì | vuoto | DSN completo. Se impostato prevale sui campi singoli (i test Pest richiedono che sia non impostato) |
| `DB_HOST` | No | `127.0.0.1` (template `pgsql`) | Host. Default `localhost` per SQL Server |
| `DB_PORT` | No | `3306`, `5432` per pgsql, `1433` per SQL Server (template `5432`) | Porta |
| `DB_DATABASE` | No | `laravel` (sqlite: `database/database.sqlite`; Compose: `laravel`) | Nome database. I test Pest usano `testing` |
| `DB_USERNAME` | No | `root` (Compose: `sail`) | Utente |
| `DB_PASSWORD` | Sì | vuoto (Compose: `secret`, solo sviluppo) | Password. In produzione usare un valore forte |
| `DB_SOCKET` | No | vuoto | Socket unix MySQL e MariaDB |
| `DB_CHARSET` | No | `utf8mb4` (pgsql e SQL Server: `utf8`) | Charset |
| `DB_COLLATION` | No | `utf8mb4_unicode_ci` | Collation MySQL e MariaDB |
| `DB_SSLMODE` | No | `prefer` | Modalità TLS di PostgreSQL |
| `DB_FOREIGN_KEYS` | No | `true` | Chiavi esterne SQLite |
| `MYSQL_ATTR_SSL_CA` | No | vuoto | CA TLS per MySQL e MariaDB |

## Redis (Laravel)

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `REDIS_CLIENT` | No | `phpredis` | Client PHP |
| `REDIS_CLUSTER` | No | `redis` | Modalità cluster |
| `REDIS_PREFIX` | No | `<app>-database-` | Prefisso chiavi |
| `REDIS_PERSISTENT` | No | `false` | Connessioni persistenti |
| `REDIS_URL` | Sì | vuoto | URL completo. Letto anche dal gateway Go (vedi [Execution plane](#execution-plane-go)) |
| `REDIS_HOST` | No | `127.0.0.1` (template `redis`) | Host |
| `REDIS_USERNAME` | No | vuoto | Utente |
| `REDIS_PASSWORD` | Sì | vuoto (template `null`) | Password |
| `REDIS_PORT` | No | `6379` | Porta |
| `REDIS_DB` | No | `0` | Database logico |
| `REDIS_CACHE_DB` | No | `1` | Database logico della cache |
| `REDIS_MAX_RETRIES` | No | `3` | Tentativi massimi |
| `REDIS_BACKOFF_ALGORITHM` | No | `decorrelated_jitter` | Algoritmo di backoff |
| `REDIS_BACKOFF_BASE` | No | `100` | Backoff base in ms |
| `REDIS_BACKOFF_CAP` | No | `1000` | Backoff massimo in ms |

## Cache, coda e sessione (Laravel)

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `CACHE_STORE` | No | `database` | Store cache. Alternative: `array`, `redis`, `memcached`, `dynamodb`, `file` |
| `CACHE_PREFIX` | No | `<app>-cache-` | Prefisso chiavi cache |
| `DB_CACHE_CONNECTION` | No | vuoto | Connessione per lo store `database` |
| `DB_CACHE_TABLE` | No | `cache` | Tabella cache |
| `DB_CACHE_LOCK_CONNECTION` | No | vuoto | Connessione dei lock cache |
| `DB_CACHE_LOCK_TABLE` | No | `cache_locks` | Tabella dei lock |
| `REDIS_CACHE_CONNECTION` | No | `cache` | Connessione Redis della cache |
| `REDIS_CACHE_LOCK_CONNECTION` | No | `default` | Connessione Redis dei lock |
| `MEMCACHED_HOST` | No | `127.0.0.1` | Host Memcached |
| `MEMCACHED_PORT` | No | `11211` | Porta Memcached |
| `MEMCACHED_USERNAME` | No | vuoto | Utente Memcached |
| `MEMCACHED_PASSWORD` | Sì | vuoto | Password Memcached |
| `MEMCACHED_PERSISTENT_ID` | No | vuoto | ID connessione persistente |
| `DYNAMODB_CACHE_TABLE` | No | `cache` | Tabella DynamoDB |
| `DYNAMODB_ENDPOINT` | No | vuoto | Endpoint DynamoDB |
| `QUEUE_CONNECTION` | No | `database` | Connessione coda. Alternative: `sync`, `redis`, `beanstalkd`, `sqs` |
| `QUEUE_FAILED_DRIVER` | No | `database-uuids` | Driver dei job falliti |
| `QUEUE_WORKER_TIMEOUT` | No | `180` | Timeout in secondi del worker nel container control plane (`Dockerfile.control-plane`, `docker-entrypoint.sh`) |
| `CONTAINER_ROLE` | No | `app` | Ruolo del container control plane nell'entrypoint. Valori accettati: `app`, `queue-worker`, `scheduler`, `migrate`. Qualsiasi altro valore termina con errore |
| `DB_QUEUE_CONNECTION` | No | vuoto | Connessione per la coda `database` |
| `DB_QUEUE_TABLE` | No | `jobs` | Tabella job |
| `DB_QUEUE` | No | `default` | Nome coda |
| `DB_QUEUE_RETRY_AFTER` | No | `90` (immagine: `240`) | Secondi prima del retry. Deve superare `QUEUE_WORKER_TIMEOUT` |
| `REDIS_QUEUE_CONNECTION` | No | `default` | Connessione Redis della coda |
| `REDIS_QUEUE` | No | `default` | Nome coda Redis |
| `REDIS_QUEUE_RETRY_AFTER` | No | `90` (immagine: `240`) | Secondi prima del retry |
| `BEANSTALKD_QUEUE_HOST` | No | `localhost` | Host Beanstalkd |
| `BEANSTALKD_QUEUE` | No | `default` | Coda Beanstalkd |
| `BEANSTALKD_QUEUE_RETRY_AFTER` | No | `90` | Secondi prima del retry |
| `SQS_PREFIX` | No | `https://sqs.us-east-1.amazonaws.com/your-account-id` | Prefisso URL SQS |
| `SQS_QUEUE` | No | `default` | Coda SQS |
| `SQS_SUFFIX` | No | vuoto | Suffisso SQS |
| `SESSION_DRIVER` | No | `database` | Driver sessione |
| `SESSION_LIFETIME` | No | `120` | Minuti di vita |
| `SESSION_EXPIRE_ON_CLOSE` | No | `false` | Scade alla chiusura del browser |
| `SESSION_ENCRYPT` | No | `false` | Cifra i dati di sessione |
| `SESSION_CONNECTION` | No | vuoto | Connessione database o Redis |
| `SESSION_TABLE` | No | `sessions` | Tabella sessioni |
| `SESSION_STORE` | No | vuoto | Store cache per le sessioni |
| `SESSION_COOKIE` | No | `<app>-session` | Nome cookie |
| `SESSION_PATH` | No | `/` | Path del cookie |
| `SESSION_DOMAIN` | No | vuoto (template `null`) | Dominio del cookie |
| `SESSION_SECURE_COOKIE` | No | vuoto | Cookie solo HTTPS |
| `SESSION_HTTP_ONLY` | No | `true` | Cookie non leggibile da JavaScript |
| `SESSION_SAME_SITE` | No | `lax` | Attributo SameSite |
| `SESSION_PARTITIONED_COOKIE` | No | `false` | Cookie partizionato |

## Log e mail (Laravel)

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `LOG_CHANNEL` | No | `stack` | Canale di log |
| `LOG_STACK` | No | `single` | Canali dello stack |
| `LOG_LEVEL` | No | `debug` | Livello minimo |
| `LOG_DEPRECATIONS_CHANNEL` | No | `null` | Canale per le deprecazioni |
| `LOG_DEPRECATIONS_TRACE` | No | `false` | Include lo stack trace delle deprecazioni |
| `LOG_DAILY_DAYS` | No | `14` | Giorni di retention del canale `daily` |
| `LOG_SLACK_WEBHOOK_URL` | Sì | vuoto | Webhook Slack |
| `LOG_SLACK_USERNAME` | No | `Laravel Log` | Nome mittente Slack |
| `LOG_SLACK_EMOJI` | No | `:boom:` | Emoji Slack |
| `LOG_PAPERTRAIL_HANDLER` | No | `SyslogUdpHandler` | Handler Papertrail |
| `PAPERTRAIL_URL` | No | vuoto | Host Papertrail |
| `PAPERTRAIL_PORT` | No | vuoto | Porta Papertrail |
| `LOG_STDERR_FORMATTER` | No | vuoto | Formatter del canale `stderr` |
| `LOG_SYSLOG_FACILITY` | No | `LOG_USER` | Facility syslog |
| `MAIL_MAILER` | No | `log` | Mailer. Alternative: `smtp`, `array`, `postmark`, `resend`, `ses`, `sendmail`, `failover` |
| `MAIL_SCHEME` | No | vuoto | Schema SMTP |
| `MAIL_URL` | Sì | vuoto | DSN SMTP |
| `MAIL_HOST` | No | `127.0.0.1` | Host SMTP |
| `MAIL_PORT` | No | `2525` | Porta SMTP |
| `MAIL_USERNAME` | No | vuoto | Utente SMTP |
| `MAIL_PASSWORD` | Sì | vuoto | Password SMTP |
| `MAIL_EHLO_DOMAIN` | No | host di `APP_URL` | Dominio EHLO |
| `MAIL_FROM_ADDRESS` | No | `hello@example.com` | Mittente |
| `MAIL_FROM_NAME` | No | `Example` (template `${APP_NAME}`) | Nome mittente |
| `MAIL_SENDMAIL_PATH` | No | `/usr/sbin/sendmail -bs -i` | Binario sendmail |
| `MAIL_LOG_CHANNEL` | No | vuoto | Canale per il mailer `log` |
| `POSTMARK_API_KEY` | Sì | vuoto | Chiave Postmark |
| `RESEND_API_KEY` | Sì | vuoto | Chiave Resend |
| `SLACK_BOT_USER_OAUTH_TOKEN` | Sì | vuoto | Token bot Slack |
| `SLACK_BOT_USER_DEFAULT_CHANNEL` | No | vuoto | Canale Slack predefinito |

## Storage S3 e media

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `FILESYSTEM_DISK` | No | `local` | Disco predefinito |
| `AWS_ACCESS_KEY_ID` | Sì | vuoto | Chiave di accesso S3, SES e SQS |
| `AWS_SECRET_ACCESS_KEY` | Sì | vuoto | Segreto S3, SES e SQS |
| `AWS_DEFAULT_REGION` | No | `us-east-1` | Regione |
| `AWS_BUCKET` | No | vuoto | Bucket privato |
| `AWS_URL` | No | vuoto | Override opzionale dell'URL generato dall'SDK. Il bucket resta privato e non richiede ACL pubbliche |
| `AWS_ENDPOINT` | No | vuoto | Endpoint S3 compatibile |
| `AWS_USE_PATH_STYLE_ENDPOINT` | No | `false` | Path style |
| `AWS_MUP_THRESHOLD` | No | `67108864` | Soglia multipart in byte |
| `AWS_MAX_RETRIES` | No | `2` | Tentativi |
| `AWS_CONNECT_TIMEOUT` | No | `5` | Timeout connessione in secondi |
| `AWS_REQUEST_TIMEOUT` | No | `30` | Timeout richiesta in secondi |
| `ENVAI_MEDIA_ENCRYPTION_ENABLED` | No | `false` | Cifratura dei media per generazione |
| `ENVAI_MEDIA_KEY_CONNECTION` | No | `media_keyring` | Connessione Redis del keyring |
| `ENVAI_MEDIA_KEY_PREFIX` | No | `envai:media:key:` | Prefisso chiavi del keyring |
| `ENVAI_MEDIA_LOOKUP_SECRET` | Sì | vuoto | Chiave HMAC per la ricerca dei media |
| `ENVAI_MEDIA_STORAGE_PREFIX` | No | `media/v1/local` | Prefisso di storage |
| `ENVAI_MEDIA_JOURNAL_WRITE_LEASE_SECONDS` | No | `300` | Lease di scrittura del journal |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_LEASE_SECONDS` | No | `120` | Lease di recupero |
| `ENVAI_MEDIA_JOURNAL_PENDING_GRACE_SECONDS` | No | `900` | Grazia per voci pending |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_BATCH` | No | `50` | Batch di recupero |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_OVERLAP_MINUTES` | No | `30` | Sovrapposizione finestra di recupero |
| `ENVAI_IMAGE_UPLOAD_QUOTA_LOCK_SECONDS` | No | `60` | Lock della quota di upload immagini |

## Provider immagini e LLM (control plane)

Una generazione immagine richiede credenziali, binding webhook dove previsto e base URL HTTP/HTTPS valido per ogni provider della catena primaria e di fallback. `APP_URL` è verificato per i provider con callback asincroni. Se la configurazione richiesta manca, risponde `503 provider_configuration_error` prima della prenotazione.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `OPENROUTER_API_KEY` | Sì | vuoto | Chiave OpenRouter, usata dal control plane (catalogo modelli) e dal gateway |
| `OPENROUTER_BASE_URL` | No | `https://openrouter.ai/api/v1` | Base URL OpenRouter |
| `REPLICATE_API_TOKEN` | Sì | vuoto | Token Replicate |
| `REPLICATE_BASE_URL` | No | `https://api.replicate.com/v1` | Base URL Replicate |
| `REPLICATE_WEBHOOK_SECRET` | Sì | vuoto | Segreto webhook Replicate |
| `VERTEX_AI_API_KEY` | Sì | vuoto | Chiave Vertex AI |
| `OPENAI_API_KEY` | Sì | vuoto | Chiave OpenAI |
| `OPENAI_BASE_URL` | No | `https://api.openai.com` | Base URL OpenAI |
| `FAL_API_KEY` | Sì | vuoto | Chiave fal |
| `FAL_BASE_URL` | No | `https://queue.fal.run` | Base URL fal |
| `FAL_WEBHOOK_USER_ID` | No | vuoto | Identificativo utente per la verifica webhook fal |
| `FAL_WEBHOOK_JWKS_CACHE_TTL` | No | `86400` | TTL cache JWKS fal in secondi |
| `FAL_WEBHOOK_TIMESTAMP_TOLERANCE` | No | `300` | Tolleranza timestamp in secondi |
| `FAL_WEBHOOK_VERIFICATION_TIMEOUT` | No | `10` | Timeout verifica in secondi |
| `BLACK_FOREST_LABS_API_KEY` | Sì | vuoto | Chiave Black Forest Labs |
| `BLACK_FOREST_LABS_BASE_URL` | No | `https://api.bfl.ai` | Base URL |
| `BLACK_FOREST_LABS_WEBHOOK_SECRET` | Sì | vuoto | Segreto webhook |
| `RECRAFT_API_KEY` | Sì | vuoto | Chiave Recraft |
| `RECRAFT_BASE_URL` | No | `https://external.api.recraft.ai` | Base URL Recraft |
| `BYTEPLUS_API_KEY` | Sì | vuoto | Chiave BytePlus |
| `BYTEPLUS_BASE_URL` | No | `https://ark.ap-southeast.bytepluses.com/api/v3` | Base URL BytePlus |

## Catalogo modelli, reporting, pulizia e cron (control plane)

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `ENVAI_MODEL_CATALOG_CONNECT_TIMEOUT` | No | `5` | Timeout connessione sync catalogo (s) |
| `ENVAI_MODEL_CATALOG_TIMEOUT` | No | `30` | Timeout richiesta (s) |
| `ENVAI_MODEL_CATALOG_MAX_ATTEMPTS` | No | `3` | Tentativi |
| `ENVAI_MODEL_CATALOG_RETRY_DELAY_MS` | No | `250` | Attesa tra tentativi (ms) |
| `ENVAI_MODEL_CATALOG_MAX_RETRY_AFTER` | No | `30` | Massimo `Retry-After` accettato (s) |
| `ENVAI_MODEL_CATALOG_PAGE_SIZE` | No | `500` | Dimensione pagina |
| `ENVAI_MODEL_CATALOG_MAX_PAGES` | No | `20` | Pagine massime |
| `ENVAI_MODEL_CATALOG_SHRINK_PERCENT` | No | `20` | Calo massimo percentuale del catalogo prima del blocco |
| `ENVAI_MODEL_CATALOG_LOCK_KEY` | No | `envai:model-catalog:openrouter-sync` | Chiave del lock di sync |
| `ENVAI_MODEL_CATALOG_LOCK_SECONDS` | No | `900` | Durata del lock |
| `ENVAI_REPORTING_MAX_DAYS` | No | `90` | Finestra massima dei report |
| `ENVAI_REPORTING_DEFAULT_DAYS` | No | `30` | Finestra predefinita |
| `ENVAI_REPORTING_PER_PAGE` | No | `31` | Righe per pagina predefinite |
| `ENVAI_REPORTING_MAX_PER_PAGE` | No | `90` | Righe per pagina massime |
| `ENVAI_REPORTING_MAX_LOG_PER_PAGE` | No | `100` | Righe massime per pagina dei log |
| `ENVAI_CLEANUP_DEADLINE_SECONDS` | No | `60` | Scadenza della pulizia contenuti |
| `ENVAI_CHAT_EVENT_RETENTION_DAYS` | No | `30` | Retention eventi chat |
| `ENVAI_CHAT_CONTEXT_RETENTION_DAYS` | No | `14` | Retention contesto chat |
| `CHAT_CRON_MAX_DURATION_DAYS` | No | `30` (Compose letterale `30`) | Durata massima di un cron chat |
| `CHAT_CRON_TERMINAL_RETENTION_DAYS` | No | `30` | Retention dei cron terminati |
| `CRON_GATEWAY_URL` | No | `http://gateway:8081` (Compose letterale) | URL del gateway per i cron |
| `ENVAI_CRON_SERVICE_SECRET` | Sì | vuoto | Segreto di servizio condiviso con il gateway per i cron |
| `DENY_LIST_KEY` | No | `envai-auth:denied-jti` | Chiave Redis della denylist `jti`. Deve coincidere tra PHP e Go |

## Allegati chat

Letti da PHP (`config/chat_attachments.php`) e, per le voci indicate, dal gateway Go. In Compose i default sono gli stessi per entrambi.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `CHAT_ATTACHMENTS_ENABLED` | No | `false` | Abilita gli allegati (PHP e Go, solo il valore `true` letterale abilita Go) |
| `CHAT_ATTACHMENTS_DISK` | No | `s3` | Disco di storage |
| `CHAT_ATTACHMENTS_SERVICE_TOKEN` | Sì | vuoto | Token di servizio condiviso PHP e Go |
| `CHAT_ATTACHMENTS_CONTROL_URL` | No | Compose: `http://control-plane` | URL control plane usato dal gateway |
| `CHAT_ATTACHMENTS_MAX_UPLOAD_BYTES` | No | `1000000000` | Dimensione massima upload |
| `CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES` | No | `20971520` | Massimo per file originale (PHP e Go) |
| `CHAT_ATTACHMENTS_MAX_TOTAL_ORIGINAL_BYTES` | No | `25165824` (Go: `24 MiB`, stesso valore in Compose) | Massimo totale per turno (PHP e Go) |
| `CHAT_ATTACHMENTS_MAX_COUNT` | No | `10` | Numero massimo di allegati |
| `CHAT_ATTACHMENTS_MAX_CONTEXT_BYTES` | No | `196608` | Byte massimi derivati nel contesto |
| `CHAT_ATTACHMENTS_MAX_DERIVED_BYTES` | No | `67108864` | Massimo per derivato |
| `CHAT_ATTACHMENTS_DRAFT_RETENTION_HOURS` | No | `24` | Ore di retention delle bozze |
| `CHAT_ATTACHMENTS_RETENTION_DAYS` | No | `14` | Giorni di retention |
| `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED` | No | `false` | Abilita l'upload e la preparazione di PDF digitali protetti (PHP e Go, solo il valore `true` letterale abilita Go). Da impostare in modo omogeneo su control plane, scheduler, queue worker e gateway, con `true` anche per `CHAT_ATTACHMENTS_ENABLED`. Spento di default, non cambia il comportamento esistente. Vedi [Attachments in team chats](../guides/chat-attachments.md) |
| `PII_PROTECTED_FILE_IP` | No | vuoto (protected resta spento) | Solo gateway, configurazione non segreta in `environment` di Compose, non `env_file`. Letterale IP privato o loopback approvato per l'analyzer PII, usato per chiamate file multipart e analisi JSON dello stesso servizio. Dopo un turno con file protetti, lo scope del dizionario PII porta il marker duraturo `pin_required` e i fork lo ereditano: le successive chiamate anonime solo testuali su scope marcati, inclusi i fork, falliscono chiuse senza trasporto pinnato. Vuoto significa protezione spenta. Da mantenere mentre esiste uno scope con marker `pin_required`, un input protetto trattenuto o un fork protetto; spegnere `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED` non autorizza a rimuovere il pin né a rimuovere gli schemi additivi finché i dati sono trattenuti. Vedi [Attachments in team chats](../guides/chat-attachments.md) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_BYTES` | No | `5242880` | Massimo per file protetto, 5 MiB (solo PHP) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_TOTAL_BYTES` | No | `8388608` | Totale protetto per turno, 8 MiB, allineato al limite analyzer PII (solo PHP) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_PAGES` | No | `200` | Pagine massime per PDF protetto (solo PHP) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_EXTRACTED_BYTES` | No | `16777216` | Byte massimi di testo estratto per controllo di eleggibilità (solo PHP) |

## Relay di inferenza client

`ENVAI_CLIENT_INFERENCE_RELAY_ENABLED=true` sul gateway Go abilita l'endpoint ATP v3 e la capability `client_inference_relay`. In Compose la variabile è inoltrata al servizio `gateway` e vale `false` per impostazione predefinita. Il relay è indipendente dal simulatore. Vedi [Client inference relay](../guides/client-inference-relay.md).

## Simulazione client inference Smidja

Disabilitata di default; solo per test locali su TLS o loopback con progetto usa-e-getta e senza token OpenAI reali. `compose.yaml` non dichiara queste variabili su `gateway` o `gateway-dev`, quindi l'`export` sulla shell host non le passa nei container senza dichiarazione o iniezione esplicita.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `SMIDJA_PLAN_SIMULATION_ENABLED` | No | `false` | Abilita `GET /api/v1/atp/v3/chats/{chat_id}/client-inference` e la capability scoped al progetto quando impostata letteralmente a `true` insieme a project ID e digest SHA-256 validi |
| `SMIDJA_PLAN_SIMULATION_PROJECT_ID` | No | `""` | ID canonico del progetto usa-e-getta (`prj_<26-char ULID>`) autorizzato per `smidja_client_inference_simulation` e `client-inference` |
| `SMIDJA_PLAN_SIMULATION_DEVICE_SHA256` | No (digest) | `""` | Digest SHA-256 esadecimali lowercase a 64 caratteri separati da virgola del segreto ASCII base64url (32 byte non paddati) inviato in `X-Envai-Simulator-Device` |

## Billing e crediti

Spento di default. L'attivazione reale non è dichiarata dalla documentazione. Le tariffe sono configurazione versionata, non variabili.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `BILLING_ENABLED` | No | `false` | Abilita il billing (PHP; Go lo abilita solo con `true`, senza distinzione di maiuscole) |
| `BILLING_PAYMENTS_ENABLED` | No | `false` | Abilita i pagamenti Stripe |
| `BILLING_CONTROL_PLANE_URL` | No | Compose: `http://control-plane` (letterale) | URL control plane per il client billing Go |
| `ENVAI_BILLING_SERVICE_SECRET` | Sì | vuoto | Segreto di servizio PHP e Go |
| `STRIPE_SECRET` | Sì | vuoto | Chiave segreta Stripe |
| `STRIPE_WEBHOOK_SECRET` | Sì | vuoto | Segreto webhook Stripe |
| `BILLING_STRIPE_TAX_CODE` | No | vuoto | Codice di classificazione fiscale del prodotto per Stripe Tax |
| `BILLING_CHECKOUT_SUCCESS_URL` | No | vuoto | Redirect checkout riuscito |
| `BILLING_CHECKOUT_CANCEL_URL` | No | vuoto | Redirect checkout annullato |
| `BILLING_SETUP_SUCCESS_URL` | No | vuoto | Redirect setup metodo di pagamento riuscito |
| `BILLING_SETUP_CANCEL_URL` | No | vuoto | Redirect setup annullato |

## Wiki gestita (control plane e gateway)

Attiva con `WIKI_ENABLED=true`. Con la wiki attiva il gateway rifiuta l'avvio se mancano URL, token con scope, modelli di ruolo o `OPENROUTER_API_KEY`. Dettagli in [Configuration](configuration.md).

Lo staging dei soli originali si attiva con `WIKI_ORIGINAL_SOURCES_ENABLED=true` ed è indipendente da `WIKI_ENABLED`: non avvia il worker Wiki Go, il fake filesystem, provider esterni o il catalogo modelli, e non richiede nuovi token o credenziali.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `WIKI_ENABLED` | No | `false` | Abilita la wiki (PHP e Go, `true` letterale) |
| `WIKI_ORIGINAL_SOURCES_ENABLED` | No | `false` (Compose: `control-plane` e `gateway`) | Abilita lo staging dei soli originali Wiki (`processing=original`) con `WIKI_ENABLED=false`. Non avvia worker Wiki, fake filesystem, provider esterni o catalogo modelli, e non cambia `WIKI_ENABLED`. Il gateway annuncia `wiki_original_sources` solo sul contratto 3, con `WIKI_ENABLED=true` oppure con questa variabile a `true` (letterale minuscolo, unico valore accettato dal gateway). Gli originali restano nel disco privato `WIKI_SOURCE_DISK` (default `s3`), mantengono il controllo su progetto e workspace e non creano conversioni, code, indicizzazione o chiamate a provider, quindi lo staging non spende nulla |
| `WIKI_SOURCE_DISK` | No | `s3` | Disco degli originali caricati |
| `WIKI_WAITING_CAPACITY` | No | `20` | Operazioni in attesa per workspace |
| `WIKI_INBOX_BATCH_SIZE` | No | `25` | Solo metadato di compatibilità, ignorato dal raggruppamento singolo |
| `WIKI_OUTBOX_BATCH_SIZE` | No | `10` | Batch outbox |
| `WIKI_TECHNICAL_ATTEMPTS` | No | `3` | Tentativi tecnici per operazione |
| `WIKI_LEASE_SECONDS` | No | `90` | Lease lato PHP |
| `WIKI_SERVICE_TOKEN` | Sì | vuoto | Token di servizio PHP e Go |
| `WIKI_CONTROL_PLANE_URL` | No | Compose: `http://control-plane` | URL control plane per il gateway |
| `WIKI_FFS_API_URL` | No | valore di `FAKESYSTEM_API_URL` | URL fake filesystem lato PHP |
| `WIKI_FFS_SERVICE_TOKEN` | Sì | vuoto | Token fake filesystem lato PHP |
| `WIKI_FFS_TIMEOUT` | No | `20` | Timeout fake filesystem PHP (s) |
| `FAKESYSTEM_MANAGED_TOKEN` | Sì | vuoto | Token di retrieval gestito, solo gateway |
| `FAKESYSTEM_OUTBOX_TOKEN` | Sì | vuoto | Token outbox, solo gateway |
| `WIKI_SUPERVISOR_MODEL` | No | vuoto | Modello del leader (obbligatorio con wiki attiva, salvo fallback legacy) |
| `WIKI_SUBAGENT_MODEL` | No | vuoto | Modello del figlio `outbox` e fallback degli slot proposer |
| `WIKI_FALLBACK_SUBAGENT_MODEL` | No | vuoto | Modello di riserva per i tentativi gestiti |
| `WIKI_MAINTENANCE_MODEL` | No | vuoto | Legacy ma ancora letto: fallback per supervisor e subagent se vuoti |
| `WIKI_INBOX_PROPOSER_1_MODEL` | No | Compose letterale `openai/gpt-6-luna` | Slot proposer 1, non sovrascrivibile da `.env` |
| `WIKI_INBOX_PROPOSER_2_MODEL` | No | Compose letterale `openai/gpt-6-luna` | Slot proposer 2, non sovrascrivibile da `.env` |
| `WIKI_INBOX_PROPOSER_3_MODEL` | No | Compose letterale `openai/gpt-6-luna` | Slot proposer 3, non sovrascrivibile da `.env` |
| `WIKI_DECISIONS_MODEL` | No | `openai/gpt-6-luna-decisions` | Modello del classificatore Decisions |
| `OPENROUTER_DECISIONS_URL` | No | `https://openrouter.ai/api/alpha/decisions` | Endpoint Decisions |
| `OPENROUTER_ACCOUNT_ID` | No | `default` | Identificativo account provider per l'accounting |
| `WIKI_DECISIONS_MAX_INPUT_BYTES` | No | `8388608` | Input massimo del classificatore |
| `WIKI_QUERY_THRESHOLD` | No | `0.5` | Soglia di rilevanza `[0, 1]` |
| `WIKI_SUMMARY_MODEL` | No | `scaledown/summarize` | Modello fisso dei riassunti. Qualsiasi altro valore fallisce |
| `WIKI_SUMMARY_PROMPT_VERSION` | No | `wiki-summary-v2` | Versione prompt (1..64 caratteri) |
| `WIKI_SUMMARY_MAX_INPUT_BYTES` | No | `4194304` | Input massimo dei riassunti (max 64 MiB) |
| `WIKI_OPERATION_LEASE` | No | `90s` (template) | Durata lease operazione, minimo 6 secondi |
| `WIKI_POLL_INTERVAL` | No | `1s` (template) | Intervallo di polling |
| `WIKI_FILE_MAX_ATTEMPTS` | No | `3` | Tentativi per file gestito (1..10) |
| `WIKI_CIRCUIT_FAILURES` | No | `3` | Fallimenti prima del cooldown (1..10) |
| `WIKI_FILE_TIMEOUT` | No | `3m` | Timeout per file (massimo 1 ora) |
| `WIKI_RETRY_BACKOFF` | No | `1s` | Backoff base tra retry (massimo 1 ora) |
| `WIKI_FALLBACK_COOLDOWN` | No | `30s` | Cooldown dopo fallback o circuito (massimo 1 ora) |
| `EXECUTION_USAGE_REDIS_PREFIX` | No | Compose letterale `envai:local:execution-usage` | Prefisso Redis dello spool di usage |

## Conversione documenti e audio per la wiki

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `MISTRAL_API_KEY` | Sì | vuoto | Chiave Mistral OCR |
| `WIKI_MISTRAL_ACCOUNT_ID` | No | vuoto | Etichetta interna di attribuzione dell'account per usage e accounting. Non viene passata a Mistral. L'OCR richiede sia la chiave sia questo valore |
| `WIKI_MISTRAL_MAX_DOCUMENT_BYTES` | No | `50000000` | Documento massimo |
| `ELEVENLABS_API_KEY` | Sì | vuoto | Chiave ElevenLabs |
| `WIKI_ELEVENLABS_ACCOUNT_ID` | No | vuoto | Account ElevenLabs |
| `WIKI_ELEVENLABS_WEBHOOK_ID` | No | vuoto | ID webhook |
| `WIKI_ELEVENLABS_WEBHOOK_SECRET` | Sì | vuoto | Segreto webhook |
| `WIKI_ELEVENLABS_MAX_AUDIO_BYTES` | No | `3000000000` | Audio massimo in byte |
| `WIKI_ELEVENLABS_MAX_AUDIO_SECONDS` | No | `36000` | Audio massimo in secondi |
| `WIKI_ELEVENLABS_ENABLE_LOGGING` | No | `true` | Logging lato provider |
| `WIKI_CALLBACK_MAX_BYTES` | No | `8388608` | Dimensione massima dei callback |
| `WIKI_FFS_DOCUMENT_MAX_BYTES` | No | `67108864` | Documento massimo verso il fake filesystem |
| `WIKI_FFMPEG_BINARY` | No | `ffmpeg` | Binario ffmpeg |
| `WIKI_FFPROBE_BINARY` | No | `ffprobe` | Binario ffprobe |
| `WIKI_PDFINFO_BINARY` | No | `pdfinfo` | Binario pdfinfo |
| `WIKI_QPDF_BINARY` | No | `qpdf` | Binario qpdf |

## Execution plane (Go)

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `GATEWAY_ADDR` | No | `:8081` | Indirizzo di ascolto (Compose letterale `:8081`) |
| `DATABASE_URL` | Sì | `postgres://localhost:6432/postgres?sslmode=disable` | DSN tramite PgBouncer con ruolo ristretto. In Compose è letterale |
| `REDIS_URL` | Sì | vuoto | URL Redis, ha precedenza su `REDIS_ADDR` |
| `REDIS_ADDR` | No | `localhost:6379` | Indirizzo Redis se `REDIS_URL` è vuoto |
| `JWKS_URL` | No | `http://control-plane/.well-known/jwks.json` | Endpoint JWKS per verificare le chiavi progetto |
| `JWKS_REFRESH_COOLDOWN` | No | `10s` | Blocco dei refetch per `kid` sconosciuto (0 disabilita) |
| `DENY_CACHE_MAX_ENTRIES` | No | `10000` | Capacità cache verdetti di revoca |
| `COMPLETION_BODY_LIMIT` | No | `1048576` | Byte massimi del body POST |
| `CRON_CONTROL_PLANE_URL` | No | Compose: `http://control-plane` (letterale) | URL control plane usato dal client cron del gateway |
| `SUBAGENT_DEPTH` | No | `1` | Profondità massima dei subagent |
| `EXECUTION_SIGNING_KEK` | Sì | vuoto | KEK per la firma dei client tool (PHP e Go, stesso valore) |
| `CHAT_COMPACTION_THRESHOLD` | No | `0.65` (fallback Go) | Frazione `(0, 1]` della finestra che fa scattare la compattazione. Il fallback Compose è `${CHAT_COMPACTION_THRESHOLD:-0.65}`: esportare un valore valido nell'ambiente della shell o del deployment e ricreare il gateway (`make gateway`) |
| `CHAT_IDLE_EVICT` | No | `24h` | Inattività prima dell'espulsione di una chat dalla memoria |
| `CHAT_TRACE_QUEUE` | No | `4096` | Capacità coda trace (valori `> 0`) |
| `CHAT_TRACE_FLUSH_INTERVAL` | No | `250ms` | Intervallo di flush trace |
| `CHAT_TRACE_BATCH` | No | `64` | Batch di scrittura trace |
| `CHAT_TRACE_WRITE_TIMEOUT` | No | `5s` | Timeout di scrittura trace |
| `FAKESYSTEM_API_URL` | No | vuoto | URL API fake filesystem (anche PHP) |
| `FAKESYSTEM_HTTP_TIMEOUT` | No | `30` lato PHP, `30s` lato Go | Timeout HTTP del fake filesystem |
| `FAKESYSTEM_MAX_CONTENT_BYTES` | No | `1048576` | Contenuto massimo di un file |
| `FAKESYSTEM_MAX_LINES` | No | `1000` | Righe massime |
| `FAKESYSTEM_MAX_MEMORY_CHARS` | No | `12000` | Cap di `MEMORY.md` |
| `FAKESYSTEM_MAX_ENTRIES` | No | `500` | Voci massime per listing |
| `FAKESYSTEM_MAX_BINARY_BYTES` | No | `10485760` | Binario massimo |
| `SPRITES_TOKEN` | Sì | vuoto | Token Fly.io Sprites |
| `SPRITES_API_URL` | No | `https://api.sprites.dev` | API Sprites |
| `SPRITE_ORG` | No | `personal` | Organizzazione Sprites |
| `SPRITES_HTTP_TIMEOUT` | No | `120s` | Timeout richieste Sprites |
| `SPRITE_CPU_USD_PER_HOUR` | No | `0.0385` | Tariffa CPU oraria nel costo del completamento |
| `SPRITE_RAM_USD_PER_GB_HOUR` | No | `0.021875` | Tariffa RAM oraria per GB |
| `TOOL_CALL_USD` | No | `0.001` | Costo fisso per invocazione di tool |
| `EXA_API_KEY` | Sì | vuoto | Chiave Exa per `websearch` e `webfetch` |
| `EXA_API_TOKEN` | Sì | vuoto | Alias di `EXA_API_KEY`. Senza nessuno dei due i tool rispondono `exa_not_configured` |

`OPENROUTER_API_KEY`, `OPENROUTER_BASE_URL`, `OPENROUTER_ACCOUNT_ID` e `OPENROUTER_DECISIONS_URL` sono documentate nelle sezioni provider e wiki. Il gateway legge anche le variabili billing, cron, allegati e wiki già elencate. Il gateway non legge `EXECUTION_USAGE_SPOOL_DIR` (vedi [Appendice obsolete](#appendice-variabili-obsolete-o-rimosse)).

## Compose, Makefile e porte

Interpolazione di `compose.yaml`, `Makefile` e `.env.example`. Le porte con prefisso `FORWARD_` sono porte pubblicate sull'host.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `APP_PORT` | No | `80` | Porta host del control plane |
| `GATEWAY_PORT` | No | `8081` | Porta host del gateway |
| `EDGE_PORT` | No | `8111` | Porta host dell'edge Caddy |
| `FORWARD_REVERB_PORT` | No | `8082` | Porta host di Reverb |
| `REVERB_PORT` | No | `8080` | Porta interna di Reverb |
| `FORWARD_DB_PORT` | No | `5432` | Porta host PostgreSQL |
| `FORWARD_PGBOUNCER_PORT` | No | `6432` | Porta host PgBouncer |
| `FORWARD_REDIS_PORT` | No | `6379` | Porta host Redis |
| `FORWARD_MAILPIT_PORT` | No | `1025` | Porta SMTP Mailpit |
| `FORWARD_MAILPIT_DASHBOARD_PORT` | No | `8025` | Dashboard Mailpit |
| `VITE_PORT` | No | `5173` | Porta Vite |
| `WWWUSER` | No | `1000` (Makefile: UID corrente) | UID dei container applicativi |
| `WWWGROUP` | No | `1000` (Makefile: GID corrente) | GID dei container |
| `SAIL_XDEBUG_MODE` | No | `off` | Modalità Xdebug |
| `SAIL_XDEBUG_CONFIG` | No | `client_host=host.docker.internal` | Configurazione Xdebug |
| `PWD` | No | directory corrente | Usata per `IGNITION_LOCAL_SITES_PATH` |
| `COMPOSE` | No | `docker compose` | Comando Compose del Makefile. Con Podman: `podman compose` |
| `DC` | No | `docker compose exec` | Comando exec del Makefile. Con Podman: `podman compose exec`. Per i test Pest aggiungere `-e DB_DATABASE=testing` |
| `COMPOSE_FILE` | No | `compose.yaml` | File Compose del Makefile |
| `CONSOLE_USERNS_MODE` | No | `private` (`keep-id` con Podman) | User namespace del tooling console |
| `CONSOLE_WORKSPACE` | No | `apps/console/.container-work-<uid>` | Workspace del tooling console |
| `CONSOLE_NODE_MODULES` | No | `apps/console/node_modules` | Mount di `node_modules` |
| `FIXTURES` | No | `./scenario-fixtures.json` | Fixture dello scenario nel Makefile |

## Variabili native dei container

Valori impostati nel blocco `environment` di `compose.yaml` e `compose.scenario.yaml` e letti dal software dentro il container (PostgreSQL, PgBouncer, toolchain). Sono letterali o derivati da variabili già catalogate sopra, non nuovi requisiti di `.env`. Sono distinte dagli override di `.env` che Laravel e il gateway leggono.

| Variabile | Segreta | Valore in Compose | Descrizione |
| --- | --- | --- | --- |
| `POSTGRES_DB` | No | da `DB_DATABASE` (scenario: letterale `scenario`) | Database creato dall'immagine PostgreSQL |
| `POSTGRES_USER` | No | da `DB_USERNAME` (scenario: letterale `scenario_owner`) | Ruolo proprietario |
| `POSTGRES_PASSWORD` | Sì | da `DB_PASSWORD` (default di sviluppo `secret`) | Password del ruolo. In scenario si usa `POSTGRES_PASSWORD_FILE` |
| `PGPASSWORD` | Sì | da `DB_PASSWORD` | Password per `pg_isready` e client nel container PostgreSQL |
| `PGDATA` | No | scenario: letterale `/var/lib/postgresql/data` | Directory dati PostgreSQL |
| `DB_NAME` | No | da `DB_DATABASE` | Database di destinazione di PgBouncer |
| `DB_USER` | No | da `DB_USERNAME` | Utente di PgBouncer verso PostgreSQL |
| `ADMIN_USERS` | No | da `DB_USERNAME` | Utenti admin della console PgBouncer |
| `LISTEN_ADDR` | No | letterale `0.0.0.0` | Indirizzo di ascolto PgBouncer |
| `LISTEN_PORT` | No | letterale `6432` | Porta di ascolto PgBouncer |
| `AUTH_TYPE` | No | letterale `scram-sha-256` | Autenticazione PgBouncer |
| `POOL_MODE` | No | letterale `transaction` | Modalità pool PgBouncer |
| `MAX_CLIENT_CONN` | No | letterale `200` | Connessioni client massime PgBouncer |
| `DEFAULT_POOL_SIZE` | No | letterale `25` | Dimensione pool PgBouncer |
| `LARAVEL_SAIL` | No | letterale `1` | Marcatore dei container di sviluppo Laravel |
| `XDEBUG_MODE` | No | da `SAIL_XDEBUG_MODE` | Modalità Xdebug nel container applicativo |
| `XDEBUG_CONFIG` | No | da `SAIL_XDEBUG_CONFIG` | Configurazione Xdebug nel container applicativo |
| `IGNITION_LOCAL_SITES_PATH` | No | `${PWD}/apps/control-plane` | Percorso di sviluppo passato da Compose a Ignition; non richiesto in produzione |
| `GOCACHE` | No | letterale `/gocache` | Cache di build Go nel tooling |
| `GOMODCACHE` | No | letterale `/gomodcache` | Cache dei moduli Go nel tooling |
| `BUN_INSTALL_CACHE_DIR` | No | letterale `/bun-cache` | Cache Bun nel tooling console |
| `NEXT_TELEMETRY_DISABLED` | No | letterale `1` | Disattiva la telemetria Next.js nel tooling console |
| `PLAYWRIGHT_BROWSERS_PATH` | No | letterale `/ms-playwright` | Percorso dei browser Playwright nel tooling console |

## Build, edge e resendbox

Gli argomenti di build non sono variabili d'ambiente a runtime.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `VERSION` | No | `dev` | Argomento di build delle immagini |
| `REVISION` | No | `local` | Argomento di build (revisione VCS) |
| `NODE_IMAGE` | No | immagine `node:24` fissata per digest | Argomento di build di `Dockerfile.console` |
| `BUN_VERSION` | No | `1.4.3` | Versione Bun nella build console |
| `NEXT_PUBLIC_IMAGE_NOTIFICATIONS_ENABLED` | No | `false` (`Dockerfile.console` stage `console-build` e `Compose: false`) | Argomento di build non segreto per `console-build`; mantenere `false` su HTTP locale. L'attivazione (`true`) richiede rebuild della console e migrazioni prima di servire, oltre alla verifica operativa che il path fisso HTTPS pubblico same-origin `/api/v1/atp/v3/image-generations/notifications` risponda `204` dal worker attraverso l'edge (senza chiamate esterne ai provider) |
| `NODE_VERSION` | No | `24` | Argomento di build solo sviluppo di `apps/control-plane/docker/8.5/Dockerfile` |
| `MYSQL_CLIENT` | No | `mysql-client` | Argomento di build solo sviluppo, pacchetto client database della stessa immagine |
| `POSTGRES_VERSION` | No | `18` | Argomento di build solo sviluppo, versione del client PostgreSQL |
| `PHP_APT_VERSION` | No | `8.5.12-1+ubuntu24.04.1+deb.sury.org+1` | Argomento di build solo sviluppo, versione del pacchetto PHP |
| `PHP_REDIS_APT_VERSION` | No | `6.3.0-2+ubuntu24.04.1+deb.sury.org+1` | Argomento di build solo sviluppo, versione dell'estensione PHP Redis |
| `EDGE_ADDRESS` | No | Compose: `:80` | Indirizzo di ascolto Caddy |
| `CONSOLE_UPSTREAM` | No | Compose: `console:8080` | Upstream console |
| `CONTROL_UPSTREAM` | No | Compose: `control-plane:80` | Upstream control plane |
| `EXECUTION_UPSTREAM` | No | Compose: `gateway:8081` | Upstream gateway |
| `RESENDBOX_ADMIN_PASSWORD_HASH` | Sì | nessuno | Hash della password admin di `infra/resendbox/Caddyfile.vpn`. Mai la password in chiaro |

## Scenario e harness di test

Gruppo di sviluppo e test, separato dalla produzione. `compose.scenario.yaml` e `compose.resendbox.yaml` impostano valori letterali locali (driver `array` o `sync`, mailer SMTP verso resendbox) che non vanno copiati in produzione.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `SCENARIO_TESTING_ENABLED` | No | `false` | Abilita i controlli scenario nel control plane |
| `SCENARIO_FIXTURES_PATH` | No | `/scenario/fixtures.json` | Percorso fixture nel container |
| `SCENARIO_ADMIN_TOKEN` | Sì | vuoto | Token del controller scenario del gateway di scenario |
| `SCENARIO_ADMIN_TOKEN_FILE` | Sì | `/scenario/controller-token` | Percorso file del token (control plane e scenario-gateway) |
| `SCENARIO_ADMIN_ADDR` | No | `127.0.0.1:8082` (Compose scenario: `:8082`) | Listener del controller |
| `DATABASE_URL_FILE` | Sì | nessuno | Solo scenario-gateway: percorso file del DSN. Esclusivo con `DATABASE_URL` |
| `EXECUTION_SIGNING_KEK_FILE` | Sì | nessuno | Solo scenario-gateway: percorso file della KEK |
| `REDIS_URL_FILE` | Sì | nessuno | Solo scenario-gateway: percorso file dell'URL Redis |
| `POSTGRES_PASSWORD_FILE` | Sì | `/scenario/database-password` | Solo container PostgreSQL di scenario (vedi anche [Variabili native dei container](#variabili-native-dei-container)) |
| `GATEWAY_ADDR` (scenario) | No | `127.0.0.1:8081` | Listener API del gateway di scenario |
| `H` | No | nessuno, obbligatoria | Cartella privata dell'harness (deve contenere `php-tests.lock`). Richiesta da `scripts/verification/test-go-pg.sh` e `scripts/wiki-integration/run.sh`. Solo test |
| `GWDEV` | No | nessuno in `test-go-pg.sh` (obbligatoria), `gateway-dev` in `wiki-integration/run.sh` | Servizio Compose con la toolchain Go. Solo test |
| `CP_SERVICE` | No | `control-plane` | Servizio Compose del control plane per `test-go-pg.sh`. Solo test |
| `GO_PG_COVERAGE_DIR` | No | `$H/coverage` | Cartella del profilo coverage di `test-go-pg.sh` |
| `GO_PG_EVIDENCE_DIR` | No | `$H/logs` | Cartella dei log di evidenza di `test-go-pg.sh` |
| `GO_PG_PACKAGES` | No | `./internal/vfsguard/ ./internal/wiki/ ./internal/usage/ ./internal/completions/ ./internal/chat/ ./internal/orchestrator/ ./internal/chatcontext/ ./internal/auth/` | Pacchetti Go separati da spazi per `test-go-pg.sh` |
| `FFS_REPO` | No | nessuno, obbligatoria | Checkout in sola lettura del repository fake filesystem per `wiki-integration/run.sh` (richiede `go.mod`, `cmd/api`, `cmd/migrate`). Solo test |
| `WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE` | Sì | `$H/secrets/postgres_password` | Harness smoke wiki: file con la password admin DB |
| `TEST_DATABASE_RUNTIME_PASSWORD_FILE` | Sì | `$H/secrets/runtime_postgres_password` | Harness test Go: file con la password del ruolo runtime |
| `ENV101_BILLING_CROSSPLANE` | No | nessuno, deve valere `1` | Abilita il seeder e il test cross-plane billing (solo locale). `scripts/billing-integration/run.sh` lo esporta ai processi figli |
| `ENV101_BILLING_HARNESS_DIR` | No | nessuno, obbligatoria | Cartella privata dell'harness billing, sotto `~/.cache/envai-env101-*`, con sottocartella `evidence`. Solo test |
| `ENV101_BILLING_COMPOSE` | No | nessuno, obbligatoria | Comando Compose diretto (`docker compose` o `podman compose`, senza `--env-file`). Solo test |
| `ENV101_BILLING_FIXTURE_STATE` | No | derivata dallo script (`state.json` nella cartella di evidenza della run) | Percorso stato fixture del seeder billing. Non va impostata a mano |
| `ENV101_BILLING_COVERPROFILE` | No | derivata dallo script (`app.coverprofile` nella cartella di evidenza della run) | Profilo coverage del test Go cross-plane. Non va impostata a mano |
| `ENV101_BILLING_CONTROL_PLANE_URL` | No | derivata dallo script (servizio PHP e porta effimera) | URL control plane del test Go cross-plane. Non va impostata a mano |
| `APP_CONFIG_CACHE` | No | nessuno | Percorso cache config del seeder billing di test |
| `WIKI_SMOKE_DISPOSABLE_DATABASES` | No | nessuno | Deve essere `1` per `make wiki-smoke` e per il seeder `WikiSmokeSeeder` |
| `WIKI_SMOKE_STATE` | No | nessuno | Percorso stato dello smoke wiki |
| `WIKI_SMOKE_FIXTURES` | No | nessuno | Fixture dello smoke wiki |
| `WIKI_SMOKE_CP_URL` | No | nessuno | URL control plane dello smoke |
| `WIKI_SMOKE_FFS_URL` | No | nessuno | URL fake filesystem dello smoke |
| `WIKI_SMOKE_APP_PATH` | No | nessuno | Percorso applicazione per le fixture |
| `WIKI_SMOKE_COMPOSE` | No | valore di `COMPOSE`, altrimenti `podman compose` se Podman è disponibile, altrimenti `docker compose` | Comando Compose dello smoke |
| `WIKI_SMOKE_DB_ADMIN_USER` | No | nessuno, obbligatoria | Utente admin DB dello smoke (mai `root`) |
| `WIKI_SMOKE_PGSQL_SERVICE` | No | `pgsql` | Servizio PostgreSQL dello smoke |
| `WIKI_SMOKE_EVIDENCE_DIR` | No | `$H/logs` | Cartella delle evidenze |
| `TEST_DATABASE_URL` | Sì | nessuno | DSN del database di test Go (`make test-go-pg`, richiede database pre-migrato) |
| `TEST_DATABASE_RUNTIME_URL` | Sì | nessuno | DSN del ruolo runtime nei test |
| `TEST_DATABASE_RUNTIME_ADMIN_URL` | Sì | nessuno | DSN admin per i test del ruolo runtime |
| `TEST_REDIS_ADDR` | No | nessuno | Redis per i test Go |
| `ENVAI_PGBOUNCER_TEST` | No | nessuno | Abilita i test PgBouncer |
| `ENVAI_VFS_TEST` | No | nessuno | Abilita i test live del fake filesystem |
| `ENVAI_SPRITES_TEST` | No | nessuno | Abilita il test live Sprites (a pagamento, solo con opt-in) |
| `ENVAITEST_SNAPSHOT_DIR` | No | nessuno | Cartella snapshot dei test del journal |
| `ENVAITEST_SPOOL_ADDR` | No | nessuno | Redis dei test dello spool |
| `ENVAITEST_SPOOL_ID` | No | nessuno | Identificativo dello spool di test |
| `ENVAITEST_SPOOL_PREFIX` | No | nessuno | Prefisso dello spool di test |
| `ENVAI_MEDIA_KEY_TEST_REDIS_HOST` | No | nessuno | Host Redis dei test del keyring media |
| `ENVAI_MEDIA_KEY_TEST_REDIS_PORT` | No | nessuno | Porta Redis dei test |
| `ENVAI_MEDIA_KEY_TEST_REDIS_DB` | No | nessuno | Database Redis dei test |
| `ENVAI_MEDIA_KEY_TEST_REDIS_PASSWORD` | Sì | nessuno | Password Redis dei test |
| `SCENARIO_TEST_ADDRESS` | No | nessuno | Indirizzo usato dal test del gateway di scenario |
| `ATP_EVENTS_SCHEMA` | No | nessuno | Percorso dello schema eventi nel test ATP |
| `ENVAI_TEST_PROJECT_ID` | No | nessuno | Fixture del test di integrazione PgBouncer: progetto |
| `ENVAI_TEST_OTHER_PROJECT_ID` | No | nessuno | Fixture PgBouncer: secondo progetto |
| `ENVAI_TEST_TEAM_ID` | No | nessuno | Fixture PgBouncer: team |
| `ENVAI_TEST_WORKSPACE_ID` | No | nessuno | Fixture PgBouncer: workspace |
| `ENVAI_TEST_CHAT_ID` | No | nessuno | Fixture PgBouncer: chat |
| `ENVAI_TEST_KEY_ID` | No | nessuno | Fixture PgBouncer: chiave progetto |
| `ENVAI_TEST_KEY_TOKEN_HASH` | No | nessuno | Fixture PgBouncer: hash del token della chiave |
| `ENVAI_TEST_MEMBER_NAME` | No | nessuno | Fixture PgBouncer: nome del membro |
| `ENVAI_TEST_ORCHESTRATOR_NAME` | No | nessuno | Fixture PgBouncer: nome dell'orchestratore |
| `DEBUG_UI_GATEWAY_URL` | No | nessuno | Gateway usato dal test di integrazione della debug UI |
| `DEBUG_UI_SCENARIO` | No | nessuno | Scenario (`known-zero`, `cancel`) |
| `HOST` | No | `127.0.0.1` | Host del server debug UI |
| `PORT` | No | `3333` (debug UI), `4173` (e2e console) | Porta del server debug UI o del server statico e2e della console |
| `EDGE_URL` | No | `http://localhost:8111` | Edge usato dalla debug UI |
| `NODE_V8_COVERAGE` | No | nessuno | Cartella coverage V8 per il report della debug UI |

Il test di integrazione edge (`infra/edge/edge-integration-test.sh`) e il test resendbox usano solo variabili interne di script (sentinelle, immagini, suffissi, `NET`, `TMPDIR`, `CONTAINER_RUNTIME`, `CONSOLE_IMAGE`, `EDGE_SWARM`, `SWARM_PORT` e simili). Sono parametri del test, non configurazione prodotto, e non sono elencate una per una. Anche `PATH` e `LOG` (quest'ultimo solo in un asset JavaScript vendorizzato di Filament) non sono configurazione. I fake key presenti nelle fixture sono chiavi locali di test, mai valori di produzione, e non sono configurazione di prodotto. Le variabili di questa sezione servono solo ai test e non vanno impostate in produzione.

## Laboratorio subagent (solo sviluppo)

Eseguibile `cmd/subagent-lab`, non fa parte del gateway di produzione. I test live a pagamento richiedono opt-in esplicito e un budget.

| Variabile | Segreta | Default | Descrizione |
| --- | --- | --- | --- |
| `LAB_BIND_ADDR` | No | `127.0.0.1:8090` | Indirizzo di ascolto |
| `LAB_DATABASE_PATH` | No | `tmp/subagent-lab.sqlite` | Database SQLite locale |
| `OPENROUTER_MODEL` | No | `deepseek/deepseek-v4-flash-0731` | Modello del laboratorio |
| `LAB_TEMPERATURE` | No | `0` (intervallo `[0, 2]`) | Temperatura |
| `LAB_MAX_OUTPUT_TOKENS` | No | `1024` | Tetto token per completamento (non è un `MAX_TOKENS` di agente) |
| `LAB_MAX_PROVIDER_CONCURRENCY` | No | `4` | Concorrenza provider |
| `LAB_MAX_BACKGROUND_TASKS` | No | `8` | Task in background |
| `LAB_MAX_QUEUED_BACKGROUND_TASKS` | No | `16` | Coda dei task |
| `LAB_MAX_PENDING_EVENTS_PER_SESSION` | No | `64` | Eventi pendenti per sessione |
| `LAB_MAX_DELEGATIONS_PER_TURN` | No | `5` | Deleghe per turno |
| `LAB_PARENT_TIMEOUT` | No | `2m` | Timeout del parent |
| `LAB_CHILD_TIMEOUT` | No | `3m` | Timeout del figlio |
| `LAB_PROVIDER_TIMEOUT` | No | `90s` | Timeout provider |
| `LAB_LIVE_MAX_REQUESTS` | No | `40` | Tetto richieste dei test live a pagamento (richiede opt-in e budget) |
| `LAB_LIVE_MAX_COST_USD` | No | `0.05` | Tetto di spesa dei test live |
| `OPENROUTER_API_KEY` (lab) | Sì | vuoto | Obbligatoria per il laboratorio e per i test live |
| `LAB_PROVIDER_ORDER` | No | vuoto | Elenco ordinato dei provider |
| `LAB_PROVIDER_ALLOW_FALLBACKS` | No | `true` | Consente i fallback provider |

## Segreti CI (GitHub Actions)

Segreti del repository letti da `docker-publish.yml`, `release.yml` e `trigger-build.yml`. Vivono nelle impostazioni GitHub, non in `.env` dell'applicazione né nel browser. Non vanno mai committati.

| Segreto | Workflow | Uso |
| --- | --- | --- |
| `RELEASE_TOKEN` | `release.yml`, `trigger-build.yml` | Pubblicazione della release e push del commit di trigger. Se manca il workflow fallisce e non ripiega su `GITHUB_TOKEN` |
| `SWARM_REPOSITORY_DISPATCH_TOKEN` | `docker-publish.yml` (job `dispatch`) | Dispatch verso il repository Swarm dopo la promozione |
| `KCHAT_WEBHOOK_URL` | `docker-publish.yml` (job `notify`) | Webhook di notifica dell'esito |
| `GITHUB_TOKEN` | `docker-publish.yml` | Token automatico di GitHub: login al registry, credenziali Trivy e `GH_TOKEN` (`github.token`) |

Variabili standard e calcolate dei workflow (`GITHUB_*`, `RUNNER_*`, `CI`, `GOFLAGS`, `COMPOSER_*`, `NODE_*` e valori intermedi dei job come `VERSION`, `IMAGE`, `DIGEST`, `RELEASE_TAG`) non sono manopole utente e non vengono catalogate.

## Fonti

Per verificare un default o trovare dove una variabile è letta:

- Control plane: [config](../../apps/control-plane/config) (18 file di configurazione), [entrypoint](../../apps/control-plane/docker/production/docker-entrypoint.sh) e [Dockerfile di sviluppo](../../apps/control-plane/docker/8.5/Dockerfile).
- Execution plane Go: [cmd](../../apps/execution-plane/cmd) (`gateway`, `scenario-gateway`, `subagent-lab`, `subagent-lab-load`) e [internal](../../apps/execution-plane/internal) (25 pacchetti, tra cui `gateway`, `chat`, `chatcontext`, `billing`, `wiki`, `fakesystem`, `sprites`, `usage`, `trace`, `lab`).
- Compose: [compose.yaml](../../compose.yaml), [compose.scenario.yaml](../../compose.scenario.yaml) e [compose.resendbox.yaml](../../compose.resendbox.yaml).
- Build e tooling: [Makefile](../../Makefile), i `Dockerfile.*` nella root, [infra](../../infra) (edge e resendbox), [scripts](../../scripts) e [workflow](../../.github/workflows).
- Template: [.env.example](../../.env.example).

## Appendice: variabili obsolete o rimosse

Non attive, non da impostare. Compaiono solo per riconoscere residui in vecchi ambienti o voci presenti solo in sorgenti commentati.

| Variabile | Stato |
| --- | --- |
| `WIKI_MISTRAL_LIMITS_VERIFIED` | Rimossa. Non è mai un default né un interruttore attivo |
| `WIKI_ELEVENLABS_LIMITS_VERIFIED` | Rimossa. Come sopra |
| `WIKI_SUMMARY_MAX_DESCRIPTION_CHARS` | Obsoleta, non letta dal codice |
| `EXECUTION_USAGE_SPOOL_DIR` | Obsoleta: lo spool usa Redis con `EXECUTION_USAGE_REDIS_PREFIX` |
| `DIRECT_DATABASE_URL` | Dichiarata nel servizio gateway di `compose.yaml` ma non letta da alcun codice |
| `DB_ENCRYPT` | Riga commentata in `config/database.php`. Non viene letta, non è configurazione di runtime |
| `DB_TRUST_SERVER_CERTIFICATE` | Riga commentata in `config/database.php`. Non viene letta |
| `POSTMARK_MESSAGE_STREAM_ID` | Riga commentata in `config/mail.php`. Non viene letta |

The compaction window is resolved per turn from the selected model in `models.context_length`. `CHAT_CONTEXT_WINDOW_TOKENS` is no longer read. If the catalog window is missing, invalid, or unavailable, an enabled-compaction turn fails explicitly with `model_context_window_unavailable` before calling the provider.
