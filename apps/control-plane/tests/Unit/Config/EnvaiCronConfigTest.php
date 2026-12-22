<?php

declare(strict_types=1);

describe('envai cron service config', function (): void {
    it('resolves the bounded scheduling, retry and prompt defaults', function (): void {
        $environment = [
            'CHAT_CRON_MAX_DURATION_DAYS',
            'CRON_GATEWAY_URL',
            'ENVAI_CRON_SERVICE_SECRET',
            'CHAT_CRON_TERMINAL_RETENTION_DAYS',
        ];

        foreach ($environment as $name) {
            putenv($name);
            unset($_ENV[$name], $_SERVER[$name]);
        }

        $resolved = require config_path('envai.php');
        $crons = $resolved['crons'];

        expect($crons['max_duration_days'])->toBe(30)
            ->and($crons['gateway_url'])->toBe('http://execution-plane:8081')
            ->and($crons['service_secret'])->toBeNull()
            ->and($crons['body_limit_bytes'])->toBe(131072)
            ->and($crons['signature_skew_seconds'])->toBe(60)
            ->and($crons['nonce_ttl_seconds'])->toBe(120)
            ->and($crons['http_timeout_seconds'])->toBe(5)
            ->and($crons['delivery_lease_seconds'])->toBe(120)
            ->and($crons['delivery_retry_delays'])->toBe([15, 30, 60])
            ->and($crons['admission_grace_seconds'])->toBe(300)
            ->and($crons['terminal_retention_days'])->toBe(30)
            ->and($crons['prompt_max_characters'])->toBe(16000)
            ->and($crons['prompt_max_bytes'])->toBe(65536)
            ->and($crons['scan_slot_batch_size'])->toBe(50)
            ->and($crons['dispatch_batch_size'])->toBe(200);
    });

    it('reads the service secret and retention override from the environment', function (): void {
        putenv('ENVAI_CRON_SERVICE_SECRET=envai-cron-env-secret-0123456789abcdef');
        putenv('CHAT_CRON_TERMINAL_RETENTION_DAYS=7');
        $_ENV['ENVAI_CRON_SERVICE_SECRET'] = 'envai-cron-env-secret-0123456789abcdef';
        $_ENV['CHAT_CRON_TERMINAL_RETENTION_DAYS'] = '7';
        $_SERVER['ENVAI_CRON_SERVICE_SECRET'] = 'envai-cron-env-secret-0123456789abcdef';
        $_SERVER['CHAT_CRON_TERMINAL_RETENTION_DAYS'] = '7';

        try {
            $resolved = require config_path('envai.php');

            expect($resolved['crons']['service_secret'])->toBe('envai-cron-env-secret-0123456789abcdef')
                ->and($resolved['crons']['terminal_retention_days'])->toBe(7);
        } finally {
            putenv('ENVAI_CRON_SERVICE_SECRET');
            putenv('CHAT_CRON_TERMINAL_RETENTION_DAYS');
            unset(
                $_ENV['ENVAI_CRON_SERVICE_SECRET'],
                $_ENV['CHAT_CRON_TERMINAL_RETENTION_DAYS'],
                $_SERVER['ENVAI_CRON_SERVICE_SECRET'],
                $_SERVER['CHAT_CRON_TERMINAL_RETENTION_DAYS'],
            );
        }
    });
});
