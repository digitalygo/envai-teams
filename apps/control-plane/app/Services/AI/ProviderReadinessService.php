<?php

declare(strict_types=1);

namespace App\Services\AI;

use App\Services\AI\Exceptions\ProviderConfigurationException;
use App\Services\AI\Routing\RoutingDecisionData;

final class ProviderReadinessService
{
    private const array PROVIDER_CONFIGURATION = [
        'replicate' => [
            'credential' => 'services.replicate.api_token',
            'webhook_secret' => 'services.replicate.webhook_secret',
            'base_url' => 'services.replicate.base_url',
            'callback_url' => true,
        ],
        'vertex' => [
            'credential' => 'services.vertex.api_key',
        ],
        'fal' => [
            'credential' => 'services.fal.api_key',
            'webhook_secret' => 'services.fal.webhook.expected_user_id',
            'base_url' => 'services.fal.base_url',
            'callback_url' => true,
        ],
        'openai' => [
            'credential' => 'services.openai.api_key',
            'base_url' => 'services.openai.base_url',
        ],
        'black-forest-labs' => [
            'credential' => 'services.black_forest_labs.api_key',
            'webhook_secret' => 'services.black_forest_labs.webhook_secret',
            'base_url' => 'services.black_forest_labs.base_url',
            'callback_url' => true,
        ],
        'recraft' => [
            'credential' => 'services.recraft.api_key',
            'base_url' => 'services.recraft.base_url',
        ],
        'byteplus' => [
            'credential' => 'services.byteplus.api_key',
            'base_url' => 'services.byteplus.base_url',
        ],
    ];

    public function assertChainReady(RoutingDecisionData $decision): void
    {
        $providers = [$decision->provider];

        foreach ($decision->fallbackChain as $candidate) {
            $providers[] = $candidate->provider;
        }

        foreach (array_values(array_unique($providers)) as $provider) {
            $this->assertReady($provider);
        }
    }

    public function assertReady(string $provider): void
    {
        $issues = $this->issues($provider);

        if ($issues === []) {
            return;
        }

        logger()->warning('Image provider configuration is incomplete', [
            'provider' => $provider,
            'issues' => $issues,
        ]);

        throw new ProviderConfigurationException($provider, $issues);
    }

    public function issues(string $provider): array
    {
        $configuration = self::PROVIDER_CONFIGURATION[$provider] ?? null;

        if ($configuration === null) {
            return ['unknown_provider'];
        }

        $issues = [];

        $credential = config($configuration['credential']);
        if (! $this->configuredString($credential)) {
            $issues[] = 'missing_api_credential';
        }

        $webhookSecretKey = $configuration['webhook_secret'] ?? null;
        if (is_string($webhookSecretKey)) {
            $webhookSecret = config($webhookSecretKey);
            if (! $this->configuredString($webhookSecret)) {
                $issues[] = 'missing_webhook_secret';
            }
        }

        $baseUrlKey = $configuration['base_url'] ?? null;
        if (is_string($baseUrlKey)) {
            $baseUrl = config($baseUrlKey);
            if (! $this->validHttpUrl($baseUrl)) {
                $issues[] = 'invalid_base_url';
            }
        }

        if (($configuration['callback_url'] ?? false) === true) {
            $callbackUrl = config('app.url');
            if (! $this->validHttpUrl($callbackUrl)) {
                $issues[] = 'invalid_webhook_url';
            }
        }

        return $issues;
    }

    private function configuredString(mixed $value): bool
    {
        return is_string($value) && trim($value) !== '' && $value !== '0';
    }

    private function validHttpUrl(mixed $value): bool
    {
        if (! $this->configuredString($value) || filter_var($value, FILTER_VALIDATE_URL) === false) {
            return false;
        }

        return in_array(parse_url($value, PHP_URL_SCHEME), ['http', 'https'], true);
    }
}
