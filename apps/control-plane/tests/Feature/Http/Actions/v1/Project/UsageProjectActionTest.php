<?php

declare(strict_types=1);

use App\Models\ApiKey;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;
use Tests\Support\SettledCustomerSpendFixtures;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class, SettledCustomerSpendFixtures::class);

function insertUnpricedInvocation($project, $workspace, ApiKey $key, string $day = '-1 day', array $attributes = []): string
{
    $id = 'ainv_'.Str::ulid();

    DB::table('ai_invocations')->insert(array_replace([
        'id' => $id,
        'attempt_id' => 'iat_'.$id,
        'logical_request_id' => 'lr_'.$id,
        'project_id' => $project->getKey(),
        'api_key_id' => $key->getKey(),
        'workspace_id' => $workspace->getKey(),
        'origin_type' => 'turn',
        'origin_id' => 'cmpl_unpriced',
        'purpose' => 'orchestrator',
        'provider' => 'openrouter',
        'provider_account' => 'fixture',
        'requested_model' => 'model/fixture',
        'status' => 'completed',
        'started_at' => CarbonImmutable::parse($day),
        'created_at' => CarbonImmutable::parse($day),
        'updated_at' => CarbonImmutable::parse($day),
    ], $attributes));

    return $id;
}

function insertNotSubmittedInvocation($project, $workspace, ApiKey $key): void
{
    $id = 'ainv_'.Str::ulid();

    DB::table('ai_invocations')->insert([
        'id' => $id,
        'attempt_id' => 'iat_'.$id,
        'logical_request_id' => 'lr_'.$id,
        'project_id' => $project->getKey(),
        'api_key_id' => $key->getKey(),
        'workspace_id' => $workspace->getKey(),
        'origin_type' => 'turn',
        'origin_id' => 'cmpl_not_submitted',
        'purpose' => 'orchestrator',
        'provider' => 'openrouter',
        'provider_account' => 'fixture',
        'requested_model' => 'model/fixture',
        'status' => 'cancelled',
        'error_code' => 'provider_not_submitted',
        'started_at' => now(),
        'finished_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

describe('Project usage endpoint', function (): void {
    it('returns exact decimals per currency without double counting completions', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $this->seedInvocation($project, $workspace, $key, 'USD', '1.250000000000');
        $this->seedInvocation($project, $workspace, $key, 'EUR', '0.100000000000', 'tariff_calculated');
        insertUnpricedInvocation($project, $workspace, $key);
        insertNotSubmittedInvocation($project, $workspace, $key);
        $this->seedCompletion($project, $workspace, $chat, $key);

        $response = $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage?from='.now()->subDays(2)->toDateString().'&to='.now()->toDateString());

        $response->assertOk();

        $today = collect($response->json('data'))->firstWhere('date', now()->toDateString());
        $yesterday = collect($response->json('data'))->firstWhere('date', now()->subDay()->toDateString());

        expect($response->json('meta.total'))->toBe(3)
            ->and($today['invocation_count'])->toBe(0)
            ->and($today['not_submitted_invocations'])->toBe(1)
            ->and($today['totals'])->toBe([])
            ->and($yesterday['totals'])->toBe([
                ['currency' => 'EUR', 'amount' => '0.100000000000'],
                ['currency' => 'USD', 'amount' => '1.250000000000'],
            ])
            ->and($yesterday['unknown_invocations'])->toBe(1)
            ->and($yesterday['completion_count'])->toBe(1);
    });

    it('excludes pre-provider billing refusals without hiding real calls with incomplete reports', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $day = now()->subDay()->toDateString();
        $denied = insertUnpricedInvocation($project, $workspace, $key, $day, [
            'status' => 'failed',
            'error_code' => 'billing_denied',
        ]);
        DB::table('usage_cost_observations')->insert([
            'id' => 'ucob_'.Str::ulid(),
            'invocation_id' => $denied,
            'observation_key' => 'response',
            'payload_hash' => hash('sha256', $denied),
            'provenance' => 'unknown',
            'reason' => 'provider_cost_missing',
            'observed_at' => $day,
            'created_at' => $day,
            'updated_at' => $day,
        ]);
        insertUnpricedInvocation($project, $workspace, $key, $day, [
            'status' => 'outcome_unknown',
            'error_code' => 'provider_outcome_unknown',
        ]);
        insertUnpricedInvocation($project, $workspace, $key, $day, [
            'status' => 'failed',
            'error_code' => 'billing_denied',
            'provider_request_id' => 'provider-issued-request-id',
        ]);
        insertUnpricedInvocation($project, $workspace, $key, $day, ['status' => 'cancelled']);
        [$priced] = $this->seedInvocation($project, $workspace, $key, 'USD', '0.012345678901', 'provider_reported', $day);
        DB::table('ai_invocations')->where('id', $priced)->update([
            'status' => 'failed',
            'error_code' => 'billing_denied',
        ]);

        $row = $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage?from='.$day.'&to='.$day)
            ->assertOk()
            ->json('data.0');

        expect($row['invocation_count'])->toBe(4)
            ->and($row['unknown_invocations'])->toBe(3)
            ->and($row['not_submitted_invocations'])->toBe(1)
            ->and($row['totals'])->toBe([['currency' => 'USD', 'amount' => '0.012345678901']])
            ->and($row['by_api_key'][0]['invocation_count'])->toBe(4)
            ->and($row['by_api_key'][0]['not_submitted_invocations'])->toBe(1);
    });

    it('separates media aggregate money from the unknown currency bucket', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $day = now()->subDay()->toDateString();

        DB::table('media_billing_aggregates')->insert([
            ['id' => 'mba_'.Str::ulid(), 'project_id' => $project->getKey(), 'api_key_id' => $key->getKey(), 'admission_day' => $day, 'currency' => 'USD', 'cost_category' => 'image_generation', 'priced_total' => '2.500000000000', 'priced_observations' => 2, 'unknown_observations' => 1, 'created_at' => now(), 'updated_at' => now()],
            ['id' => 'mba_'.Str::ulid(), 'project_id' => $project->getKey(), 'api_key_id' => $key->getKey(), 'admission_day' => $day, 'currency' => 'XXX', 'cost_category' => 'image_generation', 'priced_total' => '4.000000000000', 'priced_observations' => 1, 'unknown_observations' => 0, 'created_at' => now(), 'updated_at' => now()],
        ]);

        $response = $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage?from='.$day.'&to='.$day);

        $row = $response->assertOk()->json('data.0');

        expect($row['media']['totals'])->toBe([['currency' => 'USD', 'amount' => '2.500000000000']])
            ->and($row['media']['unknown_currency_observations'])->toBe(1)
            ->and($row['media']['unknown_observations'])->toBe(1);
    });

    it('reports exact settled EUR separately for AI and media and keeps unconfirmed spend unknown', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$otherKey] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        [$paid] = $this->seedInvocation($project, $workspace, $key, 'USD', '18', day: 'today');
        [$otherPaid] = $this->seedInvocation($project, $workspace, $otherKey, 'EUR', '61', day: 'today');
        [$free] = $this->seedInvocation($project, $workspace, $key, 'USD', '92', day: 'yesterday');
        [$unsettled] = $this->seedInvocation($project, $workspace, $key, 'EUR', '73', day: '-2 days');
        $this->recordCustomerSettlement($project, $key, $paid, '1.000000000001');
        $this->recordCustomerSettlement($project, $otherKey, $otherPaid, '2.000000000002');
        $this->recordCustomerSettlement($project, $key, $free, '0.000000000000');
        $this->recordCustomerSettlement($project, $key, $unsettled, null);
        $today = now()->toDateString();
        $yesterday = now()->subDay()->toDateString();
        $before = now()->subDays(2)->toDateString();
        $this->recordCustomerMediaAggregate($project, $key, $today, '9.000000000003', 1);
        $this->recordCustomerMediaAggregate($project, $otherKey, $today, '8.000000000004', 1);
        $this->recordCustomerMediaAggregate($project, $key, $yesterday, '0.000000000000', 1);
        $this->recordCustomerMediaAggregate($project, $key, $before, '0.000000000000', 0);

        $url = '/api/v1/projects/'.$project->getKey().'/usage?from='.$before.'&to='.$today;
        $days = collect($this->withToken($token)->getJson($url)->assertOk()->json('data'))->keyBy('date');

        expect($days[$today]['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '3.000000000003'])
            ->and($days[$today]['media']['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '17.000000000007'])
            ->and($days[$today]['totals'])->toBe([
                ['currency' => 'EUR', 'amount' => '61.000000000000'],
                ['currency' => 'USD', 'amount' => '18.000000000000'],
            ])
            ->and($days[$yesterday]['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '0.000000000000'])
            ->and($days[$yesterday]['media']['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '0.000000000000'])
            ->and($days[$before]['customer_cost'])->toBeNull()
            ->and($days[$before]['media']['customer_cost'])->toBeNull();

        $filtered = collect($this->withToken($token)->getJson($url.'&api_key_id='.$key->getKey())->assertOk()->json('data'))->keyBy('date');

        expect($filtered[$today]['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '1.000000000001'])
            ->and($filtered[$today]['media']['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '9.000000000003']);
    });

    it('reports exact known provider cost in EUR independent of customer charges', function (): void {
        config(['billing.enabled' => false]);
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $day = now()->toDateString();
        $this->seedInvocation($project, $workspace, $key, 'USD', '0.000000000001', day: $day);
        $this->seedInvocation($project, $workspace, $key, 'EUR', '0.000000000001', day: $day);
        $this->seedInvocation($project, $workspace, $key, 'USD', '9', 'tariff_calculated', $day);

        $this->withToken($token)->getJson('/api/v1/projects/'.$project->getKey().'/usage?from='.$day.'&to='.$day)
            ->assertOk()->assertJsonPath('data.0.provider_cost.amount', '0.000000000002')
            ->assertJsonPath('data.0.provider_cost.currency', 'EUR')
            ->assertJsonPath('data.0.customer_cost', null);
    });

    it('filters by an authorized api key and hides a key of another project', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [, $token] = $this->projectKey($project, null, 'first');
        [$secondKey] = $this->projectKey($project, null, 'second');
        $otherProject = $this->createProject($company);
        [$otherKey] = $this->projectKey($otherProject);
        [$workspace] = $this->conversation($project);
        $this->seedInvocation($project, $workspace, $secondKey);

        $filtered = $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage?api_key_id='.$secondKey->getKey())
            ->assertOk();

        $row = collect($filtered->json('data'))->firstWhere('date', now()->subDay()->toDateString());

        expect($row['by_api_key'][0]['api_key_id'])->toBe($secondKey->getKey());

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage?api_key_id='.$otherKey->getKey())
            ->assertNotFound();
    });

    it('rejects inverted and oversized windows plus an unsupported range format', function (string $query): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, $token] = $this->projectKey($project);

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage?'.$query)
            ->assertStatus(422);
    })->with([
        'inverted' => ['from=2026-10-20&to=2026-10-01'],
        'too long' => ['from=2025-01-01&to=2026-01-01'],
        'bad format' => ['from=20-10-2026'],
        'zero page' => ['page=0'],
    ]);

    it('lets an assigned company user read the project usage', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);

        $this->actingAs($user)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage')
            ->assertOk();
    });

    it('hides the usage from a company user without a project assignment', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);

        $this->actingAs($user)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage')
            ->assertNotFound();
    });

    it('rejects a key of another project trying to read this project usage', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $other = $this->createProject($company);
        [, $otherToken] = $this->projectKey($other);

        $this->withToken($otherToken)
            ->getJson('/api/v1/projects/'.$project->getKey().'/usage')
            ->assertNotFound();
    });
});
