# Catalogo delle variabili d'ambiente

Guida alla configurazione di Envai Teams. [.env.example](../../.env.example) contiene soltanto i valori da fornire per la propria installazione: non va popolato con tutte le opzioni di questa pagina. I valori avanzati sono facoltativi salvo indicazione contraria. Un'integrazione opzionale richiede le proprie credenziali e impostazioni solo quando viene attivata.

**Default** indica il comportamento senza override. La colonna distingue quando serve il valore effettivo del runtime, dall'override del Compose di sviluppo. **Valori ammessi** documenta formato, opzioni e limiti operativi; non tutte le variabili eseguono una convalida all'avvio. **Non impostata** significa che il codice non fornisce un valore utile: non equivale a passare una stringa vuota, che per alcune opzioni disabilita un servizio o sovrascrive il default. **Segreta** indica i valori da mantenere fuori da repository, log e frontend.

## Come vengono risolti i valori

- **Autogestito**: usa i default delle immagini e passa soltanto la configurazione della tua installazione ai servizi interessati. Per una nuova installazione, imposta almeno i segreti richiesti, l'origin HTTPS pubblico (`APP_URL`), database e storage della tua installazione, e i valori delle integrazioni abilitate. In produzione non copiare redirect locali, password di esempio, indirizzi dev o proxy fidati di un'altra rete.
- **Control plane (PHP)**: le variabili dell'ambiente del processo hanno precedenza sul file Laravel `.env`. App, scheduler e worker devono ricevere valori coerenti. Dopo le modifiche, ricrea la cache di configurazione quando usata e riavvia i processi persistenti.
- **Execution plane (Go)**: il gateway legge l'ambiente del processo, non file `.env`. In Docker Compose una variabile della shell o del file di interpolazione arriva al container soltanto se Compose la inoltra; verifica il servizio interessato prima di usare un override avanzato.
- **Compose di sviluppo**: [compose.yaml](../../compose.yaml) è la ricetta locale, non uno stack di produzione. Può cambiare i default per i servizi interni, HTTP locale o strumenti di test. Non esportare il rendering integrale della configurazione: può contenere credenziali.
- **Installazioni esistenti**: se cambi `APP_NAME`, verifica il nome effettivo del cookie e i prefissi di cache e Redis prima di aggiornare. Mantieni i nomi già in uso con override coerenti durante un aggiornamento graduale; non modificare il prefisso dello spool Go o la chiave Redis di revoca senza gestire lo stato che contengono.
- **Console**: export Next.js statico, senza configurazione runtime nel browser. `NEXT_PUBLIC_IMAGE_NOTIFICATIONS_ENABLED` è solo un argomento di build non segreto.
- **Fuori scope**: le variabili interne ad altri servizi non controllati dal repository, le variabili generiche del sistema operativo e quelle effimere dei workflow o dei dati di prova non configurano il deploy. Client, tooling locale e harness sono separati dalle impostazioni di produzione.
- **Valori fissi**: il limite del modello selezionato viene dal suo `models.context_length`, non dall'ambiente. Se manca o non è valido, un turno con compattazione abilitata fallisce prima di chiamare il provider. La Wiki elabora l'inbox una operazione alla volta: `batch_sizes.inbox` rimane solo un metadato di compatibilità.

## Client API

Queste sono variabili di comodo dei tutorial per `curl` e SDK, non configurazione del server. Nessun container applicativo legge `BASE_URL` o `ENVAI_API_KEY`.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `BASE_URL` | No | nessuno | URL HTTP(S) del servizio | Origin del servizio chiamato dal client, senza suffisso `/api/v1` |
| `ENVAI_API_KEY` | Sì | nessuno | Credenziale nel formato del servizio | Chiave API di progetto inviata dal client come Bearer; distinta dalle chiavi dei provider |

## Applicazione Laravel

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `APP_NAME` | No | `Envai Teams` | Nome non vuoto | Nome applicazione; può cambiare cookie di sessione e prefissi Redis/cache nelle installazioni esistenti. |
| `APP_ENV` | No | `production` | `production`, `local`, `testing` o nome ambiente definito dall'operatore | Ambiente. I seeder con credenziali note non operano fuori da `local`. |
| `APP_KEY` | Sì | Non impostata | Chiave Laravel; generala con `artisan key:generate` | Chiave di cifratura Laravel |
| `APP_PREVIOUS_KEYS` | Sì | Non impostata | Lista di chiavi Laravel separate da virgola | Chiavi precedenti separate da virgola per la rotazione |
| `APP_DEBUG` | No | `false` | `true` o `false` | Mostra informazioni diagnostiche nelle risposte; non attivare in produzione. |
| `APP_URL` | No | `http://localhost` | Origin HTTP locale o HTTPS in produzione | Origin pubblico. Impostalo esplicitamente in produzione; serve per link, redirect e callback. |
| `APP_LOCALE` | No | `en` | Codice locale Laravel, es. `it` o `en` | Locale |
| `APP_FALLBACK_LOCALE` | No | `en` | Codice locale Laravel | Locale di riserva |
| `APP_FAKER_LOCALE` | No | `en_US` | Codice locale Faker, es. `en_US` | Locale di Faker per seeder e factory |
| `APP_MAINTENANCE_DRIVER` | No | `cache` | `cache` o `file` | Driver della modalità manutenzione Laravel; lo store condiviso richiede le relative tabelle. Non blocca automaticamente il gateway Go. |
| `APP_MAINTENANCE_STORE` | No | `database` | Nome di uno store cache | Store configurato in Laravel usato dal driver di manutenzione `cache`. |
| `BCRYPT_ROUNDS` | No | `12` | Intero da 4 a 31; 12 è il default raccomandato | Costo computazionale bcrypt delle nuove password. |

## Autenticazione Laravel

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `AUTH_GUARD` | No | `web` | `web` oppure guard definito in configurazione | Guard predefinito |
| `AUTH_MODEL` | No | `User` | Nome PHP completo di una classe utente Laravel | Modello utente |
| `AUTH_PASSWORD_BROKER` | No | `users` | `users` oppure broker definito in configurazione | Broker reset password |
| `AUTH_PASSWORD_RESET_TOKEN_TABLE` | No | `password_reset_tokens` | Identificatore compatibile con il servizio | Tabella token di reset |
| `AUTH_PASSWORD_TIMEOUT` | No | `10800` | Intero | Secondi di validità della conferma password |
| `ENVAI_PASSWORD_RESET_URL` | No | Non impostata | URL HTTP(S) del servizio | URL di reset inviato nei messaggi; se non impostato Laravel costruisce `APP_URL/reset-password`. |
| `ENVAI_INVITATION_EXPIRY_DAYS` | No | `7` | Intero positivo | Giorni di validità di un invito aziendale |
| `ENVAI_INVITATION_LANDING_URL` | No | `${APP_URL}/console/invitations/accept` | URL HTTP(S) del servizio | URL di atterraggio degli inviti (il token viaggia nel fragment) |

## Database (Laravel)

Il prodotto richiede PostgreSQL, anche nelle suite di test che usano il database. Le altre connessioni ereditate di Laravel non sono alternative di deployment. Le connessioni `mysql`, `mariadb` e `sqlsrv` sono alternative di configurazione fornite dal framework Laravel: elencarle qui non rende MySQL, MariaDB o SQL Server database supportati né autorizza un deploy su di essi.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `DB_CONNECTION` | No | `pgsql` | `pgsql` per Envai Teams | Driver predefinito. Il prodotto supporta soltanto PostgreSQL. |
| `DB_URL` | Sì | Non impostata | DSN PostgreSQL, con eventuali credenziali | DSN completo. Se impostato prevale sui campi singoli (i test Pest richiedono che sia non impostato) |
| `DB_HOST` | No | `127.0.0.1` (PostgreSQL; Compose locale: `pgsql`) | Nome DNS o indirizzo IP | Host del database; in produzione usare il nome DNS/IP della propria installazione. |
| `DB_PORT` | No | `5432` (PostgreSQL); `3306` (MySQL/MariaDB), `1433` (SQL Server) | Porta TCP 1–65535 | Porta TCP della connessione. |
| `DB_DATABASE` | No | `envai_teams` (PostgreSQL) | Nome di un database PostgreSQL esistente | Nome del database. Non cambiare il nome di un database esistente; i test Pest usano `testing`. |
| `DB_USERNAME` | No | `envai_teams` (PostgreSQL) | Nome di un ruolo PostgreSQL | Utente applicativo del database; non riutilizzare il ruolo runtime Go come admin. |
| `DB_PASSWORD` | Sì | Non impostata (Compose: `secret`, solo sviluppo) | DSN/URL con eventuali credenziali | Password del ruolo Postgres del control plane; valorizzala in produzione. Se viene usato un DSN verificare anche la sua precedenza. |
| `DB_SOCKET` | No | Non impostata | Percorso Unix assoluto del socket | Socket unix MySQL e MariaDB |
| `DB_CHARSET` | No | `utf8mb4` (pgsql e SQL Server: `utf8`) | Codifica supportata dal driver; `utf8` con PostgreSQL | Charset |
| `DB_COLLATION` | No | `utf8mb4_unicode_ci` | Collation riconosciuta dal server MySQL/MariaDB | Collation MySQL e MariaDB |
| `DB_SSLMODE` | No | `prefer` | `disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full` | Modalità TLS di PostgreSQL |
| `DB_FOREIGN_KEYS` | No | `true` | `true` o `false` | Chiavi esterne SQLite |
| `MYSQL_ATTR_SSL_CA` | No | Non impostata | Percorso di un file PEM con la CA MySQL | CA TLS per MySQL e MariaDB |

## Redis (Laravel)

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `REDIS_CLIENT` | No | `phpredis` | `phpredis` (immagine standard); `predis` se installato | Client PHP |
| `REDIS_CLUSTER` | No | `redis` | `redis` per cluster nativo; opzione specifica del client altrimenti | Modalità cluster |
| `REDIS_PREFIX` | No | `<app>-database-` | Identificatore compatibile con il servizio | Prefisso delle chiavi Redis PHP, derivato dallo slug di `APP_NAME`. Non modifica il prefisso dello spool Go. |
| `REDIS_PERSISTENT` | No | `false` | `true` o `false` | Connessioni persistenti |
| `REDIS_URL` | Sì | Non impostata (gateway Compose locale: `redis://redis:6379/0`) | `redis://` o `rediss://`, host, porta ed eventuali credenziali/database | URL completo condiviso da Laravel e gateway. Ha precedenza su `REDIS_ADDR` in Go; se assente, Laravel usa i campi individuali. |
| `REDIS_HOST` | No | `127.0.0.1` (PHP) | Nome DNS o indirizzo IP | Host Redis quando non si usa `REDIS_URL`. |
| `REDIS_USERNAME` | No | Non impostata | Utente ACL Redis | Utente |
| `REDIS_PASSWORD` | Sì | Non impostata | Password non vuota | Password Redis quando non si usa un URL con credenziali. |
| `REDIS_PORT` | No | `6379` | Porta TCP 1–65535 | Porta |
| `REDIS_DB` | No | `0` | Indice intero ≥ 0 consentito dal server | Database logico |
| `REDIS_CACHE_DB` | No | `1` | Indice intero ≥ 0 consentito dal server | Database logico della cache |
| `REDIS_MAX_RETRIES` | No | `3` | Intero positivo | Tentativi massimi |
| `REDIS_BACKOFF_ALGORITHM` | No | `decorrelated_jitter` | `default`, `constant`, `uniform`, `exponential`, `full_jitter`, `equal_jitter`, `decorrelated_jitter` secondo phpredis | Algoritmo di backoff |
| `REDIS_BACKOFF_BASE` | No | `100` | Intero | Backoff base in ms |
| `REDIS_BACKOFF_CAP` | No | `1000` | Intero | Backoff massimo in ms |

