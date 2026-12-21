<?php

declare(strict_types=1);

use App\Models\LlmModel;
use App\Models\User;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;

beforeEach(function (): void {
    config()->set('cache.default', 'array');
    Cache::flush();
    Http::preventStrayRequests();
});

it('uses public data only, respects catalog restrictions and omits unavailable metrics', function (): void {
    LlmModel::factory()->create(['id' => 'vendor/test', 'catalog_metadata' => ['routing_only' => ['lab']]]);
    Http::fake([
        'https://openrouter.ai/api/v1/models/vendor/test/endpoints' => Http::response(['data' => [
            'id' => 'vendor/test',
            'endpoints' => [
                ['tag' => 'lab/zdr', 'name' => 'Example', 'provider_name' => 'Lab', 'latency_last_30m' => ['p50' => 0.3],
                    'throughput_last_30m' => ['p50' => 42], 'uptime_last_30m' => 100, 'ignored' => 'private'],
                ['tag' => 'lab/flex', 'name' => 'Flex', 'provider_name' => 'Lab'],
                ['tag' => 'lab/zdr-2', 'name' => 'Other ZDR', 'provider_name' => 'Lab', 'uptime_last_30m' => 101],
                ['tag' => 'other', 'name' => 'Other', 'provider_name' => 'Other'],
            ],
        ]]),
    ]);

    $this->getJson('/api/v1/models/vendor/test/endpoints')->assertUnauthorized();
    Http::assertNothingSent();

    $this->actingAs(User::factory()->create());
    $this->getJson('/api/v1/models/vendor/missing/endpoints')->assertNotFound();
    $this->getJson('/api/v1/models/vendor/test/endpoints')->assertOk()
        ->assertJsonCount(2, 'openrouter_endpoints')
        ->assertJsonPath('openrouter_endpoints.0.tag', 'lab/zdr')
        ->assertJsonPath('openrouter_endpoints.0.latency_p50_seconds', 0.3)
        ->assertJsonPath('openrouter_endpoints.0.throughput_p50_tokens_per_second', 42)
        ->assertJsonPath('openrouter_endpoints.0.uptime_percentage', 100)
        ->assertJsonMissingPath('openrouter_endpoints.0.ignored')
        ->assertJsonMissingPath('openrouter_endpoints.0.service_tier')
        ->assertJsonPath('openrouter_endpoints.1.latency_p50_seconds', null)
        ->assertJsonPath('openrouter_endpoints.1.uptime_percentage', null);
    $this->getJson('/api/v1/models/vendor/test/endpoints')->assertOk();
    Http::assertSentCount(1);
    Http::assertSent(fn (Request $request): bool => ! $request->hasHeader('Authorization'));
});

it('fails softly when the upstream inventory is unavailable', function (): void {
    LlmModel::factory()->create(['id' => 'vendor/test']);
    Http::fake(['https://openrouter.ai/api/v1/models/vendor/test/endpoints' => Http::response([], 503)]);
    $this->actingAs(User::factory()->create())
        ->getJson('/api/v1/models/vendor/test/endpoints')
        ->assertOk()->assertExactJson(['openrouter_endpoints' => null]);
});
