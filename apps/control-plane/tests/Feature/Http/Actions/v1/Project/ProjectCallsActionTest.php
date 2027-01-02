<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\Project;
use Illuminate\Support\Facades\DB;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

function projectCallsUrl(Project $project, array $query = []): string
{
    return '/api/v1/projects/'.$project->getKey().'/calls'.($query === [] ? '' : '?'.http_build_query($query));
}

describe('Project call history', function (): void {
    it('keeps known zero apart from unavailable cost and excludes requests that never reached the provider', function (): void {
        $user = $this->companyAdmin($this->createCompany());
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        [$zero] = $this->seedInvocation($project, $workspace, $key, amount: '0');
        [$unknown, $obs] = $this->seedInvocation($project, $workspace, $key);
        DB::table('usage_cost_observations')->where('id', $obs)->delete();
        DB::table('ai_invocations')->where('id', $unknown)->update([
            'status' => 'failed', 'error_code' => 'http_503', 'provider_request_id' => 'private',
            'metadata' => json_encode(['private' => 'not-in-history'], JSON_THROW_ON_ERROR),
        ]);
        [$notSent, $deniedObs] = $this->seedInvocation($project, $workspace, $key);
        DB::table('usage_cost_observations')->where('id', $deniedObs)->delete();
        DB::table('ai_invocations')->where('id', $notSent)->update([
            'status' => 'failed', 'error_code' => 'billing_denied',
            'metadata' => json_encode(['billing_denied_before_submission' => true], JSON_THROW_ON_ERROR),
        ]);
        $items = $this->actingAs($user)->getJson(projectCallsUrl($project))->assertOk()
            ->assertJsonMissing(['id' => $notSent])
            ->assertJsonMissingPath('data.0.provider_request_id')
            ->assertJsonMissingPath('data.0.metadata')
            ->json('data');
        $rows = collect($items)->keyBy('id');
        expect($rows)->toHaveCount(2)
            ->and($rows[$zero]['cost'])->toBe(['amount' => '0.000000000000', 'currency' => 'USD'])
            ->and($rows[$zero]['duration_ms'])->toBe(1000)
            ->and($rows[$unknown]['cost'])->toBeNull()
            ->and($rows[$unknown]['status'])->toBe('failed')
            ->and($rows[$unknown]['error_code'])->toBe('http_503');
    });

    it('uses a stable cursor when all timestamps are equal without repeating ids', function (): void {
        $user = $this->companyAdmin($this->createCompany());
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $ids = [];
        for ($i = 0; $i < 33; $i++) {
            [$ids[]] = $this->seedInvocation($project, $workspace, $key);
        }
        rsort($ids, SORT_STRING);

        $page1 = $this->actingAs($user)->getJson(projectCallsUrl($project))->assertOk()->json();
        expect(array_column($page1['data'], 'id'))->toBe(array_slice($ids, 0, 30))
            ->and($page1['next_cursor'])->toBeString();
        $page2 = $this->getJson(projectCallsUrl($project, ['cursor' => $page1['next_cursor']]))->assertOk()->json();
        expect(array_column($page2['data'], 'id'))->toBe(array_slice($ids, 30))
            ->and($page2['next_cursor'])->toBeNull();
        $this->getJson(projectCallsUrl($project, ['cursor' => 'garbage']))->assertUnprocessable();
    });

    it('combines model, provider, key and UTC date filters and scopes options and credentials', function (): void {
        $user = $this->companyAdmin($this->createCompany());
        $project = $this->projectFor($user);
        [$wantedKey] = $this->projectKey($project);
        [$otherKey] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        [$a] = $this->seedInvocation($project, $workspace, $wantedKey);
        [$b] = $this->seedInvocation($project, $workspace, $wantedKey);
        [$otherProvider] = $this->seedInvocation($project, $workspace, $wantedKey);
        $this->seedInvocation($project, $workspace, $otherKey);
        DB::table('ai_invocations')->where('id', $b)->update(['resolved_model' => 'model/second']);
        DB::table('ai_invocations')->where('id', $otherProvider)->update(['provider' => 'mistral']);
        $this->seedInvocation($project, $workspace, $wantedKey, day: '-2 days');
        $foreign = $this->createProject($this->createCompany());
        [$foreignKey] = $this->projectKey($foreign);
        [$foreignWorkspace] = $this->conversation($foreign);
        [$foreignCall] = $this->seedInvocation($foreign, $foreignWorkspace, $foreignKey);
        DB::table('ai_invocations')->where('id', $foreignCall)->update(['resolved_model' => 'model/foreign']);
        $day = now('UTC')->subDay()->toDateString();
        $window = ['from' => $day, 'to' => $day];
        $this->actingAs($user)->getJson(projectCallsUrl($project, $window + ['view' => 'filters']))->assertOk()
            ->assertExactJson(['data' => ['models' => ['model/fixture', 'model/second'], 'providers' => ['mistral', 'openrouter']]]);
        $rows = $this->getJson(projectCallsUrl($project, $window + [
            'models' => ['model/fixture', 'model/second'],
            'providers' => ['openrouter'],
            'api_key_ids' => [$wantedKey->getKey()],
        ]))->assertOk()->json('data');
        expect(array_column($rows, 'id'))->toEqualCanonicalizing([$a, $b]);
        $this->getJson(projectCallsUrl($project, ['api_key_ids' => [$foreignKey->getKey()]]))->assertNotFound();
        $this->getJson(projectCallsUrl($project, $window + ['models' => 'model/fixture']))->assertUnprocessable();
    });

    it('returns explicitly observed cached input as a subset, without changing input totals', function (): void {
        $user = $this->companyAdmin($this->createCompany());
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $expected = [];
        foreach ([
            ['usage' => ['input_tokens' => 80, 'cached_read_tokens' => 35], 'cached' => 35],
            ['usage' => ['input_tokens' => 7, 'cached_read_tokens' => 0], 'cached' => 0],
            ['usage' => ['input_tokens' => 7], 'cached' => null],
            ['usage' => ['input_tokens' => 7, 'cached_read_tokens' => 8], 'cached' => null],
            ['usage' => ['input_tokens' => 7, 'cached_read_tokens' => '6'], 'cached' => null],
            ['usage' => ['input_tokens' => 7, 'cached_read_tokens' => -1], 'cached' => null],
        ] as $example) {
            [$id] = $this->seedInvocation($project, $workspace, $key);
            DB::table('ai_invocations')->where('id', $id)->update([
                'usage' => json_encode($example['usage'], JSON_THROW_ON_ERROR),
            ]);
            $expected[$id] = [$example['usage']['input_tokens'], $example['cached']];
        }

        $rows = $this->actingAs($user)->getJson(projectCallsUrl($project))->assertOk()->json('data');
        expect($rows)->toHaveCount(count($expected));
        foreach ($rows as $row) {
            expect([$row['input_tokens'], $row['cached_input_tokens']])->toBe($expected[$row['id']]);
        }
    });

    it('returns only recorded valid reasoning effort with no fallback for historical calls', function (): void {
        $user = $this->companyAdmin($this->createCompany());
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $expected = [];
        foreach ([
            ['default', 'default'], ['none', 'none'], ['minimal', 'minimal'], ['low', 'low'],
            ['medium', 'medium'], ['high', 'high'], ['xhigh', 'xhigh'], ['max', 'max'],
            ['MAX', null], ['private-prompt', null], [null, null], [42, null], [true, null],
            [['max'], null], [['secret' => 'private'], null],
        ] as [$value, $effort]) {
            [$id] = $this->seedInvocation($project, $workspace, $key);
            DB::table('ai_invocations')->where('id', $id)->update([
                'metadata' => json_encode(['reasoning_effort' => $value], JSON_THROW_ON_ERROR),
            ]);
            $expected[$id] = $effort;
        }
        [$historical] = $this->seedInvocation($project, $workspace, $key);
        $expected[$historical] = null;

        $rows = $this->actingAs($user)->getJson(projectCallsUrl($project))->assertOk()->json('data');
        expect($rows)->toHaveCount(count($expected));
        foreach ($rows as $row) {
            expect($row['reasoning_effort'])->toBe($expected[$row['id']])
                ->and($row)->not->toHaveKey('metadata');
        }
    });

    it('aggregates calls and reported token counts by UTC day with the same filters as history', function (): void {
        $company = $this->createCompany();
        $user = $this->companyAdmin($company);
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$otherKey] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $other = $this->createProject($company);
        [$foreignKey] = $this->projectKey($other);
        [$foreignWorkspace] = $this->conversation($other);

        $record = function (array $columns = [], ?string $apiKey = null) use ($project, $workspace, $key): void {
            [$id] = $this->seedInvocation($project, $workspace, $key);
            DB::table('ai_invocations')->where('id', $id)->update(array_replace([
                'api_key_id' => $apiKey ?? $key->getKey(),
                'started_at' => '2026-01-16 00:30:00+01',
                'finished_at' => '2026-01-16 00:30:01+01',
                'resolved_model' => 'model/visible',
                'usage' => '{"input_tokens":11,"output_tokens":5,"cached_read_tokens":3}',
            ], $columns));
        };

        // This UTC day contains two known samples and one call without known token counts.
        $record();
        $record(['usage' => '{"input_tokens":7,"output_tokens":0}']);
        $record(['usage' => '{"input_tokens":-1,"output_tokens":"not-observed"}', 'status' => 'failed', 'error_code' => 'http_503']);
        $record(['usage' => '{"input_tokens":9007199254740992,"output_tokens":2.5}', 'started_at' => '2026-01-17 01:00:00+00', 'finished_at' => '2026-01-17 01:01:00+00']);

        $record(['resolved_model' => 'model/another']);
        $record(['provider' => 'mistral']);
        $record(apiKey: $otherKey->getKey());
        $record(['status' => 'cancelled', 'error_code' => 'provider_not_submitted']);
        $record(['status' => 'running', 'finished_at' => null]);
        $record(['started_at' => '2026-01-18 00:00:00+00']);
        [$foreignCall] = $this->seedInvocation($other, $foreignWorkspace, $foreignKey);
        DB::table('ai_invocations')->where('id', $foreignCall)->update([
            'resolved_model' => 'model/visible',
            'started_at' => '2026-01-15 01:00:00+00',
            'finished_at' => '2026-01-15 01:00:01+00',
        ]);

        $criteria = [
            'from' => '2026-01-15',
            'to' => '2026-01-17',
            'models' => ['model/visible', 'model/not-present'],
            'providers' => ['openrouter'],
            'api_key_ids' => [$key->getKey()],
        ];
        $this->actingAs($user)->getJson(projectCallsUrl($project, $criteria + ['view' => 'analytics']))
            ->assertOk()->assertExactJson([
                'window' => ['from' => '2026-01-15', 'to' => '2026-01-17', 'timezone' => 'UTC'],
                'daily' => [
                    ['date' => '2026-01-15', 'call_count' => 3, 'input_tokens' => 18, 'output_tokens' => 5, 'measured_input_calls' => 2, 'measured_output_calls' => 2, 'charged_calls' => 0, 'customer_cost' => null, 'provider_cost' => ['currency' => 'EUR', 'amount' => '3.750000000000']],
                    ['date' => '2026-01-16', 'call_count' => 0, 'input_tokens' => 0, 'output_tokens' => 0, 'measured_input_calls' => 0, 'measured_output_calls' => 0, 'charged_calls' => 0, 'customer_cost' => null, 'provider_cost' => null],
                    ['date' => '2026-01-17', 'call_count' => 1, 'input_tokens' => null, 'output_tokens' => null, 'measured_input_calls' => 0, 'measured_output_calls' => 0, 'charged_calls' => 0, 'customer_cost' => null, 'provider_cost' => ['currency' => 'EUR', 'amount' => '1.250000000000']],
                ],
            ]);
        $this->getJson(projectCallsUrl($project, $criteria))->assertOk()->assertJsonCount(4, 'data');
        $this->getJson(projectCallsUrl($project, ['view' => 'analytics', 'api_key_ids' => [$foreignKey->getKey()]]))->assertNotFound();
        $this->getJson(projectCallsUrl($project, ['view' => 'analytics', 'cursor' => 'not-permitted']))->assertUnprocessable();
        $this->getJson(projectCallsUrl($project, ['view' => 'analytics', 'from' => '2025-01-01', 'to' => '2025-12-31']))
            ->assertOk()->assertJsonCount(365, 'daily');
        $this->getJson(projectCallsUrl($project, ['view' => 'analytics', 'from' => '2025-01-01', 'to' => '2026-01-01']))
            ->assertUnprocessable();
    });

    it('sums only settled EUR customer charges in activity and keeps the original provider cost in history', function (): void {
        $company = $this->createCompany();
        $user = $this->companyAdmin($company);
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $record = function (?string $charge) use ($company, $project, $key, $workspace): string {
            [$id] = $this->seedInvocation($project, $workspace, $key, amount: '1.50', day: '2026-01-15');
            BillingReservation::query()->create([
                'company_id' => $company->getKey(),
                'project_id' => $project->getKey(),
                'api_key_id' => $key->getKey(),
                'workspace_id' => $workspace->getKey(),
                'origin_type' => 'turn',
                'origin_id' => 'cmpl_fixture',
                'source_kind' => 'ai_invocation',
                'source_id' => $id,
                'invocation_id' => $id,
                'currency' => 'EUR',
                'max_amount' => '2.00',
                'settled_amount' => $charge,
                'status' => $charge === null ? 'held' : 'settled',
                'idempotency_key' => 'invocation:'.$id,
                'held_at' => '2026-01-15 12:00:00+00',
                'settled_at' => $charge === null ? null : '2026-01-15 12:01:00+00',
            ]);

            return $id;
        };

        $paid = $record('0.000123456789');
        $free = $record('0.000000000000');
        $unsettled = $record(null);
        $window = ['from' => '2026-01-15', 'to' => '2026-01-15'];

        $rows = $this->actingAs($user)->getJson(projectCallsUrl($project, $window))->assertOk()->json('data');
        $byId = collect($rows)->keyBy('id');
        expect($byId[$paid]['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '0.000123456789'])
            ->and($byId[$free]['customer_cost'])->toBe(['currency' => 'EUR', 'amount' => '0.000000000000'])
            ->and($byId[$unsettled]['customer_cost'])->toBeNull()
            ->and($byId[$paid]['cost'])->toBe(['amount' => '1.500000000000', 'currency' => 'USD']);

        $this->getJson(projectCallsUrl($project, $window + ['view' => 'analytics']))
            ->assertOk()
            ->assertJsonPath('daily.0.call_count', 3)
            ->assertJsonPath('daily.0.charged_calls', 2)
            ->assertJsonPath('daily.0.customer_cost.currency', 'EUR')
            ->assertJsonPath('daily.0.customer_cost.amount', '0.000123456789')
            ->assertJsonPath('daily.0.provider_cost.amount', '4.500000000000')
            ->assertJsonPath('daily.0.provider_cost.currency', 'EUR');
    });

    it('reports observed EUR costs when billing is disabled without creating a reservation or debit', function (): void {
        config(['billing.enabled' => false]);
        $company = $this->createCompany();
        $user = $this->companyAdmin($company);
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $day = '2026-01-15';
        $this->seedInvocation($project, $workspace, $key, 'USD', '0.000123456789', day: $day);
        $this->seedInvocation($project, $workspace, $key, 'EUR', '0.000000000001', day: $day);
        $this->seedInvocation($project, $workspace, $key, 'USD', '0', day: '2026-01-16');
        $this->seedInvocation($project, $workspace, $key, 'GBP', '9', day: '2026-01-17');
        $this->seedInvocation($project, $workspace, $key, 'USD', '7', 'tariff_calculated', '2026-01-17');

        $url = projectCallsUrl($project, ['from' => $day, 'to' => '2026-01-17', 'view' => 'analytics']);
        $this->actingAs($user)->getJson($url)->assertOk()
            ->assertJsonPath('daily.0.provider_cost.amount', '0.000123456790')
            ->assertJsonPath('daily.0.provider_cost.currency', 'EUR')
            ->assertJsonPath('daily.0.customer_cost', null)
            ->assertJsonPath('daily.1.provider_cost.amount', '0.000000000000')
            ->assertJsonPath('daily.2.provider_cost', null);
        expect(DB::table('billing_reservations')->where('project_id', $project->getKey())->count())->toBe(0)
            ->and(DB::table('billing_transactions')->where('project_id', $project->getKey())->count())->toBe(0);
    });

    it('rejects anonymous viewers and project keys', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [, $token] = $this->projectKey($project);

        $this->getJson(projectCallsUrl($project))->assertUnauthorized();
        $this->withToken($token)->getJson(projectCallsUrl($project))->assertUnauthorized();
        $this->withToken($token)->getJson(projectCallsUrl($project, ['view' => 'analytics']))->assertUnauthorized();
    });

    it('hides call history from humans without project visibility', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $this->actingAs($this->companyUser($company))->getJson(projectCallsUrl($project))->assertNotFound();
        $this->getJson(projectCallsUrl($project, ['view' => 'analytics']))->assertNotFound();
    });
});
