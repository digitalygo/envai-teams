<?php

declare(strict_types=1);

function withControlPlaneEnvironment(array $values, Closure $verify): void
{
    $previous = [];
    foreach ($values as $name => $value) {
        $previous[$name] = [getenv($name), $_ENV[$name] ?? null, $_SERVER[$name] ?? null];
        if ($value === null) {
            putenv($name);
            unset($_ENV[$name], $_SERVER[$name]);
        } else {
            putenv($name.'='.$value);
            $_ENV[$name] = $value;
            $_SERVER[$name] = $value;
        }
    }

    try {
        $verify();
    } finally {
        foreach ($previous as $name => [$process, $env, $server]) {
            putenv($process === false ? $name : $name.'='.$process);
            if ($env === null) {
                unset($_ENV[$name]);
            } else {
                $_ENV[$name] = $env;
            }
            if ($server === null) {
                unset($_SERVER[$name]);
            } else {
                $_SERVER[$name] = $server;
            }
        }
    }
}

it('sets the production service, storage and database defaults without shipping credentials', function (): void {
    withControlPlaneEnvironment(array_fill_keys([
        'APP_ENV', 'APP_NAME', 'APP_MAINTENANCE_DRIVER', 'APP_MAINTENANCE_STORE',
        'SESSION_SECURE_COOKIE', 'SESSION_DRIVER', 'SESSION_ENCRYPT', 'SESSION_COOKIE',
        'CACHE_STORE', 'CACHE_PREFIX', 'REDIS_PREFIX', 'DB_CONNECTION', 'DB_DATABASE',
        'DB_USERNAME', 'DB_QUEUE_RETRY_AFTER', 'QUEUE_CONNECTION', 'FILESYSTEM_DISK',
        'AWS_DEFAULT_REGION', 'AWS_ENDPOINT', 'AWS_USE_PATH_STYLE_ENDPOINT', 'AWS_BUCKET',
        'LOG_CHANNEL', 'LOG_LEVEL', 'MAIL_MAILER', 'MAIL_SCHEME', 'MAIL_HOST',
        'MAIL_PORT', 'MAIL_FROM_ADDRESS', 'MAIL_FROM_NAME', 'MAIL_USERNAME', 'MAIL_PASSWORD',
    ], null), function (): void {
        $app = require config_path('app.php');
        $session = require config_path('session.php');
        $cache = require config_path('cache.php');
        $database = require config_path('database.php');
        $queue = require config_path('queue.php');
        $filesystems = require config_path('filesystems.php');
        $logging = require config_path('logging.php');
        $mail = require config_path('mail.php');

        expect($app['name'])->toBe('Envai Teams')
            ->and($app['maintenance'])->toMatchArray(['driver' => 'cache', 'store' => 'database'])
            ->and($session['secure'])->toBeTrue()
            ->and($session['driver'])->toBe('database')
            ->and($session['encrypt'])->toBeFalse()
            ->and($session['cookie'])->toBe('envai-teams-session')
            ->and($cache['default'])->toBe('database')
            ->and($cache['prefix'])->toBe('envai-teams-cache-')
            ->and($database['redis']['options']['prefix'])->toBe('envai-teams-database-')
            ->and($database['default'])->toBe('pgsql')
            ->and($database['connections']['pgsql'])->toMatchArray(['database' => 'envai_teams', 'username' => 'envai_teams'])
            ->and($queue['default'])->toBe('database')
            ->and($queue['connections']['database']['retry_after'])->toBe(240)
            ->and($queue['connections']['protected-ocr']['retry_after'])->toBe(660)
            ->and($filesystems['default'])->toBe('s3')
            ->and($filesystems['disks']['s3'])->toMatchArray(['region' => 'eu2', 'endpoint' => 'https://eu2.contabostorage.com', 'use_path_style_endpoint' => true, 'bucket' => null])
            ->and($logging['default'])->toBe('stderr')
            ->and($logging['channels']['stderr']['level'])->toBe('info')
            ->and($mail['default'])->toBe('smtp')
            ->and($mail['mailers']['smtp'])->toMatchArray(['host' => 'smtp.resend.com', 'port' => 587, 'scheme' => 'smtp', 'username' => null, 'password' => null])
            ->and($mail['from'])->toBe(['address' => null, 'name' => 'Envai Teams']);
    });
});

it('preserves explicit production overrides and defaults local sessions to non-secure', function (): void {
    withControlPlaneEnvironment([
        'APP_ENV' => 'local',
        'APP_NAME' => 'Existing Instance',
        'SESSION_SECURE_COOKIE' => null,
        'SESSION_COOKIE' => 'existing-session',
        'CACHE_PREFIX' => 'existing-cache-',
        'REDIS_PREFIX' => 'existing-database-',
        'FILESYSTEM_DISK' => 'local',
        'AWS_ENDPOINT' => '',
        'MAIL_FROM_NAME' => null,
    ], function (): void {
        $session = require config_path('session.php');
        $cache = require config_path('cache.php');
        $database = require config_path('database.php');
        $filesystems = require config_path('filesystems.php');
        $mail = require config_path('mail.php');

        expect($session['secure'])->toBeFalse()
            ->and($session['cookie'])->toBe('existing-session')
            ->and($cache['prefix'])->toBe('existing-cache-')
            ->and($database['redis']['options']['prefix'])->toBe('existing-database-')
            ->and($filesystems['default'])->toBe('local')
            ->and($filesystems['disks']['s3']['endpoint'])->toBeNull()
            ->and($mail['from']['name'])->toBe('Existing Instance');
    });
});

