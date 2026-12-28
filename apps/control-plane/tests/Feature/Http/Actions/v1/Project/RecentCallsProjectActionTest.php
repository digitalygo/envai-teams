<?php

declare(strict_types=1);

use App\Models\Project;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;
use Tests\Support\SettledCustomerSpendFixtures;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class, SettledCustomerSpendFixtures::class);

function recentProjectCallsUrl(Project $project): string
{
    return '/api/v1/projects/'.$project->getKey().'/recent-calls';
}

describe('Recent project calls endpoint', function (): void {
    it('returns only safe reporting fields with observed costs and token counts', function (): void {
        $user = $this->companyAdmin($this->createCompany());
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        [$observed, , $startedAt] = $this->seedInvocation($project, $workspace, $key, 'usd', '0');
        [$estimated] = $this->seedInvocation($project, $workspace, $key, 'EUR', '0.300', 'tariff_calculated', '-2 days');

        DB::table('ai_invocations')->where('id', $observed)->update([
            'resolved_model' => 'model/actual',
            'provider_request_id' => 'private-provider-request',
            'usage' => json_encode(['input_tokens' => 135, 'output_tokens' => 0, 'private_field' => 'never exposed'], JSON_THROW_ON_ERROR),
        ]);
        DB::table('usage_cost_observations')->insert([
            'id' => 'ucob_'.Str::ulid(),
            'invocation_id' => $observed,
            'observation_key' => 'later-tariff',
            'payload_hash' => hash('sha256', 'later-tariff'),
            'provenance' => 'tariff_calculated',
            'currency' => 'EUR',
            'amount' => '0.20',
            'tariff_id' => 'tariff',
            'tariff_version' => '1',
            'observed_at' => $startedAt->addMinute(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        foreach (['UNKNOWN', 'XXX'] as $currency) {
            DB::table('usage_cost_observations')->insert([
                'id' => 'ucob_'.Str::ulid(),
                'invocation_id' => $observed,
                'observation_key' => 'invalid-currency-'.$currency,
                'payload_hash' => hash('sha256', $currency),
                'provenance' => 'provider_reported',
                'currency' => $currency,
                'amount' => '1.000000000000',
                'observed_at' => $startedAt->addMinute(),
                'created_at' => now(),
                'updated_at' => now(),
            ]);
        }

        $response = $this->actingAs($user)->getJson(recentProjectCallsUrl($project))->assertOk();

        expect($response->json('data'))->toHaveCount(2)
            ->and($response->json('data.0'))->toBe([
                'id' => $observed,
                'started_at' => $startedAt->toISOString(),
                'model' => 'model/actual',
                'provider' => 'openrouter',
                'input_tokens' => 135,
                'output_tokens' => 0,
                'cost' => ['amount' => '0.000000000000', 'currency' => 'USD'],
                'cost_provenance' => 'provider_reported',
                'customer_cost' => null,
            ])
            ->and($response->json('data.1.id'))->toBe($estimated)
            ->and($response->json('data.1.model'))->toBe('model/fixture')
            ->and($response->json('data.1.input_tokens'))->toBeNull()
            ->and($response->json('data.1.output_tokens'))->toBeNull()
            ->and($response->json('data.1.cost'))->toBe(['amount' => '0.300000000000', 'currency' => 'EUR'])
            ->and($response->json('data.1.cost_provenance'))->toBe('tariff_calculated');
    });

    it('returns five newest priced calls in stable order without unsubmitted or foreign calls', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);

        $ids = [];
        for ($i = 0; $i < 6; $i++) {
            [$id] = $this->seedInvocation($project, $workspace, $key);
            $ids[] = $id;
        }

        [$unpricedId, $unpricedObservation] = $this->seedInvocation($project, $workspace, $key, day: 'today');
        DB::table('usage_cost_observations')->where('id', $unpricedObservation)->update([
            'provenance' => 'unknown',
            'amount' => null,
            'currency' => null,
        ]);
        [$unsubmitted] = $this->seedInvocation($project, $workspace, $key, day: 'today');
        DB::table('ai_invocations')->where('id', $unsubmitted)->update([
            'status' => 'cancelled',
            'error_code' => 'provider_not_submitted',
        ]);
        $other = $this->createProject($this->createCompany());
        [$otherKey] = $this->projectKey($other);
        [$otherWorkspace] = $this->conversation($other);
        [$foreignId] = $this->seedInvocation($other, $otherWorkspace, $otherKey, day: 'today');

        rsort($ids, SORT_STRING);
        $response = $this->actingAs($user)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->getJson(recentProjectCallsUrl($project))
            ->assertOk()
            ->assertJsonMissing(['id' => $unpricedId])
            ->assertJsonMissing(['id' => $unsubmitted])
            ->assertJsonMissing(['id' => $foreignId]);

        expect(array_column($response->json('data'), 'id'))->toBe(array_slice($ids, 0, 5));
    });

    it('shows only settled customer spend and includes settled calls without supplier pricing', function (): void {
        $user = $this->companyAdmin($this->createCompany());
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        [$paid, $observation] = $this->seedInvocation($project, $workspace, $key, 'USD', '3', day: 'today');
        [$free] = $this->seedInvocation($project, $workspace, $key, 'USD', '7', day: '-1 day');
        [$unsettled] = $this->seedInvocation($project, $workspace, $key, 'EUR', '5', day: '-2 days');
        DB::table('usage_cost_observations')->where('id', $observation)->update([
            'provenance' => 'unknown', 'currency' => null, 'amount' => null,
        ]);
        $this->recordCustomerSettlement($project, $key, $paid, '4.000000000001');
        $this->recordCustomerSettlement($project, $key, $free, '0.000000000000');
        $this->recordCustomerSettlement($project, $key, $unsettled, null);

        $data = $this->actingAs($user)->getJson(recentProjectCallsUrl($project))->assertOk()->json('data');

        expect(array_column($data, 'id'))->toBe([$paid, $free, $unsettled])
            ->and($data[0]['cost'])->toBeNull()
            ->and($data[0]['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '4.000000000001'])
            ->and($data[1]['cost'])->toBe(['amount' => '7.000000000000', 'currency' => 'USD'])
            ->and($data[1]['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '0.000000000000'])
            ->and($data[2]['customer_cost'])->toBeNull();
    });

    it('rejects anonymous and project-key requests', function (): void {
        $project = $this->createProject($this->createCompany());
        [, $token] = $this->projectKey($project);

        $this->getJson(recentProjectCallsUrl($project))->assertUnauthorized();
        $this->withToken($token)->getJson(recentProjectCallsUrl($project))->assertUnauthorized();
    });

    it('hides the project from a human without membership', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);

        $this->actingAs($this->companyUser($company))->getJson(recentProjectCallsUrl($project))->assertNotFound();
    });

    it('handles an unpriced project without inventing calls', function (): void {
        $user = $this->companyAdmin($this->createCompany());
        $project = $this->projectFor($user);

        $this->actingAs($user)->getJson(recentProjectCallsUrl($project))
            ->assertOk()
            ->assertExactJson(['data' => []]);
    });
});
