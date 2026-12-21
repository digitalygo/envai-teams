<?php

declare(strict_types=1);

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

    it('rejects anonymous viewers and project keys', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [, $token] = $this->projectKey($project);

        $this->getJson(projectCallsUrl($project))->assertUnauthorized();
        $this->withToken($token)->getJson(projectCallsUrl($project))->assertUnauthorized();
    });

    it('hides call history from humans without project visibility', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $this->actingAs($this->companyUser($company))->getJson(projectCallsUrl($project))->assertNotFound();
    });
});
