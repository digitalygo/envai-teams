<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Exceptions\ProviderConfigurationException;
use App\Services\AI\ProviderReadinessService;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Routing\RoutingCandidateData;
use App\Services\AI\Routing\RoutingDecisionData;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Log;

function readinessDecision(string $provider, array $fallbackProviders = []): RoutingDecisionData
{
    $fallbacks = array_map(
        fn (string $fallback): RoutingCandidateData => new RoutingCandidateData(
            concreteModel: $fallback.'/fixture/model',
            provider: $fallback,
            canonicalModel: 'fixture/model',
            providerDriverClass: 'FixtureProviderDriver',
            modelDriverClass: 'FixtureModelDriver',
        ),
        $fallbackProviders,
    );

    return new RoutingDecisionData(
        concreteModel: $provider.'/fixture/model',
        provider: $provider,
        canonicalModel: 'fixture/model',
        providerDriverClass: 'FixtureProviderDriver',
        modelDriverClass: 'FixtureModelDriver',
        score: 1.0,
        snapshot: null,
        fallbackChain: $fallbackProviders === [] ? [] : $fallbacks,
        strategy: 'fixture',
    );
}

it('accepts configured providers and their required webhook bindings', function (string $provider): void {
    app(ProviderReadinessService::class)->assertReady($provider);

    expect(true)->toBeTrue();
})->with([
    'openai',
    'vertex',
    'replicate',
    'fal',
    'black-forest-labs',
    'recraft',
    'byteplus',
]);

it('rejects a provider when its api credential is missing', function (): void {
    config()->set('services.openai.api_key', null);

    expect(fn (): mixed => app(ProviderReadinessService::class)->assertReady('openai'))
        ->toThrow(ProviderConfigurationException::class, 'Image generation is temporarily unavailable because its provider is not configured.');
});

it('rejects asynchronous providers when their webhook binding is missing', function (string $provider, string $configurationKey): void {
    config()->set($configurationKey, null);

    try {
        app(ProviderReadinessService::class)->assertReady($provider);
    } catch (ProviderConfigurationException $exception) {
        expect($exception->provider)->toBe($provider)
            ->and($exception->issues)->toContain('missing_webhook_secret')
            ->and($exception->getMessage())->not->toContain($configurationKey);

        return;
    }

    throw new RuntimeException('Expected a ProviderConfigurationException.');
})->with([
    ['replicate', 'services.replicate.webhook_secret'],
    ['fal', 'services.fal.webhook.expected_user_id'],
    ['black-forest-labs', 'services.black_forest_labs.webhook_secret'],
]);

it('rejects an unknown provider key', function (): void {
    try {
        app(ProviderReadinessService::class)->assertReady('missing-provider');
    } catch (ProviderConfigurationException $exception) {
        expect($exception->provider)->toBe('missing-provider')
            ->and($exception->issues)->toBe(['unknown_provider']);

        return;
    }

    throw new RuntimeException('Expected a ProviderConfigurationException.');
});

it('rejects an invalid provider base url', function (): void {
    config()->set('services.recraft.base_url', 'not-a-url');

    expect(fn (): mixed => app(ProviderReadinessService::class)->assertReady('recraft'))
        ->toThrow(ProviderConfigurationException::class);
});

it('rejects an invalid webhook callback url', function (): void {
    config()->set('app.url', null);

    try {
        app(ProviderReadinessService::class)->assertReady('fal');
    } catch (ProviderConfigurationException $exception) {
        expect($exception->issues)->toContain('invalid_webhook_url');

        return;
    }

    throw new RuntimeException('Expected a ProviderConfigurationException.');
});

it('rejects the entire authorized chain when a fallback provider is not configured', function (): void {
    config()->set('services.replicate.api_token', null);

    try {
        app(ProviderReadinessService::class)->assertChainReady(readinessDecision('openai', ['replicate']));
    } catch (ProviderConfigurationException $exception) {
        expect($exception->provider)->toBe('replicate')
            ->and($exception->issues)->toContain('missing_api_credential');

        return;
    }

    throw new RuntimeException('Expected a ProviderConfigurationException.');
});

it('enforces readiness at every executable provider transport boundary', function (string $model, string $configurationKey): void {
    Http::fake();
    config()->set($configurationKey, null);
    $pair = app(ProviderRegistry::class)->resolveConcrete($model);

    expect(fn () => $pair->providerDriver->submit(new ImageGenerationRequestRecord, $pair->modelDriver, []))
        ->toThrow(ProviderConfigurationException::class);

    Http::assertNothingSent();
})->with([
    ['replicate/google/nano-banana-2', 'services.replicate.api_token'],
    ['vertex/google/nano-banana-2', 'services.vertex.api_key'],
    ['fal/google/nano-banana-2', 'services.fal.api_key'],
    ['openai/openai/gpt-image-2', 'services.openai.api_key'],
    ['black-forest-labs/flux/flux-2-pro', 'services.black_forest_labs.api_key'],
    ['recraft/recraft-ai/recraft-v4.1', 'services.recraft.api_key'],
    ['byteplus/seedream/seedream-5-0-lite', 'services.byteplus.api_key'],
]);

it('does not log provider credentials when readiness fails', function (): void {
    Log::spy();
    $secret = 'super-secret-provider-credential';
    config()->set('services.openai.api_key', $secret);
    config()->set('services.openai.base_url', 'not-a-url');

    try {
        app(ProviderReadinessService::class)->assertReady('openai');
    } catch (ProviderConfigurationException) {
    }

    Log::shouldHaveReceived('warning')->once()->withArgs(
        fn (string $message, array $context): bool => ! str_contains($message, $secret)
            && ! str_contains((string) json_encode($context), $secret),
    );
});