## Cache, coda e sessione (Laravel)

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `CACHE_STORE` | No | `database` | `array`, `database`, `file`, `memcached`, `redis`, `dynamodb`, `octane`, `failover` o `null`, se il backend è disponibile | Store cache. Alternative: `array`, `redis`, `memcached`, `dynamodb`, `file` |
| `CACHE_PREFIX` | No | `<app>-cache-` | Identificatore compatibile con il servizio | Prefisso della cache Laravel (incluso lo store database), derivato dallo slug di `APP_NAME`. Mantenerlo coerente in tutti i ruoli. |
| `DB_CACHE_CONNECTION` | No | Non impostata | Identificatore compatibile con il servizio | Connessione per lo store `database` |
| `DB_CACHE_TABLE` | No | `cache` | Identificatore compatibile con il servizio | Tabella cache |
| `DB_CACHE_LOCK_CONNECTION` | No | Non impostata | Identificatore compatibile con il servizio | Connessione dei lock cache |
| `DB_CACHE_LOCK_TABLE` | No | Non impostata in config (store database: `cache_locks`) | Identificatore compatibile con il servizio | Tabella dei lock |
| `REDIS_CACHE_CONNECTION` | No | `cache` | Identificatore compatibile con il servizio | Connessione Redis della cache |
| `REDIS_CACHE_LOCK_CONNECTION` | No | `default` | Identificatore compatibile con il servizio | Connessione Redis dei lock |
| `MEMCACHED_HOST` | No | `127.0.0.1` | Nome DNS o indirizzo IP | Host Memcached |
| `MEMCACHED_PORT` | No | `11211` | Porta TCP 1–65535 | Porta Memcached |
| `MEMCACHED_USERNAME` | No | Non impostata | Utente SASL Memcached | Utente Memcached |
| `MEMCACHED_PASSWORD` | Sì | Non impostata | Password non vuota | Password Memcached |
| `MEMCACHED_PERSISTENT_ID` | No | Non impostata | Identificatore compatibile con il servizio | ID connessione persistente |
| `DYNAMODB_CACHE_TABLE` | No | `cache` | Identificatore compatibile con il servizio | Tabella DynamoDB |
| `DYNAMODB_ENDPOINT` | No | Non impostata | URL HTTP(S) del servizio | Endpoint DynamoDB |
| `QUEUE_CONNECTION` | No | `database` | `database`, `sync`, `redis`, `beanstalkd`, `sqs`, `deferred`, `background` o `failover`, se configurati | Connessione coda. Alternative: `sync`, `redis`, `beanstalkd`, `sqs` |
| `QUEUE_FAILED_DRIVER` | No | `database-uuids` | `database-uuids`, `database`, `dynamodb`, `file`, `null` (disabilita il logging dei fallimenti) | Driver dei job falliti |
| `QUEUE_WORKER_TIMEOUT` | No | `180` | Intero | Timeout in secondi del worker nel container control plane (`Dockerfile.control-plane`, `docker-entrypoint.sh`) |
| `CONTAINER_ROLE` | No | `app` | `app`, `queue-worker`, `scheduler`, `migrate` | Ruolo del container control plane nell'entrypoint. Valori accettati: `app`, `queue-worker`, `scheduler`, `migrate`. Qualsiasi altro valore termina con errore |
| `DB_QUEUE_CONNECTION` | No | Non impostata | Identificatore compatibile con il servizio | Connessione per la coda `database` |
| `DB_QUEUE_TABLE` | No | `jobs` | Identificatore compatibile con il servizio | Tabella job |
| `DB_QUEUE` | No | `default` | Nome testuale della coda | Nome coda |
| `DB_QUEUE_RETRY_AFTER` | No | `240` | Intero in secondi, maggiore del timeout worker | Secondi prima di rendere nuovamente disponibile un job; deve superare il timeout del worker della stessa coda. |
| `REDIS_QUEUE_CONNECTION` | No | `default` | Identificatore compatibile con il servizio | Connessione Redis della coda |
| `REDIS_QUEUE` | No | `default` | Nome testuale della coda Redis | Nome coda Redis |
| `REDIS_QUEUE_RETRY_AFTER` | No | `90` (immagine control plane: `240`) | Intero in secondi, maggiore del timeout worker | Secondi prima di rendere nuovamente disponibile un job Redis; maggiore del timeout del worker. |
| `BEANSTALKD_QUEUE_HOST` | No | `localhost` | Nome DNS o indirizzo IP | Host Beanstalkd |
| `BEANSTALKD_QUEUE` | No | `default` | Nome del tubo Beanstalkd | Coda Beanstalkd |
| `BEANSTALKD_QUEUE_RETRY_AFTER` | No | `90` | Intero | Secondi prima del retry |
| `SQS_PREFIX` | No | `https://sqs.us-east-1.amazonaws.com/your-account-id` | URL HTTPS che include regione e ID dell'account AWS | Prefisso URL SQS |
| `SQS_QUEUE` | No | `default` | Nome della coda SQS | Coda SQS |
| `SQS_SUFFIX` | No | Non impostata | Identificatore compatibile con il servizio | Suffisso SQS |
| `SESSION_DRIVER` | No | `database` | `database`, `file`, `cookie`, `redis`, `memcached`, `dynamodb` o `array` | Driver sessione |
| `SESSION_LIFETIME` | No | `120` | Intero | Minuti di vita |
| `SESSION_EXPIRE_ON_CLOSE` | No | `false` | `true` o `false` | Scade alla chiusura del browser |
| `SESSION_ENCRYPT` | No | `false` | `true` o `false` | Cifra i dati di sessione |
| `SESSION_CONNECTION` | No | Non impostata | Identificatore compatibile con il servizio | Connessione database o Redis |
| `SESSION_TABLE` | No | `sessions` | Identificatore compatibile con il servizio | Tabella sessioni |
| `SESSION_STORE` | No | Non impostata | Identificatore compatibile con il servizio | Store cache per le sessioni |
| `SESSION_COOKIE` | No | `<app>-session` | Nome cookie HTTP valido, senza spazi né separatori | Nome del cookie, derivato dallo slug di `APP_NAME`. Preservare il nome esistente quando si aggiorna un'installazione in uso. |
| `SESSION_PATH` | No | `/` | Path assoluto, di norma `/`. | Path del cookie |
| `SESSION_DOMAIN` | No | Non impostata | Nome dominio valido per il sito, oppure non impostata | Dominio del cookie. Non impostandolo, il cookie è limitato all'host. |
| `SESSION_SECURE_COOKIE` | No | `true` tranne in ambienti `local` e `testing` | `true` o `false` | Restringe l'invio del cookie a HTTPS. Per le sole prove locali su HTTP si può usare `false`. |
| `SESSION_HTTP_ONLY` | No | `true` | `true` o `false` | Cookie non leggibile da JavaScript |
| `SESSION_SAME_SITE` | No | `lax` | `lax`, `strict`, `none`, oppure `null` per omettere l'attributo | Attributo SameSite |
| `SESSION_PARTITIONED_COOKIE` | No | `false` | `true` o `false` | Cookie partizionato |

## Log e mail (Laravel)

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `LOG_CHANNEL` | No | `stderr` | `stderr`, `stack`, `single`, `daily`, `slack`, `papertrail`, `syslog`, `errorlog`, `null` o altro canale configurato | Canale di log del control plane. Con `stderr` non serve valorizzare `LOG_STACK`. |
| `LOG_STACK` | No | `single` | Nomi di canali separati da virgola | Canali dello stack |
| `LOG_LEVEL` | No | `info` | `debug`, `info`, `notice`, `warning`, `error`, `critical`, `alert`, `emergency` | Livello minimo emesso dal canale quando quel driver lo supporta. |
| `LOG_DEPRECATIONS_CHANNEL` | No | `null` | Nome di un canale, compreso `null` | Canale per le deprecazioni |
| `LOG_DEPRECATIONS_TRACE` | No | `false` | `true` o `false` | Include lo stack trace delle deprecazioni |
| `LOG_DAILY_DAYS` | No | `14` | Intero positivo | Giorni di retention del canale `daily` |
| `LOG_SLACK_WEBHOOK_URL` | Sì | Non impostata | DSN/URL con eventuali credenziali | Webhook Slack |
| `LOG_SLACK_USERNAME` | No | `Laravel Log` | Nome da visualizzare in Slack | Nome mittente Slack |
| `LOG_SLACK_EMOJI` | No | `:boom:` | Nome emoji con due punti, es. `:boom:` | Emoji Slack |
| `LOG_PAPERTRAIL_HANDLER` | No | `SyslogUdpHandler` | Classe Monolog compatibile con il driver Papertrail | Handler Papertrail |
| `PAPERTRAIL_URL` | No | Non impostata | URL HTTP(S) del servizio | Host Papertrail |
| `PAPERTRAIL_PORT` | No | Non impostata | Porta TCP 1–65535 | Porta Papertrail |
| `LOG_STDERR_FORMATTER` | No | Non impostata | Classe formatter Monolog | Formatter del canale `stderr` |
| `LOG_SYSLOG_FACILITY` | No | `LOG_USER` | Valore facility syslog in PHP | Facility syslog |
| `MAIL_MAILER` | No | `smtp` | `smtp`, `ses`, `postmark`, `resend`, `sendmail`, `log`, `array`, `failover`, `roundrobin` | Trasporto per la posta; SMTP è configurato per Resend, senza credenziali predefinite. |
| `MAIL_SCHEME` | No | `smtp` | `smtp` o `smtps` | Schema di trasporto; usare `smtps` solo quando il server richiede TLS implicito. |
| `MAIL_URL` | Sì | Non impostata | DSN del trasporto email, incluse eventuali credenziali | DSN SMTP |
| `MAIL_HOST` | No | `smtp.resend.com` (Compose locale: `mailpit`) | Nome DNS o indirizzo IP | Host server SMTP. |
| `MAIL_PORT` | No | `587` (Compose locale: `1025`) | Porta TCP 1–65535 | Porta SMTP, corrispondente al trasporto configurato. |
| `MAIL_USERNAME` | Sì | Non impostata | Nome utente rilasciato dal provider | Utente SMTP |
| `MAIL_PASSWORD` | Sì | Non impostata | Password non vuota | Password SMTP |
| `MAIL_EHLO_DOMAIN` | No | host di `APP_URL` | Nome DNS per EHLO | Dominio EHLO |
| `MAIL_FROM_ADDRESS` | No | Non impostata (Compose locale: mittente di prova) | Indirizzo email valido e autorizzato | Indirizzo mittente; in produzione sceglierne uno autorizzato dal provider sul proprio dominio. |
| `MAIL_FROM_NAME` | No | Valore di `APP_NAME` | Nome da visualizzare | Nome visualizzato del mittente. |
| `MAIL_SENDMAIL_PATH` | No | `/usr/sbin/sendmail -bs -i` | Comando sendmail locale con eventuali argomenti | Binario sendmail |
| `MAIL_LOG_CHANNEL` | No | Non impostata | Identificatore compatibile con il servizio | Canale per il mailer `log` |
| `POSTMARK_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave Postmark |
| `RESEND_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave Resend |
| `SLACK_BOT_USER_OAUTH_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token bot Slack |
| `SLACK_BOT_USER_DEFAULT_CHANNEL` | No | Non impostata | Identificatore compatibile con il servizio | Canale Slack predefinito |

## Storage S3 e media

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `FILESYSTEM_DISK` | No | `s3` | `s3`, `local` o `public`; non usare un disco pubblico per contenuti privati | Disco Laravel per le operazioni non associate esplicitamente a un altro disco. |
| `AWS_ACCESS_KEY_ID` | Sì | Non impostata | Credenziale nel formato del servizio | ID credenziale d'accesso del provider di storage S3; usato anche da altri driver AWS se configurati. |
| `AWS_SECRET_ACCESS_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Segreto S3, SES e SQS |
| `AWS_DEFAULT_REGION` | No | `eu2` per il disco S3; `us-east-1` come default SDK dei driver DynamoDB/SQS/SES | Codice regione del provider; es. `eu2` per Contabo | Regione S3 compatibile; usa quella del tuo bucket. Coordinala con eventuali driver AWS separati. |
| `AWS_BUCKET` | No | Non impostata | Nome del bucket privato esistente | Bucket privato |
| `AWS_URL` | No | Non impostata | URL HTTP(S) del servizio | Override opzionale dell'URL generato dall'SDK. Il bucket resta privato e non richiede ACL pubbliche |
| `AWS_ENDPOINT` | No | `https://eu2.contabostorage.com` | URL HTTP(S) del servizio | Endpoint dell'object storage. Deve corrispondere al bucket e alla regione. |
| `AWS_USE_PATH_STYLE_ENDPOINT` | No | `true` | `true` o `false` | Usa URL path-style. Cambiare soltanto se compatibile con il provider scelto. |
| `AWS_MUP_THRESHOLD` | No | `67108864` | Intero | Soglia multipart in byte |
| `AWS_MAX_RETRIES` | No | `2` | Intero ≥ 0 | Tentativi |
| `AWS_CONNECT_TIMEOUT` | No | `5` | Intero | Timeout connessione in secondi |
| `AWS_REQUEST_TIMEOUT` | No | `30` | Intero | Timeout richiesta in secondi |
| `ENVAI_MEDIA_ENCRYPTION_ENABLED` | No | `false` | `true` o `false` | Cifratura dei media per generazione |
| `ENVAI_MEDIA_KEY_CONNECTION` | No | `media_keyring` | Identificatore compatibile con il servizio | Connessione Redis del keyring |
| `ENVAI_MEDIA_KEY_PREFIX` | No | `envai:media:key:` | Identificatore compatibile con il servizio | Prefisso chiavi del keyring |
| `ENVAI_MEDIA_LOOKUP_SECRET` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave HMAC per la ricerca dei media |
| `ENVAI_MEDIA_STORAGE_PREFIX` | No | `media/v1/local` | Identificatore compatibile con il servizio | Prefisso di storage |
| `ENVAI_MEDIA_JOURNAL_WRITE_LEASE_SECONDS` | No | `300` | Intero positivo | Lease di scrittura del journal |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_LEASE_SECONDS` | No | `120` | Intero positivo | Lease di recupero |
| `ENVAI_MEDIA_JOURNAL_PENDING_GRACE_SECONDS` | No | `900` | Intero positivo | Grazia per voci pending |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_BATCH` | No | `50` | Intero positivo | Batch di recupero |
| `ENVAI_MEDIA_JOURNAL_RECLAIM_OVERLAP_MINUTES` | No | `30` | Intero positivo | Sovrapposizione finestra di recupero |
| `ENVAI_IMAGE_UPLOAD_QUOTA_LOCK_SECONDS` | No | `60` | Intero positivo | Lock della quota di upload immagini |

