<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

function recordModelAvailabilityCall(
    Project $project,
    Workspace $workspace,
    ApiKey $key,
    string $model,
    array $fields = [],
): void {
    $id = 'ainv_'.Str::ulid();
    $startedAt = $fields['started_at'] ?? now()->subHour();
    DB::table('ai_invocations')->insert(array_replace([
        'id' => $id,
        'attempt_id' => 'iat_'.$id,
        'logical_request_id' => 'lr_'.$id,
        'project_id' => $project->getKey(),
        'api_key_id' => $key->getKey(),
        'workspace_id' => $workspace->getKey(),
        'origin_type' => 'turn',
        'origin_id' => 'cmpl_fixture',
        'purpose' => 'orchestrator',
        'provider' => 'openrouter',
        'provider_account' => 'fixture',
        'requested_model' => $model,
        'resolved_model' => $model.'-upstream',
        'provider_request_id' => 'synthetic-response-id',
        'usage' => '{"input_tokens":8,"output_tokens":0}',
        'status' => 'completed',
        'error_code' => null,
        'started_at' => $startedAt,
        'finished_at' => $startedAt->copy()->addSecond(),
        'created_at' => $startedAt,
        'updated_at' => $startedAt,
    ], $fields));
}

describe('Observed Teams model availability', function (): void {
    beforeEach(function (): void {
        ModelDefault::query()->delete();
        LlmModel::query()->delete();
    });

    it('aggregates confirmed successes and failures for the scoped requested model only', function (): void {
        $this->travelTo(now()->startOfSecond());
        $project = $this->createProject($this->createCompany());
        $other = $this->createProject($this->createCompany());
        [$key, $token] = $this->projectKey($project);
        [$otherKey] = $this->projectKey($other);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['project_id' => $other->getKey()]);
        $model = LlmModel::factory()->create(['id' => 'vendor/called']);
        $failed = LlmModel::factory()->create(['id' => 'vendor/failed']);
        $unmeasured = LlmModel::factory()->create(['id' => 'vendor/unmeasured']);

        $record = fn (array $fields = []) => recordModelAvailabilityCall($project, $workspace, $key, $model->getKey(), $fields);
        $record();
        $record(['started_at' => now()->subDays(30)]);
        $record(['status' => 'outcome_unknown', 'error_code' => 'http_503', 'provider_request_id' => null, 'usage' => '{}']);
        $record(['status' => 'failed', 'error_code' => 'http_429', 'provider_request_id' => null, 'usage' => '{}']);
        $record(['status' => 'failed', 'error_code' => 'invalid_response', 'provider_request_id' => null, 'usage' => '{}']);

        $record(['status' => 'failed', 'error_code' => 'billing_denied', 'provider_request_id' => null, 'usage' => '{}']);
        $record(['status' => 'failed', 'error_code' => 'http_400']);
        $record(['status' => 'failed', 'error_code' => 'http_401']);
        $record(['status' => 'failed', 'error_code' => 'http_402']);
        $record(['status' => 'failed', 'error_code' => 'http_404']);
        $record(['status' => 'failed', 'error_code' => 'http_499']);
        $record(['status' => 'cancelled', 'error_code' => 'provider_not_submitted']);
        $record(['status' => 'cancelled', 'error_code' => 'http_503']);
        $record(['status' => 'outcome_unknown', 'error_code' => 'provider_outcome_unknown']);
        $record(['status' => 'submitting', 'error_code' => 'http_503']);
        $record(['status' => 'completed', 'error_code' => 'http_503']);
        $record(['provider_request_id' => '']);
        $record(['usage' => '{"input_tokens":8}']);
        $record(['usage' => '{"input_tokens":8,"output_tokens":-1}']);
        $record(['usage' => '{"input_tokens":"8","output_tokens":0}']);
        $record(['started_at' => now()->subDays(30)->subSecond()]);
        $record(['started_at' => now()->addSecond()]);
        $record(['finished_at' => now()->addSecond()]);
        $record(['finished_at' => now()->subHours(2)]);
        $record(['finished_at' => null]);
        $record(['provider' => 'exa']);

        recordModelAvailabilityCall($project, $workspace, $key, $failed->getKey(), ['status' => 'failed', 'error_code' => 'http_502']);
        recordModelAvailabilityCall($project, $workspace, $key, $unmeasured->getKey(), ['status' => 'outcome_unknown', 'error_code' => 'transport_outcome_unknown']);
        recordModelAvailabilityCall($other, $otherWorkspace, $otherKey, $model->getKey());
        recordModelAvailabilityCall($other, $otherWorkspace, $otherKey, $unmeasured->getKey());

        $this->withToken($token)->getJson('/api/v1/models')
            ->assertOk()
            ->assertJsonPath('data.0.id', $model->getKey())
            ->assertJsonPath('data.0.observed_team_availability', [
                'percentage' => 40,
                'successful_calls' => 2,
                'measured_calls' => 5,
                'window_days' => 30,
            ])
            ->assertJsonPath('data.1.id', $failed->getKey())
            ->assertJsonPath('data.1.observed_team_availability', [
                'percentage' => 0,
                'successful_calls' => 0,
                'measured_calls' => 1,
                'window_days' => 30,
            ])
            ->assertJsonPath('data.2.id', $unmeasured->getKey())
            ->assertJsonMissingPath('data.2.observed_team_availability')
            ->assertDontSee('synthetic-response-id');
    });

    it('does not expose project availability without project context', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        [$key] = $this->projectKey($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $model = LlmModel::factory()->create(['id' => 'vendor/called']);
        recordModelAvailabilityCall($project, $workspace, $key, $model->getKey());

        $this->actingAs($user)->getJson('/api/v1/models')
            ->assertOk()
            ->assertJsonPath('data.0.id', $model->getKey())
            ->assertJsonMissingPath('data.0.observed_team_availability');
    });
});
