<?php

declare(strict_types=1);

use App\Models\LlmModel;
use App\Models\User;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingMedianFixtures;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, BillingFixtures::class, BillingMedianFixtures::class);

it('only lists actual serving providers for completed measured project calls', function (): void {
    $tenant = $this->billingMedianTenant();
    $other = $this->billingMedianTenant();
    [, $token] = $this->projectKey($tenant['project']);
    $model = LlmModel::factory()->create(['id' => 'vendor/with-serving-providers']);
    $record = function (array $scope, string $name, string $status = 'completed', bool $stale = false, ?string $requestId = 'known-id') use ($model): void {
        $this->billingMedianInvocation($scope, $model->getKey(), [
            'provider' => 'openrouter',
            'status' => $status,
            'observations' => [],
        ])->update([
            'metadata' => ['serving_provider' => $name],
            'provider_request_id' => $requestId,
            'finished_at' => $stale ? now()->subDays(31) : now()->subHour(),
        ]);
    };
    $record($tenant, 'Mistral');
    $record($tenant, 'mistral');
    $record($tenant, 'Other Provider');
    $record($tenant, 'Open Router');
    $record($tenant, 'https://not-a-provider');
    $record($tenant, 'Old', stale: true);
    $record($tenant, 'Failed', status: 'failed');
    $record($tenant, 'No Request', requestId: null);
    $record($other, 'Other Project');

    $index = LlmModel::query()->chatAvailable()->where('id', '<>', LlmModel::SYSTEM_SUMMARY_MODEL)->orderBy('id')->pluck('id')->search($model->getKey());
    expect($index)->not->toBeFalse();
    $path = "data.$index.observed_providers";
    $response = $this->withToken($token)->getJson('/api/v1/models')->assertOk()->assertJsonCount(2, $path);
    expect(array_map(strtolower(...), $response->json($path)))->toEqualCanonicalizing(['mistral', 'other provider']);
});

it('does not expose observed provider names without a project context', function (): void {
    $tenant = $this->billingMedianTenant();
    $model = LlmModel::factory()->create(['id' => 'vendor/synthetic-provider']);
    $this->billingMedianInvocation($tenant, $model->getKey(), ['observations' => []])->update([
        'metadata' => ['serving_provider' => 'Provider Fixture'],
        'provider_request_id' => 'known-id',
        'finished_at' => now()->subHour(),
    ]);

    $this->actingAs(User::factory()->create())->getJson('/api/v1/models')
        ->assertOk()->assertDontSee('Provider Fixture');
});