## Provider immagini e LLM (control plane)

Una generazione immagine richiede credenziali, binding webhook dove previsto e base URL HTTP/HTTPS valido per ogni provider della catena primaria e di fallback. `APP_URL` è verificato per i provider con callback asincroni. Se la configurazione richiesta manca, risponde `503 provider_configuration_error` prima della prenotazione.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `OPENROUTER_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Credenziale delle richieste OpenRouter da Laravel e Go (catalogo, inferenza, Decisions), anche per il laboratorio quando eseguito. Non viene inviata al browser. |
| `OPENROUTER_BASE_URL` | No | `https://openrouter.ai/api/v1` | URL HTTP(S) del servizio | URL base API OpenRouter per chat e letture del catalogo. L'identità `Envai` / `https://envai.it` viene aggiunta dalle integrazioni applicative, non configurata tramite ambiente. |
| `OPENROUTER_FIRST_EVENT_TIMEOUT_SECONDS` | No | `120` | Intero positivo | Secondi dall'invio della richiesta al primo evento SSE OpenRouter (risposta completa se non streaming); valori non validi ricadono su 120. |
| `OPENROUTER_EVENT_IDLE_TIMEOUT_SECONDS` | No | `120` | Intero positivo | Secondi massimi tra eventi SSE OpenRouter; commenti e keepalive non rinnovano il limite. Nessun limite complessivo dello stream nel client; annullamento e scadenze del contesto padre rimangono attivi. Valori non validi ricadono su 120. |
| `REPLICATE_API_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token Replicate |
| `REPLICATE_BASE_URL` | No | `https://api.replicate.com/v1` | URL HTTP(S) del servizio | Base URL Replicate |
| `REPLICATE_WEBHOOK_SECRET` | Sì | Non impostata | Credenziale nel formato del servizio | Segreto webhook Replicate |
| `VERTEX_AI_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave Vertex AI |
| `OPENAI_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave OpenAI |
| `OPENAI_BASE_URL` | No | `https://api.openai.com` | URL HTTP(S) del servizio | Base URL OpenAI |
| `FAL_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave fal |
| `FAL_BASE_URL` | No | `https://queue.fal.run` | URL HTTP(S) del servizio | Base URL fal |
| `FAL_WEBHOOK_USER_ID` | No | Non impostata | ID assegnato da fal | Identificativo utente per la verifica webhook fal |
| `FAL_WEBHOOK_JWKS_CACHE_TTL` | No | `86400` | Intero positivo | TTL cache JWKS fal in secondi |
| `FAL_WEBHOOK_TIMESTAMP_TOLERANCE` | No | `300` | Intero | Tolleranza timestamp in secondi |
| `FAL_WEBHOOK_VERIFICATION_TIMEOUT` | No | `10` | Intero | Timeout verifica in secondi |
| `BLACK_FOREST_LABS_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave Black Forest Labs |
| `BLACK_FOREST_LABS_BASE_URL` | No | `https://api.bfl.ai` | URL HTTP(S) del servizio | Base URL |
| `BLACK_FOREST_LABS_WEBHOOK_SECRET` | Sì | Non impostata | Credenziale nel formato del servizio | Segreto webhook |
| `RECRAFT_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave Recraft |
| `RECRAFT_BASE_URL` | No | `https://external.api.recraft.ai` | URL HTTP(S) del servizio | Base URL Recraft |
| `BYTEPLUS_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave BytePlus |
| `BYTEPLUS_BASE_URL` | No | `https://ark.ap-southeast.bytepluses.com/api/v3` | URL HTTP(S) del servizio | Base URL BytePlus |

## Catalogo modelli, reporting, pulizia e cron (control plane)

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `ENVAI_MODEL_CATALOG_CONNECT_TIMEOUT` | No | `30` | Intero | Secondi per connettersi durante la sincronizzazione del catalogo. |
| `ENVAI_MODEL_CATALOG_TIMEOUT` | No | `30` | Intero | Timeout richiesta (s) |
| `ENVAI_MODEL_CATALOG_MAX_ATTEMPTS` | No | `3` | Intero positivo | Tentativi |
| `ENVAI_MODEL_CATALOG_RETRY_DELAY_MS` | No | `1000` | Intero positivo | Ritardo base in millisecondi tra i tentativi. |
| `ENVAI_MODEL_CATALOG_MAX_RETRY_AFTER` | No | `30` | Intero | Massimo `Retry-After` accettato (s) |
| `ENVAI_MODEL_CATALOG_PAGE_SIZE` | No | `500` | Intero positivo | Dimensione pagina |
| `ENVAI_MODEL_CATALOG_MAX_PAGES` | No | `50` | Intero positivo | Limite di pagine; un recupero incompleto non sostituisce il catalogo esistente. |
| `ENVAI_MODEL_CATALOG_SHRINK_PERCENT` | No | `95` | Percentuale intera, 0–100 | Una perdita superiore a questa percentuale degli identificativi prima disponibili richiede un secondo recupero concordante prima di applicare il nuovo catalogo. |
| `ENVAI_MODEL_CATALOG_LOCK_KEY` | No | `envai:model-catalog:openrouter-sync` | Identificatore compatibile con il servizio | Chiave del lock di sync |
| `ENVAI_MODEL_CATALOG_LOCK_SECONDS` | No | `900` | Intero positivo | Durata del lock |
| `ENVAI_MODEL_CATALOG_REPOSITORY` | No | `digitalygo/envai-teams-models` | Coppia GitHub `owner/repo` | Repository del catalogo dei modelli e delle tariffe. |
| `ENVAI_MODEL_CATALOG_REF` | No | `main` | Branch, tag o commit pubblico del repository | Riferimento del catalogo; un commit riproducibile rende prevedibile il rollout. |
| `ENVAI_REPORTING_MAX_DAYS` | No | `365` | Intero ≥ 1 | Finestra massima consultabile nei report, non durata di conservazione dei dati. |
| `ENVAI_REPORTING_DEFAULT_DAYS` | No | `30` | Intero ≥ 1 entro il limite della finestra | Finestra predefinita |
| `ENVAI_REPORTING_PER_PAGE` | No | `100` | Intero ≥ 1; viene limitato al massimo valido | Righe per pagina se la richiesta non specifica il numero, entro il massimo applicabile. |
| `ENVAI_REPORTING_MAX_PER_PAGE` | No | `200` | Intero ≥ 1 | Tetto righe per pagina nei report. |
| `ENVAI_REPORTING_MAX_LOG_PER_PAGE` | No | `200` | Intero ≥ 1 | Tetto righe per pagina nei log di progetto. |
| `ENVAI_CLEANUP_DEADLINE_SECONDS` | No | `60` | Intero positivo | Scadenza della pulizia contenuti |
| `ENVAI_CHAT_EVENT_RETENTION_DAYS` | No | `30` | Intero positivo | Retention eventi chat |
| `ENVAI_CHAT_CONTEXT_RETENTION_DAYS` | No | `14` | Intero positivo | Retention contesto chat |
| `CHAT_CRON_MAX_DURATION_DAYS` | No | `30` (Compose letterale `30`) | Intero positivo | Durata massima di un cron chat |
| `CHAT_CRON_TERMINAL_RETENTION_DAYS` | No | `30` | Intero positivo | Retention dei cron terminati |
| `CRON_GATEWAY_URL` | No | `http://execution-plane:8081` (Compose locale: `http://gateway:8081`) | URL HTTP(S) del servizio | Origin interno del gateway usato dal control plane per i cron. |
| `ENVAI_CRON_SERVICE_SECRET` | Sì | Non impostata | Credenziale nel formato del servizio | Segreto di servizio condiviso con il gateway per i cron |
| `DENY_LIST_KEY` | No | `envai-auth:denied-jti` | Identificatore compatibile con il servizio | Chiave Redis della denylist `jti`. Deve coincidere tra PHP e Go |

## Allegati chat

