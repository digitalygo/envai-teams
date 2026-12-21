<?php

declare(strict_types=1);

describe('model catalog sync config', function (): void {
    it('resolves the bounded timeout, retry and anomaly defaults', function (): void {
        putenv('ENVAI_MODEL_CATALOG_CONNECT_TIMEOUT');
        putenv('ENVAI_MODEL_CATALOG_TIMEOUT');
        putenv('ENVAI_MODEL_CATALOG_MAX_ATTEMPTS');
        putenv('ENVAI_MODEL_CATALOG_RETRY_DELAY_MS');
        putenv('ENVAI_MODEL_CATALOG_MAX_RETRY_AFTER');
        putenv('ENVAI_MODEL_CATALOG_PAGE_SIZE');
        putenv('ENVAI_MODEL_CATALOG_MAX_PAGES');
        putenv('ENVAI_MODEL_CATALOG_SHRINK_PERCENT');
        putenv('ENVAI_MODEL_CATALOG_LOCK_KEY');
        putenv('ENVAI_MODEL_CATALOG_LOCK_SECONDS');

        $resolved = require config_path('envai.php');

        expect($resolved['model_catalog']['repository'])->toBe('digitalygo/envai-teams-models')
            ->and($resolved['model_catalog']['ref'])->toBe('main')
            ->and($resolved['model_catalog']['connect_timeout_seconds'])->toBe(30)
            ->and($resolved['model_catalog']['timeout_seconds'])->toBe(30)
            ->and($resolved['model_catalog']['max_attempts'])->toBe(3)
            ->and($resolved['model_catalog']['retry_delay_milliseconds'])->toBe(1000)
            ->and($resolved['model_catalog']['max_retry_after_seconds'])->toBe(30)
            ->and($resolved['model_catalog']['page_size'])->toBe(500)
            ->and($resolved['model_catalog']['max_pages'])->toBe(50)
            ->and($resolved['model_catalog']['shrink_threshold_percent'])->toBe(95)
            ->and($resolved['model_catalog']['lock_key'])->toBe('envai:model-catalog:openrouter-sync')
            ->and($resolved['model_catalog']['lock_seconds'])->toBe(900);
    });

    it('defaults the openrouter service base url and exposes the key', function (): void {
        putenv('OPENROUTER_BASE_URL');
        unset($_ENV['OPENROUTER_BASE_URL'], $_SERVER['OPENROUTER_BASE_URL']);

        $resolved = require config_path('services.php');

        expect($resolved['openrouter'])->toHaveKey('api_key')
            ->and($resolved['openrouter']['base_url'])->toBe('https://openrouter.ai/api/v1');
    });
});