it('enables ordinary support only with the deployment dependencies and leaves protected processing opt in', function (): void {
    $base = array_fill_keys([
        'WIKI_ENABLED', 'WIKI_SERVICE_TOKEN', 'WIKI_FFS_SERVICE_TOKEN', 'WIKI_FFS_API_URL',
        'FAKESYSTEM_API_URL', 'CHAT_ATTACHMENTS_ENABLED', 'CHAT_ATTACHMENTS_SERVICE_TOKEN',
        'CHAT_ATTACHMENTS_DISK', 'AWS_BUCKET', 'CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED',
        'CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED',
    ], null);
    $configured = [
        'WIKI_SERVICE_TOKEN' => 'test-wiki',
        'WIKI_FFS_SERVICE_TOKEN' => 'test-ffs',
        'FAKESYSTEM_API_URL' => 'http://fake-filesystem:8080',
        'CHAT_ATTACHMENTS_SERVICE_TOKEN' => 'test-attachments',
        'AWS_BUCKET' => 'test-bucket',
    ];
    $assert = function (bool $expected): void {
        $wiki = require config_path('wiki.php');
        $attachments = require config_path('chat_attachments.php');

        expect($wiki['enabled'])->toBe($expected)
            ->and($wiki)->not->toHaveKey('inbox_batch_size')
            ->and($attachments['enabled'])->toBe($expected)
            ->and($attachments['protected_text_enabled'])->toBeFalse()
            ->and($attachments['protected_ocr_enabled'])->toBeFalse();
    };

    withControlPlaneEnvironment($base, fn () => $assert(false));
    withControlPlaneEnvironment(array_replace($base, $configured), fn () => $assert(true));
    withControlPlaneEnvironment(array_replace($base, $configured, [
        'WIKI_ENABLED' => ' ',
        'WIKI_FFS_API_URL' => '',
        'CHAT_ATTACHMENTS_ENABLED' => ' ',
    ]), fn () => $assert(true));
    withControlPlaneEnvironment(array_replace($base, $configured, [
        'WIKI_ENABLED' => 'invalid',
        'CHAT_ATTACHMENTS_ENABLED' => 'invalid',
    ]), fn () => $assert(false));
    withControlPlaneEnvironment(array_replace($base, [
        'WIKI_ENABLED' => 'true',
        'CHAT_ATTACHMENTS_ENABLED' => 'true',
    ]), fn () => $assert(true));
    withControlPlaneEnvironment(array_replace($base, $configured, [
        'CHAT_ATTACHMENTS_DISK' => 'local',
        'AWS_BUCKET' => null,
    ]), fn () => $assert(true));
    withControlPlaneEnvironment(array_replace($base, $configured, [
        'WIKI_ENABLED' => 'false',
        'CHAT_ATTACHMENTS_ENABLED' => 'false',
    ]), fn () => $assert(false));
});

it('sets reporting and document limits independently of retained data and memory safety', function (): void {
    withControlPlaneEnvironment(array_fill_keys([
        'ENVAI_REPORTING_MAX_DAYS', 'ENVAI_REPORTING_DEFAULT_DAYS', 'ENVAI_REPORTING_PER_PAGE',
        'ENVAI_REPORTING_MAX_PER_PAGE', 'ENVAI_REPORTING_MAX_LOG_PER_PAGE',
        'ENVAI_CHAT_EVENT_RETENTION_DAYS', 'ENVAI_CHAT_CONTEXT_RETENTION_DAYS',
        'FAKESYSTEM_MAX_CONTENT_BYTES', 'FAKESYSTEM_MAX_LINES', 'FAKESYSTEM_MAX_MEMORY_CHARS',
        'FAKESYSTEM_MAX_ENTRIES', 'FAKESYSTEM_MAX_BINARY_BYTES', 'WIKI_FFS_DOCUMENT_MAX_BYTES',
        'CRON_GATEWAY_URL',
    ], null), function (): void {
        $envai = require config_path('envai.php');
        $conversion = require config_path('wiki_conversion.php');

        expect($envai['reporting'])->toBe([
            'max_days' => 365, 'default_days' => 30, 'per_page' => 100,
            'max_per_page' => 200, 'max_log_per_page' => 200,
        ])->and($envai['chats'])->toBe(['event_retention_days' => 30, 'context_retention_days' => 14])
            ->and($envai['fake_filesystem']['limits'])->toBe([
                'max_content_bytes' => 10485760, 'max_lines' => 10000, 'max_memory_chars' => 24000,
                'max_entries' => 1000, 'max_binary_bytes' => 10485760,
            ])->and($conversion['ffs_document_max_bytes'])->toBe(134217728)
            ->and($envai['crons']['gateway_url'])->toBe('http://execution-plane:8081');
    });
});