Letti da PHP (`config/chat_attachments.php`) e, per le voci indicate, dal gateway Go. Abilita le capacità in modo coerente su app, scheduler, worker e gateway.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `CHAT_ATTACHMENTS_ENABLED` | No | Automatico con token configurato (PHP verifica anche il bucket quando il disco è S3); Compose locale: `false` | `true` o `false` | Abilita gli allegati standard (PHP e Go). Richiede la configurazione di storage e token per i relativi flussi. |
| `CHAT_ATTACHMENTS_DISK` | No | `s3` | Nome di un disco Laravel privato | Disco di storage |
| `CHAT_ATTACHMENTS_SERVICE_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token di servizio condiviso PHP e Go |
| `CHAT_ATTACHMENTS_CONTROL_URL` | No | `http://control-plane` | URL HTTP(S) del servizio | Origin del control plane usato dal gateway per ottenere gli allegati. |
| `CHAT_ATTACHMENTS_MAX_UPLOAD_BYTES` | No | `1000000000` | Intero positivo | Dimensione massima upload |
| `CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES` | No | `20971520` | Intero positivo | Massimo per file originale (PHP e Go) |
| `CHAT_ATTACHMENTS_MAX_TOTAL_ORIGINAL_BYTES` | No | `25165824` (Go: `24 MiB`, stesso valore in Compose) | Intero positivo | Massimo totale per turno (PHP e Go) |
| `CHAT_ATTACHMENTS_MAX_COUNT` | No | `10` | Intero 1–10 | Numero massimo di allegati |
| `CHAT_ATTACHMENTS_MAX_CONTEXT_BYTES` | No | `196608` | Intero positivo | Byte massimi derivati nel contesto |
| `CHAT_ATTACHMENTS_MAX_DERIVED_BYTES` | No | `67108864` | Intero positivo | Massimo per derivato |
| `CHAT_ATTACHMENTS_DRAFT_RETENTION_HOURS` | No | `24` | Intero positivo | Ore di retention delle bozze |
| `CHAT_ATTACHMENTS_RETENTION_DAYS` | No | `14` | Intero positivo | Giorni di retention |
| `CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED` | No | `false` | `true` o `false` | Prepara la capacità dei PDF digitali protetti; va impostata su tutti i ruoli richiesti con gli allegati standard e il servizio PII configurati. Un turno usa la protezione solo su richiesta, non per il semplice fatto che l'istanza la supporta. |
| `PII_PROTECTED_FILE_IP` | No | Non impostata (protected resta spento) | Un solo indirizzo IP approvato (privato o loopback), non CIDR e non DNS | Solo gateway. IP di rete privata o loopback del servizio PII autorizzato, per limitare al solo IP autorizzato le connessioni per file e analisi. Configurare mentre esiste uno scope con marker `pin_required`, un input protetto trattenuto o un fork protetto; la disattivazione della capacità non rimuove i vincoli sui dati esistenti. |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_BYTES` | No | `5242880` | Intero positivo | Massimo per file protetto, 5 MiB (solo PHP) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_TOTAL_BYTES` | No | `8388608` | Intero positivo | Totale protetto per turno, 8 MiB, allineato al limite analyzer PII (solo PHP) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_PAGES` | No | `200` | Intero positivo | Pagine massime per PDF protetto (solo PHP) |
| `CHAT_ATTACHMENTS_MAX_PROTECTED_EXTRACTED_BYTES` | No | `16777216` | Intero positivo | Byte massimi di testo estratto per controllo di eleggibilità (solo PHP) |
| `CHAT_ATTACHMENTS_DIRECT_TEXT_ENABLED` | No | `false` | `true` o `false` | Abilita la modalità allegato testo diretto su PHP e Go, in aggiunta al flag generale. |
| `CHAT_ATTACHMENTS_DOCX_PDF_URL` | No | Non impostata (worker Compose di sviluppo: `http://docx-renderer:3000`) | URL HTTP(S) del servizio | Origin del renderer DOCX→PDF del worker; una stringa vuota esplicita lascia disabilitato il renderer. |
| `CHAT_ATTACHMENTS_DOCX_PDF_TIMEOUT_SECONDS` | No | `120` | Intero positivo | Secondi concessi al renderer DOCX→PDF. |
| `CHAT_ATTACHMENTS_DOCX_PDF_MAX_INPUT_BYTES` | No | `5242880` | Intero positivo | Tetto di ingresso del DOCX inviato al renderer (5 MiB). |
| `CHAT_ATTACHMENTS_DOCX_PDF_MAX_OUTPUT_BYTES` | No | `67108864` | Intero positivo | Tetto del PDF ottenuto dal renderer (64 MiB). |
| `CHAT_ATTACHMENTS_SPREADSHEET_PDF_PYTHON` | No | `/usr/bin/python3` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Binario Python usato dall'elaborazione protetta dei fogli di calcolo. |
| `CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED` | No | `false` | `true` o `false` | Prepara la capacità OCR protetta. Richiede anche allegati standard e infrastruttura PII/OCR; non applica la protezione a tutte le richieste. |
| `CHAT_PROTECTED_OCR_POLL_INTERVAL` | No | `500ms` | Durata Go, maggiore di 0 e non oltre `30s` | Pausa del gateway tra le verifiche di completamento OCR. Un valore fuori intervallo ricade nel default. |
| `CHAT_PROTECTED_OCR_POLL_ATTEMPTS` | No | `120` | Intero da 1 a 600 | Tentativi di verifica del gateway. Un valore fuori intervallo ricade nel default. |
| `CHAT_PROTECTED_OCR_PROVIDER_URL_SECONDS` | No | `900` | Intero positivo | Vita dell'URL temporaneo fornito al provider OCR. |
| `CHAT_PROTECTED_OCR_WORK_CLAIM_SECONDS` | No | `300` | Intero positivo | Durata della prenotazione OCR prima del recupero da parte di un worker. |

## Anonimizzazione (PII)

La preparazione dell'istanza e l'uso da parte del chiamante sono distinti: un turno opta per l'anonimizzazione con `anonymize: true` e la modalità di upload protetta va scelta separatamente. Una richiesta che necessita della protezione non deve procedere senza la configurazione PII. La configurazione predefinita pubblica non attiva la protezione degli allegati e l'anonimizzazione è ancora sperimentale, non consigliata in produzione. Il timeout/retry della coda OCR protetta è separato dalla coda generale (600/660 s nell'assetto dedicato).

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `PII_API_URL` | No | Non impostata nel gateway (Compose locale: `http://pii:5005`) | URL HTTP(S) del servizio | Origin del servizio PII; la funzione resta disabilitata se token, URL e chiave dizionario non sono validi. |
| `PII_API_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Credenziale condivisa con il servizio PII. |
| `PII_DICTIONARY_KEK` | Sì | Non impostata | Base64 standard con o senza padding di una chiave di 32 byte | Chiave di cifratura del dizionario PII; da ruotare con ID e chiavi precedenti coerenti. |
| `PII_DICTIONARY_KEY_ID` | No | `v1` | Testo da 1 a 64 caratteri ASCII alfanumerici, punto, due punti, trattino o underscore | ID della chiave di dizionario corrente. Non modifica da solo i dizionari già cifrati. |
| `PII_DICTIONARY_PREVIOUS_KEYS` | Sì | Non impostata | Oggetto JSON `id → chiave Base64 da 32 byte` | Mappa delle chiavi precedenti, necessaria per leggere i dizionari ancora cifrati prima della rotazione. |
| `PII_DICTIONARY_RETENTION_DAYS` | No | `14` | Intero ≥ 1 entro l'intervallo di durata rappresentabile da Go | Giorni di conservazione del dizionario di anonimizzazione; PHP e Go devono concordare. |
| `PII_ANALYSIS_TIMEOUT` | No | `90s` | Durata Go maggiore di 0, al massimo `5m` | Timeout del gateway per l'analisi PII; un valore non valido rende indisponibile la funzione, senza impedire l'avvio del resto del gateway. |
| `PII_BUILD_CONTEXT` | No | Compose di sviluppo: `../envai-pii` | Percorso di un checkout locale | Percorso del checkout del servizio PII quando se ne costruisce l'immagine in locale. |

Per `PII_PROTECTED_FILE_IP` e i flag di capacità vedi [Allegati chat](#allegati-chat).

## Relay di inferenza client

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `ENVAI_CLIENT_INFERENCE_RELAY_ENABLED` | No | `true` | `true` o `false` | Abilita endpoint ATP v3 e capability `client_inference_relay`, indipendentemente dal simulatore. Vedi [Client inference relay](../guides/client-inference-relay.md). |

## Simulazione client inference Smidja

Disabilitata di default; solo per test locali su TLS o loopback con progetto usa-e-getta e senza token OpenAI reali. `compose.yaml` non dichiara queste variabili su `gateway` o `gateway-dev`, quindi l'`export` sulla shell host non le passa nei container senza dichiarazione o iniezione esplicita.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `SMIDJA_PLAN_SIMULATION_ENABLED` | No | `false` | `true` o `false` | Abilita `GET /api/v1/atp/v3/chats/{chat_id}/client-inference` e la capability scoped al progetto quando impostata letteralmente a `true` insieme a project ID e digest SHA-256 validi |
| `SMIDJA_PLAN_SIMULATION_PROJECT_ID` | No | `""` | `prj_` seguito da ULID canonico di 26 caratteri | ID canonico del progetto usa-e-getta (`prj_<26-char ULID>`) autorizzato per `smidja_client_inference_simulation` e `client-inference` |
| `SMIDJA_PLAN_SIMULATION_DEVICE_SHA256` | No (digest) | `""` | Lista di digest SHA-256 lowercase da 64 cifre esadecimali, separati da virgola | Digest SHA-256 esadecimali lowercase a 64 caratteri separati da virgola del segreto ASCII base64url (32 byte non paddati) inviato in `X-Envai-Simulator-Device` |

## Billing e crediti

Billing e pagamenti Stripe sono spenti di default e hanno interruttori distinti. I redirect non certificano la riuscita di un pagamento; il flusso di conferma resta server-side.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `BILLING_ENABLED` | No | `false` | `true` o `false` | Abilita il billing (PHP; Go lo abilita solo con `true`, senza distinzione di maiuscole) |
| `BILLING_PAYMENTS_ENABLED` | No | `false` | `true` o `false` | Abilita i pagamenti Stripe |
| `BILLING_STRIPE_LIVEMODE` | No | `false` | `true` o `false` | Seleziona la modalità live per Stripe; deve corrispondere alla modalità delle credenziali e del webhook |
| `BILLING_CONTROL_PLANE_URL` | No | `http://control-plane` | URL HTTP(S) del servizio | Origin interno del control plane per il client billing Go. |
| `ENVAI_BILLING_SERVICE_SECRET` | Sì | Non impostata | Credenziale nel formato del servizio | Segreto di servizio PHP e Go |
| `BILLING_LLM_FALLBACK_HOLD_EUR` | No | `1.000000000000` | Importo decimale positivo in EUR (fino a 12 decimali) | Importo cautelativo di riserva per una chiamata AI in assenza di campioni di prezzo sufficienti. Non è una tariffa definitiva. |
| `STRIPE_SECRET` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave segreta Stripe |
| `STRIPE_WEBHOOK_SECRET` | Sì | Non impostata | Credenziale nel formato del servizio | Segreto webhook Stripe |
| `BILLING_STRIPE_TAX_CODE` | No | Non impostata | ID codice fiscale Stripe Tax `txcd_…` | Codice di classificazione fiscale del prodotto per Stripe Tax |
| `BILLING_CHECKOUT_SUCCESS_URL` | No | Da `APP_URL` HTTPS: `/console/settings/company/billing/?company={company}` | URL di ritorno pubblico valido per Stripe | Redirect al ritorno dal checkout completato; non certifica che il pagamento sia stato contabilizzato. |
| `BILLING_CHECKOUT_CANCEL_URL` | No | Da `APP_URL` HTTPS: `/console/settings/company/billing/?company={company}` | URL di ritorno pubblico valido per Stripe | Redirect al ritorno dal checkout annullato. |
| `BILLING_SETUP_SUCCESS_URL` | No | Da `APP_URL` HTTPS: `/console/settings/company/billing/?company={company}` | URL di ritorno pubblico valido per Stripe | Redirect al ritorno dalla configurazione del metodo di pagamento. |
| `BILLING_SETUP_CANCEL_URL` | No | Da `APP_URL` HTTPS: `/console/settings/company/billing/?company={company}` | URL di ritorno pubblico valido per Stripe | Redirect al ritorno dalla configurazione annullata del metodo di pagamento. |

## Wiki gestita (control plane e gateway)

La Wiki gestita richiede fake filesystem, storage, token di servizio con scope e una credenziale OpenRouter funzionante. Se non configuri `WIKI_ENABLED`, il control plane verifica il proprio token di servizio, l'URL FFS e il token FFS; il gateway verifica il token di servizio, `FAKESYSTEM_API_URL`, i token FFS di retrieval e outbox, e la chiave OpenRouter. Configura tutte le dipendenze su ciascun ruolo per un'attivazione coerente. La ricetta Compose locale usa invece `false` salvo override esplicito. Gli effort sono legati al modello predefinito di ogni ruolo e non hanno variabili proprie; un override a un modello diverso conserva l'effort predefinito del provider. Dettagli in [Configuration](configuration.md).

Lo staging dei soli originali si attiva con `WIKI_ORIGINAL_SOURCES_ENABLED=true` ed è indipendente da `WIKI_ENABLED`: non avvia il worker Wiki Go, il fake filesystem, provider esterni o il catalogo modelli, e non richiede nuovi token o credenziali.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `WIKI_ENABLED` | No | Automatico nel runtime; Compose locale: `false` | `true` o `false`; lascia non impostata per il rilevamento automatico | Comportamento automatico per piano quando non impostata. `true` chiede l'avvio della Wiki gestita; il gateway verifica i prerequisiti e rifiuta l'avvio in caso di configurazione mancante. `false` la disattiva. |
| `WIKI_ORIGINAL_SOURCES_ENABLED` | No | `false` (Compose: `control-plane` e `gateway`) | `true` o `false` | Abilita lo staging dei soli originali Wiki (`processing=original`) con `WIKI_ENABLED=false`. Non avvia worker Wiki, fake filesystem, provider esterni o catalogo modelli, e non cambia `WIKI_ENABLED`. Il gateway annuncia `wiki_original_sources` solo sul contratto 3, con `WIKI_ENABLED=true` oppure con questa variabile a `true` (letterale minuscolo, unico valore accettato dal gateway). Gli originali restano nel disco privato `WIKI_SOURCE_DISK` (default `s3`), mantengono il controllo su progetto e workspace e non creano conversioni, code, indicizzazione o chiamate a provider, quindi lo staging non spende nulla |
| `WIKI_SOURCE_DISK` | No | `s3` | Nome di un disco Laravel privato | Disco degli originali caricati |
| `WIKI_WAITING_CAPACITY` | No | `20` | Intero positivo | Operazioni in attesa per workspace; oltre il limite le nuove richieste ricevono 429. I retry idempotenti già esistenti vengono riconosciuti prima. |
| `WIKI_OUTBOX_BATCH_SIZE` | No | `10` | Intero | Batch outbox |
| `WIKI_TECHNICAL_ATTEMPTS` | No | `3` | Intero positivo | Tentativi tecnici per operazione |
| `WIKI_LEASE_SECONDS` | No | `90` | Intero positivo | Lease lato PHP |
| `WIKI_SERVICE_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token di servizio PHP e Go |
| `WIKI_CONTROL_PLANE_URL` | No | `http://control-plane` | URL HTTP(S) del servizio | Origin interno del control plane per il gateway Wiki. |
| `WIKI_FFS_API_URL` | No | valore di `FAKESYSTEM_API_URL` | URL HTTP(S) del servizio | URL fake filesystem lato PHP |
| `WIKI_FFS_SERVICE_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token fake filesystem lato PHP |
| `WIKI_FFS_TIMEOUT` | No | `20` | Intero | Secondi per una richiesta PHP al fake filesystem della Wiki; distinto dal timeout Go. |
| `FAKESYSTEM_MANAGED_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token di retrieval gestito, solo gateway |
| `FAKESYSTEM_OUTBOX_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token outbox, solo gateway |
| `WIKI_SUPERVISOR_MODEL` | No | `openai/gpt-6.2-sol` | ID modello del provider o del catalogo | Modello supervisore della Wiki gestita (il modello predefinito usa effort `medium`). |
| `WIKI_SUBAGENT_MODEL` | No | `mistralai/mistral-5-flash` | ID modello del provider o del catalogo | Modello del subagent Wiki, anche per l'outbox (il modello predefinito usa effort `high`). |
| `WIKI_FALLBACK_SUBAGENT_MODEL` | No | `deepseek/deepseek-v4.1-flash-1214` | ID modello del provider o del catalogo | Modello di riserva per il subagent gestito (il modello predefinito usa effort `max`, equivalente per questo provider al livello più alto). |
| `WIKI_MAINTENANCE_MODEL` | No | Non impostata | ID modello chat del catalogo | Fallback di compatibilità per installazioni esistenti, usato se supervisor o subagent espliciti non sono impostati. Per nuove installazioni lasciare vuoto e usare i default o gli override per ruolo. |
| `WIKI_INBOX_PROPOSER_1_MODEL` | No | `meta/muse-ember-1.1` | ID modello del provider o del catalogo | Modello del proposer inbox 1. Muse Ember usa `medium`, su OpenRouter globale; non è disponibile sull’endpoint OpenRouter EU in-region. Uno slot non impostato eredita il modello subagent quando il subagent è stato personalizzato. |
| `WIKI_INBOX_PROPOSER_2_MODEL` | No | `mistralai/mistral-5-flash` | ID modello del provider o del catalogo | Modello del proposer inbox 2 (il modello predefinito usa effort `high`, il livello disponibile sopra `low`). Uno slot non impostato eredita il modello subagent quando il subagent è stato personalizzato. |
| `WIKI_INBOX_PROPOSER_3_MODEL` | No | `deepseek/deepseek-v4.1-flash-1214` | ID modello del provider o del catalogo | Modello del proposer inbox 3 (il modello predefinito usa effort `high`, il livello disponibile sopra `low`). Uno slot non impostato eredita il modello subagent quando il subagent è stato personalizzato. |
| `WIKI_DECISIONS_MODEL` | No | `openai/gpt-6-luna-decisions` | ID modello del provider o del catalogo | Modello del classificatore Decisions |
| `OPENROUTER_DECISIONS_URL` | No | `https://openrouter.ai/api/alpha/decisions` | URL HTTP(S) del servizio | Endpoint Decisions |
| `OPENROUTER_ACCOUNT_ID` | No | `default` | Identificatore compatibile con il servizio | Identificativo account provider per l'accounting |
| `WIKI_DECISIONS_MAX_INPUT_BYTES` | No | `8388608` | Intero positivo | Input massimo del classificatore |
| `WIKI_QUERY_THRESHOLD` | No | `0.5` | Numero reale finito tra 0 e 1 | Soglia di rilevanza `[0, 1]` |
| `WIKI_SUMMARY_MODEL` | No | `scaledown/summarize` | Solo `scaledown/summarize` o non impostata | Modello dei riassunti. Gli altri valori causano rifiuto della configurazione. |
| `WIKI_SUMMARY_PROMPT_VERSION` | No | `wiki-summary-v2` | Versione non vuota fino a 64 byte, oppure non impostata | Etichetta di versione del prompt per le nuove operazioni di riassunto. Deve coincidere tra PHP e Go; i checkpoint già avviati mantengono il proprio binding. |
| `WIKI_PUBLIC_LISTING_PAGE_SIZE` | No | `500` | Intero positivo | Voci chieste per pagina al livello storage durante i listing Wiki pubblicati. |
| `WIKI_PUBLIC_LISTING_MAX_ENTRIES` | No | `10000` | Intero positivo | Massimo di voci esaminate per una richiesta di listing. |
| `WIKI_PUBLIC_LISTING_MAX_PAGES` | No | `50` | Intero positivo | Massimo di pagine esaminate per una richiesta di listing. |
| `WIKI_PUBLIC_LISTING_MAX_BYTES` | No | `8388608` | Intero positivo | Tetto di byte per la risposta JSON dei listing Wiki. |
| `WIKI_PUBLIC_DOCUMENT_MAX_BYTES` | No | `67108864` | Intero positivo | Tetto di byte per documento nelle operazioni Wiki che leggono il contenuto con il budget del listing; non è il limite di download degli originali. |
| `WIKI_PUBLIC_LISTING_MAX_SECONDS` | No | `10.0` | Numero positivo in secondi | Budget in secondi dei listing Wiki. |
| `WIKI_SUMMARY_MAX_INPUT_BYTES` | No | `4194304` | Intero positivo fino a `67108864` | Input massimo dei riassunti (max 64 MiB) |
| `WIKI_OPERATION_LEASE` | No | `90s` | Durata Go di almeno `6s` | Durata lease operazione Go, da allineare alla durata PHP. |
| `WIKI_POLL_INTERVAL` | No | `1s` | Durata Go positiva con unità | Attesa tra le verifiche di nuove operazioni. |
| `WIKI_FILE_MAX_ATTEMPTS` | No | `3` | Intero da 1 a 10 | Tentativi per file gestito (1..10) |
| `WIKI_CIRCUIT_FAILURES` | No | `3` | Intero da 1 a 10 | Fallimenti prima del cooldown (1..10) |
| `WIKI_FILE_TIMEOUT` | No | `3m` | Durata Go positiva fino a `1h` | Timeout per file (massimo 1 ora) |
| `WIKI_RETRY_BACKOFF` | No | `1s` | Durata Go positiva fino a `1h` | Backoff base tra retry (massimo 1 ora) |
| `WIKI_FALLBACK_COOLDOWN` | No | `30s` | Durata Go positiva fino a `1h` | Cooldown dopo fallback o circuito (massimo 1 ora) |
| `EXECUTION_USAGE_REDIS_PREFIX` | No | Compose letterale `envai:local:execution-usage` | Identificatore compatibile con il servizio | Prefisso Redis dello spool di usage |

## Conversione documenti e audio per la wiki

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `MISTRAL_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave Mistral OCR |
| `WIKI_MISTRAL_ACCOUNT_ID` | No | Non impostata | Etichetta testuale non vuota dell'account usato per la fatturazione | Etichetta interna di attribuzione dell'account per usage e accounting. Non viene passata a Mistral. L'OCR richiede sia la chiave sia questo valore |
| `WIKI_MISTRAL_MAX_DOCUMENT_BYTES` | No | `50000000` | Intero positivo entro il limite del provider | Documento massimo |
| `ELEVENLABS_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave ElevenLabs |
| `WIKI_ELEVENLABS_ACCOUNT_ID` | No | Non impostata | ID account ElevenLabs | Account ElevenLabs |
| `WIKI_ELEVENLABS_WEBHOOK_ID` | No | Non impostata | ID webhook della trascrizione del proprio account | ID webhook |
| `WIKI_ELEVENLABS_WEBHOOK_SECRET` | Sì | Non impostata | Credenziale nel formato del servizio | Segreto webhook |
| `WIKI_ELEVENLABS_MAX_AUDIO_BYTES` | No | `3000000000` | Intero positivo; il percorso di upload resta limitato a 3 GB | Tetto d'ingresso, in byte, per audio/video destinato alla conversione Wiki; non estende gli upload generici o i soli originali. |
| `WIKI_ELEVENLABS_MAX_AUDIO_SECONDS` | No | `36000` | Numero positivo in secondi | Durata massima (10 ore) per la trascrizione Wiki ElevenLabs Scribe v3. |
| `WIKI_ELEVENLABS_ENABLE_LOGGING` | No | `true` | `true` o `false` | Imposta il logging lato ElevenLabs; modifica solo con supporto del proprio account e verifica del recupero delle trascrizioni. |
| `WIKI_CALLBACK_MAX_BYTES` | No | `8388608` | Intero positivo | Dimensione massima dei callback |
| `WIKI_FFS_DOCUMENT_MAX_BYTES` | No | `134217728` | Intero positivo | Tetto per documento trasferito verso FFS (128 MiB). La memoria PHP disponibile e il tipo di elaborazione possono imporre un limite effettivo minore. |
| `WIKI_FFMPEG_BINARY` | No | `ffmpeg` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Binario ffmpeg |
| `WIKI_FFPROBE_BINARY` | No | `ffprobe` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Binario ffprobe |
| `WIKI_PDFINFO_BINARY` | No | `pdfinfo` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Binario pdfinfo |
| `WIKI_QPDF_BINARY` | No | `qpdf` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Binario qpdf |
| `WIKI_PDFTOTEXT_BINARY` | No | `pdftotext` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Eseguibile Poppler per estrazione del testo PDF. |
| `WIKI_PDFIMAGES_BINARY` | No | `pdfimages` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Eseguibile Poppler per ispezionare immagini e dimensioni contenute nel PDF. |

## Execution plane (Go)

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `GATEWAY_ADDR` | No | `:8081` nel gateway; `127.0.0.1:8081` nel binario di scenario | `[host]:porta` | Indirizzo di ascolto (Compose letterale `:8081`) |
| `DATABASE_URL` | Sì | `postgres://localhost:6432/postgres?sslmode=disable` | DSN PostgreSQL per il ruolo Go; usa un trasporto TLS verificato se necessario | DSN Go via PgBouncer con ruolo ristretto. Compose fornisce un DSN dalla configurazione DB; un DSN di produzione esterno richiede TLS e credenziali proprie. |
| `REDIS_ADDR` | No | `localhost:6379` | `host:porta` | Indirizzo Redis se `REDIS_URL` è vuoto |
| `JWKS_URL` | No | `http://control-plane/.well-known/jwks.json` | URL HTTP(S) del servizio | Endpoint JWKS per verificare le chiavi progetto |
| `JWKS_REFRESH_COOLDOWN` | No | `10s` | Durata Go ≥ 0; `0` disattiva il cooldown | Blocco dei refetch per `kid` sconosciuto (0 disabilita) |
| `DENY_CACHE_MAX_ENTRIES` | No | `10000` | Intero positivo | Capacità cache verdetti di revoca |
| `COMPLETION_BODY_LIMIT` | No | `1048576` | Intero | Byte massimi del body POST |
| `CRON_CONTROL_PLANE_URL` | No | `http://control-plane` | URL HTTP(S) del servizio | Origin interno del control plane usato dal client cron Go. |
| `DECISIONS_MODEL` | No | `openai/gpt-6-luna-decisions` | ID modello del provider o del catalogo | Modello usato dalla classificazione di fase ATP, distinto dal classificatore Wiki. |
| `IMAGE_GENERATION_CONTROL_URL` | No | `http://control-plane` | URL HTTP(S) del servizio | Origin fidato del control plane per la richiesta di immagini dal gateway. |
| `IMAGE_GENERATION_WEBHOOK_URL` | No | Non impostata | URL HTTPS pubblico, path `/api/v1/atp/v3/image-generations/notifications` | URL pubblico HTTPS per le notifiche asincrone della generazione immagini; se manca la registrazione del tool non avviene. |
| `SUBAGENT_DEPTH` | No | `1` | Intero non negativo | Profondità massima dei subagent |
| `EXECUTION_SIGNING_KEK` | Sì | Non impostata | Base64 standard di una chiave di 32 byte, la stessa sui due piani | KEK per la firma dei client tool (PHP e Go, stesso valore) |
| `CHAT_COMPACTION_THRESHOLD` | No | `0.65` | Numero reale finito maggiore di 0 e non oltre 1 | Frazione della finestra del modello che fa scattare la compattazione; non modifica la finestra effettiva del modello. |
| `CHAT_IDLE_EVICT` | No | `24h` | Durata Go positiva con unità | Inattività prima dell'espulsione di una chat dalla memoria |
| `CHAT_TRACE_QUEUE` | No | `4096` | Intero positivo | Capacità coda trace (valori `> 0`) |
| `CHAT_TRACE_FLUSH_INTERVAL` | No | `250ms` | Durata Go positiva con unità | Intervallo di flush trace |
| `CHAT_TRACE_BATCH` | No | `64` | Intero positivo | Batch di scrittura trace |
| `CHAT_TRACE_WRITE_TIMEOUT` | No | `5s` | Durata Go positiva con unità | Timeout di scrittura trace |
| `FAKESYSTEM_API_URL` | No | Non impostata | URL HTTP(S) del servizio | Origin FFS comune per Laravel e Go. Senza FFS il gateway può usare la modalità in memoria per gli strumenti compatibili; la Wiki gestita invece lo richiede. |
| `FAKESYSTEM_HTTP_TIMEOUT` | No | `30` lato PHP, `30s` lato Go | PHP: intero positivo in secondi; Go: durata positiva con unità, es. `30s` | Timeout HTTP del fake filesystem |
| `FAKESYSTEM_MAX_CONTENT_BYTES` | No | `10485760` | Intero positivo | Byte massimi per contenuto testuale di un file. |
| `FAKESYSTEM_MAX_LINES` | No | `10000` | Intero positivo | Numero massimo di righe di cui un'operazione testuale può trattare il contenuto. |
| `FAKESYSTEM_MAX_MEMORY_CHARS` | No | `24000` | Intero positivo | Numero massimo di caratteri di `MEMORY.md`. |
| `FAKESYSTEM_MAX_ENTRIES` | No | `1000` | Intero positivo | Voci massime per listing. |
| `FAKESYSTEM_MAX_BINARY_BYTES` | No | `10485760` | Intero positivo | Binario massimo |
| `SPRITES_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token Fly.io Sprites |
| `SPRITES_API_URL` | No | `https://api.sprites.dev` | URL HTTP(S) del servizio | API Sprites |
| `SPRITE_ORG` | No | `personal` | Identificatore compatibile con il servizio | Organizzazione Sprites |
| `SPRITES_HTTP_TIMEOUT` | No | `120s` | Durata Go positiva con unità | Timeout richieste Sprites |
| `SPRITE_CPU_USD_PER_HOUR` | No | `0.0385` | Importo decimale non negativo in USD per ora | Tariffa CPU oraria nel costo del completamento |
| `SPRITE_RAM_USD_PER_GB_HOUR` | No | `0.021875` | Importo decimale non negativo in USD per GB-ora | Tariffa RAM oraria per GB |
| `TOOL_CALL_USD` | No | `0` | Importo decimale non negativo in USD per chiamata | Maggiorazione USD per chiamata tool, subagenti inclusi, nel costo storico calcolato a fine turno. Non è un addebito al portafoglio. |
| `EXA_API_KEY` | Sì | Non impostata | Credenziale nel formato del servizio | Chiave Exa per `websearch` e `webfetch` |
| `EXA_API_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Alias di `EXA_API_KEY`. Senza nessuno dei due i tool rispondono `exa_not_configured` |

`OPENROUTER_API_KEY`, `OPENROUTER_BASE_URL`, `OPENROUTER_ACCOUNT_ID` e `OPENROUTER_DECISIONS_URL` sono documentate nelle sezioni provider e wiki. Il gateway legge anche le variabili billing, cron, allegati e wiki già elencate.

## Compose, Makefile e porte

Interpolazione di `compose.yaml` e `Makefile` per lo sviluppo locale. Le porte con prefisso `FORWARD_` sono porte pubblicate sull'host.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `APP_PORT` | No | `80` | Porta TCP 1–65535 | Porta host del control plane |
| `GATEWAY_PORT` | No | `8081` | Porta TCP 1–65535 | Porta host del gateway |
| `EDGE_PORT` | No | `8111` | Porta TCP 1–65535 | Porta host dell'edge Caddy |
| `FORWARD_REVERB_PORT` | No | `8082` | Porta TCP 1–65535 | Porta host di Reverb |
| `REVERB_PORT` | No | `8080` | Porta TCP 1–65535 | Porta interna di Reverb |
| `FORWARD_DB_PORT` | No | `5432` | Porta TCP 1–65535 | Porta host PostgreSQL |
| `FORWARD_PGBOUNCER_PORT` | No | `6432` | Porta TCP 1–65535 | Porta host PgBouncer |
| `FORWARD_REDIS_PORT` | No | `6379` | Porta TCP 1–65535 | Porta host Redis |
| `FORWARD_MAILPIT_PORT` | No | `1025` | Porta TCP 1–65535 | Porta SMTP Mailpit |
| `FORWARD_MAILPIT_DASHBOARD_PORT` | No | `8025` | Porta TCP 1–65535 | Dashboard Mailpit |
| `VITE_PORT` | No | `5173` | Porta TCP 1–65535 | Porta Vite |
| `WWWUSER` | No | `1000` (Makefile: UID corrente) | UID UNIX numerico | UID dei container applicativi |
| `WWWGROUP` | No | `1000` (Makefile: GID corrente) | GID UNIX numerico | GID dei container |
| `SAIL_XDEBUG_MODE` | No | `off` | Opzioni di Xdebug separate da virgola (es. `off`, `debug`, `coverage`) | Modalità Xdebug |
| `SAIL_XDEBUG_CONFIG` | No | `client_host=host.docker.internal` | Coppie opzione/valore Xdebug | Configurazione Xdebug |
| `PWD` | No | directory corrente | Percorso assoluto della directory corrente | Usata per `IGNITION_LOCAL_SITES_PATH` |
| `COMPOSE` | No | `docker compose` | Comando Compose disponibile nel PATH, con eventuali argomenti | Comando Compose del Makefile. Con Podman: `podman compose` |
| `DC` | No | `docker compose exec` | Comando Compose `exec` disponibile nel PATH, con eventuali argomenti | Comando exec del Makefile. Con Podman: `podman compose exec`. Per i test Pest aggiungere `-e DB_DATABASE=testing` |
| `COMPOSE_FILE` | No | `compose.yaml` | Percorso di un file leggibile dal processo | File Compose del Makefile |
| `CONSOLE_USERNS_MODE` | No | `private` (`keep-id` con Podman) | Modalità runtime, es. `private` (Docker) o `keep-id` (Podman) | User namespace del tooling console |
| `CONSOLE_WORKSPACE` | No | `apps/console/.container-work-<uid>` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Workspace del tooling console |
| `CONSOLE_NODE_MODULES` | No | `apps/console/node_modules` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Mount di `node_modules` |
| `FIXTURES` | No | `./scenario-fixtures.json` | Percorso del file JSON delle fixture | Fixture dello scenario nel Makefile |

## Variabili native dei container

Valori impostati nel blocco `environment` di `compose.yaml` e `compose.scenario.yaml` e letti dal software dentro il container (PostgreSQL, PgBouncer, toolchain). Sono letterali o derivati da variabili già catalogate sopra, non nuovi requisiti di `.env`. Sono distinte dagli override di `.env` che Laravel e il gateway leggono.

| Variabile | Segreta | Valore in Compose | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `POSTGRES_DB` | No | da `DB_DATABASE` (scenario: letterale `scenario`) | Nome del database creato dal container | Database creato dall'immagine PostgreSQL |
| `POSTGRES_USER` | No | da `DB_USERNAME` (scenario: letterale `scenario_owner`) | Identificatore compatibile con il servizio | Ruolo proprietario |
| `POSTGRES_PASSWORD` | Sì | da `DB_PASSWORD` (default di sviluppo `secret`) | Password non vuota | Password del ruolo. In scenario si usa `POSTGRES_PASSWORD_FILE` |
| `PGPASSWORD` | Sì | da `DB_PASSWORD` | Password non vuota | Password per `pg_isready` e client nel container PostgreSQL |
| `PGDATA` | No | scenario: letterale `/var/lib/postgresql/data` | Percorso della directory dati nel container | Directory dati PostgreSQL |
| `DB_NAME` | No | da `DB_DATABASE` | Identificatore compatibile con il servizio | Database di destinazione di PgBouncer |
| `DB_USER` | No | da `DB_USERNAME` | Identificatore compatibile con il servizio | Utente di PgBouncer verso PostgreSQL |
| `ADMIN_USERS` | No | da `DB_USERNAME` | Nomi dei ruoli amministrativi separati da virgola | Utenti admin della console PgBouncer |
| `LISTEN_ADDR` | No | letterale `0.0.0.0` | Indirizzo IP di ascolto | Indirizzo di ascolto PgBouncer |
| `LISTEN_PORT` | No | letterale `6432` | Porta TCP 1–65535 | Porta di ascolto PgBouncer |
| `AUTH_TYPE` | No | letterale `scram-sha-256` | Metodo di autenticazione supportato da PgBouncer | Autenticazione PgBouncer |
| `POOL_MODE` | No | letterale `transaction` | `session`, `transaction` o `statement` | Modalità pool PgBouncer |
| `MAX_CLIENT_CONN` | No | letterale `200` | Intero positivo | Numero massimo di connessioni client PgBouncer. |
| `DEFAULT_POOL_SIZE` | No | letterale `25` | Intero positivo | Connessioni server per coppia database/utente nel pool PgBouncer. |
| `LARAVEL_SAIL` | No | letterale `1` | `1` nel container Sail | Marcatore dei container di sviluppo Laravel |
| `XDEBUG_MODE` | No | da `SAIL_XDEBUG_MODE` | Opzioni di Xdebug separate da virgola (es. `off`, `debug`, `coverage`) | Modalità Xdebug nel container applicativo |
| `XDEBUG_CONFIG` | No | da `SAIL_XDEBUG_CONFIG` | Coppie opzione/valore Xdebug | Configurazione Xdebug nel container applicativo |
| `IGNITION_LOCAL_SITES_PATH` | No | `${PWD}/apps/control-plane` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Percorso di sviluppo passato da Compose a Ignition; non richiesto in produzione |
| `GOCACHE` | No | letterale `/gocache` | Percorso scrivibile della cache di compilazione Go | Cache di build Go nel tooling |
| `GOMODCACHE` | No | letterale `/gomodcache` | Percorso scrivibile della cache moduli Go | Cache dei moduli Go nel tooling |
| `BUN_INSTALL_CACHE_DIR` | No | letterale `/bun-cache` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Cache Bun nel tooling console |
| `NEXT_TELEMETRY_DISABLED` | No | letterale `1` | `1` per disabilitare la telemetria nel tooling | Disattiva la telemetria Next.js nel tooling console |
| `PLAYWRIGHT_BROWSERS_PATH` | No | letterale `/ms-playwright` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Percorso dei browser Playwright nel tooling console |
| `PII_HOST` | No | `0.0.0.0` nel container PII | Indirizzo IP di bind | Listener privato del servizio PII nel Compose di sviluppo. |
| `PII_PORT` | No | `5005` nel container PII | Porta TCP 1–65535 | Porta del container PII, non pubblicata sull'host dalla ricetta. |
| `HF_HUB_OFFLINE` | No | `1` nel container PII | `1` per modalità offline | Evita richieste al model hub dal container PII di sviluppo. |
| `TRANSFORMERS_OFFLINE` | No | `1` nel container PII | `1` per modalità offline | Mantiene il runtime Transformers del servizio PII in modalità offline. |
| `OMP_NUM_THREADS` | No | `2` nel container PII | Intero positivo | Numero di thread OpenMP concessi alle librerie del servizio PII. |
| `API_BODY_LIMIT` | No | `6MB` nel renderer | Dimensione con unità | Limite HTTP globale del renderer DOCX→PDF locale. |
| `API_TIMEOUT` | No | `120s` nel renderer | Durata positiva con unità | Durata massima assegnata al lavoro nel renderer DOCX→PDF locale. |
| `API_DISABLE_DOWNLOAD_FROM` | No | `true` nel renderer | `true` o `false` | Disabilita il caricamento da URL; il worker invia il contenuto direttamente. |
| `LIBREOFFICE_DENY_PRIVATE_IPS` | No | `true` nel renderer | `true` o `false` | Vieta al renderer di accedere alla rete privata. |
| `LIBREOFFICE_DENY_PUBLIC_IPS` | No | `true` nel renderer | `true` o `false` | Vieta al renderer di accedere alla rete pubblica. |
| `LIBREOFFICE_ENABLE_MACROS` | No | `false` nel renderer | `true` o `false` | Esecuzione macro; mantenerla disabilitata sul renderer documenti. |
| `LIBREOFFICE_MAX_MEMORY` | No | `1GB` nel renderer | Dimensione con unità | Tetto memoria configurato per LibreOffice nel renderer. |
| `PDF_DISABLE_ROUTES` | No | `true` nel renderer | `true` o `false` | Disabilita le route PDF aggiuntive, non necessarie alla conversione DOCX. |
| `PDF_DISABLE_STAGES` | No | `true` nel renderer | `true` o `false` | Disabilita gli stage PDF aggiuntivi nel profilo renderer locale. |
| `WEBHOOK_DISABLE` | No | `true` nel renderer | `true` o `false` | Disabilita il dispatch webhook del renderer locale. |

## Build, edge e resendbox

Gli argomenti di build non sono variabili d'ambiente a runtime.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `VERSION` | No | `dev` | Versione/revisione valida per la build o il servizio | Argomento di build delle immagini |
| `REVISION` | No | `local` | Versione/revisione valida per la build o il servizio | Argomento di build (revisione VCS) |
| `NODE_IMAGE` | No | immagine `node:24` fissata per digest | Riferimento immagine OCI, tag o digest | Argomento di build di `Dockerfile.console` |
| `BUN_VERSION` | No | `1.4.3` | Versione/revisione valida per la build o il servizio | Versione Bun nella build console |
| `NEXT_PUBLIC_IMAGE_NOTIFICATIONS_ENABLED` | No | `false` (`Dockerfile.console` stage `console-build` e `Compose: false`) | `true` o `false` | Argomento di build non segreto per `console-build`; mantenere `false` su HTTP locale. L'attivazione (`true`) richiede rebuild della console e migrazioni prima di servire, oltre alla verifica operativa che il path fisso HTTPS pubblico same-origin `/api/v1/atp/v3/image-generations/notifications` risponda `204` dal worker attraverso l'edge (senza chiamate esterne ai provider) |
| `NODE_VERSION` | No | `24` | Versione/revisione valida per la build o il servizio | Argomento di build solo sviluppo di `apps/control-plane/docker/8.5/Dockerfile` |
| `MYSQL_CLIENT` | No | `mysql-client` | Nome di un pacchetto APT compatibile con l'immagine | Argomento di build solo sviluppo, pacchetto client database della stessa immagine |
| `POSTGRES_VERSION` | No | `18` | Versione/revisione valida per la build o il servizio | Argomento di build solo sviluppo, versione del client PostgreSQL |
| `PHP_APT_VERSION` | No | `8.5.12-1+ubuntu24.04.1+deb.sury.org+1` | Versione/revisione valida per la build o il servizio | Argomento di build solo sviluppo, versione del pacchetto PHP |
| `PHP_REDIS_APT_VERSION` | No | `6.3.0-2+ubuntu24.04.1+deb.sury.org+1` | Versione/revisione valida per la build o il servizio | Argomento di build solo sviluppo, versione dell'estensione PHP Redis |
| `EDGE_ADDRESS` | No | `:8080` | Indirizzo di ascolto Caddy, es. `:8080` | Indirizzo di ascolto HTTP interno di Caddy; non è la porta esterna pubblicata dalla ricetta. |
| `CONSOLE_UPSTREAM` | No | `console:8080` | `host:porta` per la console | Destinazione interna del frontend statico. |
| `CONTROL_UPSTREAM` | No | `control-plane:80` | `host:porta` per il servizio Laravel | Destinazione interna dell'API Laravel. |
| `EXECUTION_UPSTREAM` | No | `execution-plane:8081` (Compose locale: `gateway:8081`) | `host:porta` per il gateway | Destinazione interna del gateway Go. |
| `EDGE_TRUSTED_PROXIES` | No | Non impostata | Lista di IP/CIDR separati da spazi, oppure vuoto | Proxy da cui Caddy accetta header di inoltro. Non riciclare i CIDR di un'altra installazione. |
| `DIGITALYGO_CONTAINER_VERSION` | No | Valore di `VERSION` in build | Versione/revisione valida per la build o il servizio | Versione di distribuzione dell'immagine esposta alla strumentazione di release. |
| `COMPOSER_ALLOW_SUPERUSER` | No | `1` nell'immagine di build PHP | `1` nello stage di build | Flag di ambiente di Composer, usato solo per la build; non è una manopola del deploy. |
| `GOTOOLCHAIN` | No | `local` nello stage di build che usa Go | `local` per non scaricare un toolchain diverso | Non scarica automaticamente un altro toolchain Go durante la build. |
| `RESENDBOX_ADMIN_PASSWORD_HASH` | Sì | nessuno | Hash della password nel formato supportato da Caddy, mai password in chiaro | Hash della password admin di `infra/resendbox/Caddyfile.vpn`. Mai la password in chiaro |

## Scenario e harness di test

Gruppo di sviluppo e test, separato dalla produzione. `compose.scenario.yaml` e `compose.resendbox.yaml` impostano valori letterali locali (driver `array` o `sync`, mailer SMTP verso resendbox) che non vanno copiati in produzione.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `SCENARIO_TESTING_ENABLED` | No | `false` | `true` o `false` | Abilita i controlli scenario nel control plane |
| `SCENARIO_FIXTURES_PATH` | No | `/scenario/fixtures.json` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Percorso fixture nel container |
| `SCENARIO_ADMIN_TOKEN` | Sì | Non impostata | Credenziale nel formato del servizio | Token del controller scenario del gateway di scenario |
| `SCENARIO_ADMIN_TOKEN_FILE` | Sì | `/scenario/controller-token` | Percorso di un file leggibile dal processo | Percorso file del token (control plane e scenario-gateway) |
| `SCENARIO_ADMIN_ADDR` | No | `127.0.0.1:8082` (Compose scenario: `:8082`) | `[host]:porta` | Listener del controller |
| `DATABASE_URL_FILE` | Sì | nessuno | Percorso di un file leggibile dal processo | Solo scenario-gateway: percorso file del DSN. Esclusivo con `DATABASE_URL` |
| `EXECUTION_SIGNING_KEK_FILE` | Sì | nessuno | Percorso di un file leggibile dal processo | Solo scenario-gateway: percorso file della KEK |
| `REDIS_URL_FILE` | Sì | nessuno | Percorso di un file leggibile dal processo | Solo scenario-gateway: percorso file dell'URL Redis |
| `POSTGRES_PASSWORD_FILE` | Sì | `/scenario/database-password` | Percorso di un file leggibile dal processo | Solo container PostgreSQL di scenario (vedi anche [Variabili native dei container](#variabili-native-dei-container)) |
| `H` | No | nessuno, obbligatoria | Percorso assoluto della directory privata dell'harness | Cartella privata dell'harness (deve contenere `php-tests.lock`). Richiesta da `scripts/verification/test-go-pg.sh` e `scripts/wiki-integration/run.sh`. Solo test |
| `GWDEV` | No | nessuno in `test-go-pg.sh` (obbligatoria), `gateway-dev` in `wiki-integration/run.sh` | Nome del servizio Compose con la toolchain Go | Servizio Compose con la toolchain Go. Solo test |
| `CP_SERVICE` | No | `control-plane` | Nome del servizio Compose control plane | Servizio Compose del control plane per `test-go-pg.sh`. Solo test |
| `GO_PG_COVERAGE_DIR` | No | `$H/coverage` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Cartella del profilo coverage di `test-go-pg.sh` |
| `GO_PG_EVIDENCE_DIR` | No | `$H/logs` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Cartella dei log di evidenza di `test-go-pg.sh` |
| `GO_PG_PACKAGES` | No | `./internal/vfsguard/ ./internal/wiki/ ./internal/usage/ ./internal/completions/ ./internal/chat/ ./internal/orchestrator/ ./internal/chatcontext/ ./internal/auth/` | Elenco di pacchetti Go separati da spazi | Pacchetti Go separati da spazi per `test-go-pg.sh` |
| `FFS_REPO` | No | nessuno, obbligatoria | Percorso di un checkout FFS | Checkout in sola lettura del repository fake filesystem per `wiki-integration/run.sh` (richiede `go.mod`, `cmd/api`, `cmd/migrate`). Solo test |
| `WIKI_SMOKE_DB_ADMIN_PASSWORD_FILE` | Sì | `$H/secrets/postgres_password` | Percorso di un file leggibile dal processo | Harness smoke wiki: file con la password admin DB |
| `TEST_DATABASE_RUNTIME_PASSWORD_FILE` | Sì | `$H/secrets/runtime_postgres_password` | Percorso di un file leggibile dal processo | Harness test Go: file con la password del ruolo runtime |
| `ENV101_BILLING_CROSSPLANE` | No | nessuno, deve valere `1` | `1` per il solo test di integrazione locale | Abilita il seeder e il test cross-plane billing (solo locale). `scripts/billing-integration/run.sh` lo esporta ai processi figli |
| `ENV101_BILLING_HARNESS_DIR` | No | nessuno, obbligatoria | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Cartella privata dell'harness billing, sotto `~/.cache/envai-env101-*`, con sottocartella `evidence`. Solo test |
| `ENV101_BILLING_COMPOSE` | No | nessuno, obbligatoria | `docker compose` o `podman compose` senza `--env-file` | Comando Compose diretto (`docker compose` o `podman compose`, senza `--env-file`). Solo test |
| `ENV101_BILLING_FIXTURE_STATE` | No | derivata dallo script (`state.json` nella cartella di evidenza della run) | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Percorso stato fixture del seeder billing. Non va impostata a mano |
| `ENV101_BILLING_COVERPROFILE` | No | derivata dallo script (`app.coverprofile` nella cartella di evidenza della run) | Percorso del report di coverage | Profilo coverage del test Go cross-plane. Non va impostata a mano |
| `ENV101_BILLING_CONTROL_PLANE_URL` | No | derivata dallo script (servizio PHP e porta effimera) | URL HTTP(S) del servizio | URL control plane del test Go cross-plane. Non va impostata a mano |
| `APP_CONFIG_CACHE` | No | nessuno | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Percorso cache config del seeder billing di test |
| `WIKI_SMOKE_DISPOSABLE_DATABASES` | No | nessuno | `1` con database usa-e-getta | Deve essere `1` per `make wiki-smoke` e per il seeder `WikiSmokeSeeder` |
| `WIKI_SMOKE_STATE` | No | nessuno | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Percorso stato dello smoke wiki |
| `WIKI_SMOKE_FIXTURES` | No | nessuno | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Fixture dello smoke wiki |
| `WIKI_SMOKE_CP_URL` | No | nessuno | URL HTTP(S) del servizio | URL control plane dello smoke |
| `WIKI_SMOKE_FFS_URL` | No | nessuno | URL HTTP(S) del servizio | URL fake filesystem dello smoke |
| `WIKI_SMOKE_APP_PATH` | No | nessuno | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Percorso applicazione per le fixture |
| `WIKI_SMOKE_COMPOSE` | No | valore di `COMPOSE`, altrimenti `podman compose` se Podman è disponibile, altrimenti `docker compose` | Comando Compose disponibile nel PATH | Comando Compose dello smoke |
| `WIKI_SMOKE_DB_ADMIN_USER` | No | nessuno, obbligatoria | Identificatore compatibile con il servizio | Utente admin DB dello smoke (mai `root`) |
| `WIKI_SMOKE_PGSQL_SERVICE` | No | `pgsql` | Nome del servizio Compose PostgreSQL | Servizio PostgreSQL dello smoke |
| `WIKI_SMOKE_EVIDENCE_DIR` | No | `$H/logs` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Cartella delle evidenze |
| `TEST_DATABASE_URL` | Sì | nessuno | DSN/URL con eventuali credenziali | DSN del database di test Go (`make test-go-pg`, richiede database pre-migrato) |
| `TEST_DATABASE_RUNTIME_URL` | Sì | nessuno | DSN/URL con eventuali credenziali | DSN del ruolo runtime nei test |
| `TEST_DATABASE_RUNTIME_ADMIN_URL` | Sì | nessuno | DSN/URL con eventuali credenziali | DSN admin per i test del ruolo runtime |
| `TEST_REDIS_ADDR` | No | nessuno | `[host]:porta` | Redis per i test Go |
| `ENVAI_PGBOUNCER_TEST` | No | nessuno | `1` per eseguire il test | Abilita i test PgBouncer |
| `ENVAI_VFS_TEST` | No | nessuno | `1` per eseguire il test | Abilita i test live del fake filesystem |
| `ENVAI_SPRITES_TEST` | No | nessuno | `1` per l'opt-in ai test live con costo | Abilita il test live Sprites (a pagamento, solo con opt-in) |
| `ENVAITEST_SNAPSHOT_DIR` | No | nessuno | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Cartella snapshot dei test del journal |
| `ENVAITEST_SPOOL_ADDR` | No | nessuno | `[host]:porta` | Redis dei test dello spool |
| `ENVAITEST_SPOOL_ID` | No | nessuno | Identificatore compatibile con il servizio | Identificativo dello spool di test |
| `ENVAITEST_SPOOL_PREFIX` | No | nessuno | Identificatore compatibile con il servizio | Prefisso dello spool di test |
| `ENVAI_MEDIA_KEY_TEST_REDIS_HOST` | No | nessuno | Nome DNS o indirizzo IP | Host Redis dei test del keyring media |
| `ENVAI_MEDIA_KEY_TEST_REDIS_PORT` | No | nessuno | Porta TCP 1–65535 | Porta Redis dei test |
| `ENVAI_MEDIA_KEY_TEST_REDIS_DB` | No | nessuno | Indice di database Redis intero ≥ 0 | Database Redis dei test |
| `ENVAI_MEDIA_KEY_TEST_REDIS_PASSWORD` | Sì | nessuno | Password non vuota | Password Redis dei test |
| `SCENARIO_TEST_ADDRESS` | No | nessuno | `[host]:porta` | Indirizzo usato dal test del gateway di scenario |
| `ATP_EVENTS_SCHEMA` | No | nessuno | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Percorso dello schema eventi nel test ATP |
| `ENVAI_TEST_PROJECT_ID` | No | nessuno | Identificatore compatibile con il servizio | Fixture del test di integrazione PgBouncer: progetto |
| `ENVAI_TEST_OTHER_PROJECT_ID` | No | nessuno | Identificatore compatibile con il servizio | Fixture PgBouncer: secondo progetto |
| `ENVAI_TEST_TEAM_ID` | No | nessuno | Identificatore compatibile con il servizio | Fixture PgBouncer: team |
| `ENVAI_TEST_WORKSPACE_ID` | No | nessuno | Identificatore compatibile con il servizio | Fixture PgBouncer: workspace |
| `ENVAI_TEST_CHAT_ID` | No | nessuno | Identificatore compatibile con il servizio | Fixture PgBouncer: chat |
| `ENVAI_TEST_KEY_ID` | No | nessuno | Identificatore compatibile con il servizio | Fixture PgBouncer: chiave progetto |
| `ENVAI_TEST_KEY_TOKEN_HASH` | No | nessuno | Digest della chiave nella fixture di test | Fixture PgBouncer: hash del token della chiave |
| `ENVAI_TEST_MEMBER_NAME` | No | nessuno | Identificatore compatibile con il servizio | Fixture PgBouncer: nome del membro |
| `ENVAI_TEST_ORCHESTRATOR_NAME` | No | nessuno | Identificatore compatibile con il servizio | Fixture PgBouncer: nome dell'orchestratore |
| `DEBUG_UI_GATEWAY_URL` | No | nessuno | URL HTTP(S) del servizio | Gateway usato dal test di integrazione della debug UI |
| `DEBUG_UI_SCENARIO` | No | nessuno | `known-zero` o `cancel` | Scenario (`known-zero`, `cancel`) |
| `HOST` | No | `127.0.0.1` | Nome DNS o indirizzo IP | Host del server debug UI |
| `PORT` | No | `3333` (debug UI), `4173` (e2e console) | Porta TCP 1–65535 | Porta del server debug UI o del server statico e2e della console |
| `EDGE_URL` | No | `http://localhost:8111` | Origin HTTP(S) dell'edge di test | Edge usato dalla debug UI |
| `NODE_V8_COVERAGE` | No | nessuno | Percorso di directory scrivibile | Cartella coverage V8 per il report della debug UI |

Il test di integrazione edge (`infra/edge/edge-integration-test.sh`) e il test resendbox usano solo variabili interne di script (sentinelle, immagini, suffissi, `NET`, `TMPDIR`, `CONTAINER_RUNTIME`, `CONSOLE_IMAGE`, `EDGE_SWARM`, `SWARM_PORT` e simili). Sono parametri del test, non configurazione prodotto, e non sono elencate una per una. Anche `PATH` non è una variabile di configurazione del prodotto. I fake key presenti nelle fixture sono chiavi locali di test, mai valori di produzione, e non sono configurazione di prodotto. Le variabili di questa sezione servono solo ai test e non vanno impostate in produzione.

## Laboratorio subagent (solo sviluppo)

Eseguibile `cmd/subagent-lab`, non fa parte del gateway di produzione. I test live a pagamento richiedono opt-in esplicito e un budget.

| Variabile | Segreta | Default | Valori ammessi | Descrizione |
| --- | --- | --- | --- | --- |
| `LAB_BIND_ADDR` | No | `127.0.0.1:8090` | `[host]:porta` | Indirizzo di ascolto |
| `LAB_DATABASE_PATH` | No | `tmp/subagent-lab.sqlite` | Percorso (o nome eseguibile nel PATH, se risolto dal processo) | Database SQLite locale |
| `OPENROUTER_MODEL` | No | `deepseek/deepseek-v4-flash-0731` | ID modello del provider o del catalogo | Modello del laboratorio |
| `LAB_TEMPERATURE` | No | `0` (intervallo `[0, 2]`) | Numero da 0 a 2 inclusi | Temperatura |
| `LAB_MAX_OUTPUT_TOKENS` | No | `1024` | Intero | Tetto token per completamento (non è un `MAX_TOKENS` di agente) |
| `LAB_MAX_PROVIDER_CONCURRENCY` | No | `4` | Intero | Concorrenza provider |
| `LAB_MAX_BACKGROUND_TASKS` | No | `8` | Intero | Task in background |
| `LAB_MAX_QUEUED_BACKGROUND_TASKS` | No | `16` | Intero | Coda dei task |
| `LAB_MAX_PENDING_EVENTS_PER_SESSION` | No | `64` | Intero | Eventi pendenti per sessione |
| `LAB_MAX_DELEGATIONS_PER_TURN` | No | `5` | Intero | Deleghe per turno |
| `LAB_PARENT_TIMEOUT` | No | `2m` | Durata Go positiva con unità | Timeout del parent |
| `LAB_CHILD_TIMEOUT` | No | `3m` | Durata Go positiva con unità | Timeout del figlio |
| `LAB_PROVIDER_TIMEOUT` | No | `90s` | Durata Go positiva con unità | Timeout provider |
| `LAB_LIVE_MAX_REQUESTS` | No | `40` | Intero | Tetto richieste dei test live a pagamento (richiede opt-in e budget) |
| `LAB_LIVE_MAX_COST_USD` | No | `0.05` | Importo positivo in USD | Tetto di spesa dei test live |
| `LAB_PROVIDER_ORDER` | No | Non impostata | Lista ordinata di identificativi provider separati da virgola | Elenco ordinato dei provider |
| `LAB_PROVIDER_ALLOW_FALLBACKS` | No | `true` | `true` o `false` | Consente i fallback provider |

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

- Control plane: [config](../../apps/control-plane/config), [entrypoint](../../apps/control-plane/docker/production/docker-entrypoint.sh) e [Dockerfile di sviluppo](../../apps/control-plane/docker/8.5/Dockerfile).
- Execution plane Go: [cmd](../../apps/execution-plane/cmd) (`gateway`, `scenario-gateway`, `subagent-lab`, `subagent-lab-load`) e [internal](../../apps/execution-plane/internal) (tra cui `gateway`, `chat`, `chatcontext`, `billing`, `wiki`, `fakesystem`, `sprites`, `usage`, `trace`, `lab`).
- Compose: [compose.yaml](../../compose.yaml), [compose.scenario.yaml](../../compose.scenario.yaml) e [compose.resendbox.yaml](../../compose.resendbox.yaml).
- Build e tooling: [Makefile](../../Makefile), i `Dockerfile.*` nella root, [infra](../../infra) (edge e resendbox), [scripts](../../scripts) e [workflow](../../.github/workflows).
- Template: [.env.example](../../.env.example).
