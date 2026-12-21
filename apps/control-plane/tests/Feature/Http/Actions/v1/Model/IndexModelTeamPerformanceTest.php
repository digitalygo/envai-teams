<?php

declare(strict_types=1);

use App\Models\Completion;
use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

function recordModelPerformanceCompletion(Project $project, string $model, ?int $duration, array $options = []): void
{
    $startedAt = $options['start'] ?? now()->subHour();
    $finishedAt = ($options['unfinished'] ?? false)
        ? null
        : $startedAt->copy()->addMilliseconds($duration ?? 100);
    $completion = Completion::factory()->create([
        'project_id' => $project->getKey(),
        'workspace_id' => Workspace::factory()->create(['project_id' => $project->getKey()])->getKey(),
        'model_orchestrator' => $model,
        'duration_ms' => $duration,
        'status' => $options['status'] ?? 'succeeded',
        'started_at' => $startedAt,
        'finished_at' => $finishedAt,
    ]);

    if ($options['no_journal'] ?? false) {
        return;
    }

    DB::table('execution_turn_journal')->insert([
        'turn_id' => $completion->getKey(),
        'project_id' => $project->getKey(),
        'api_key_id' => $completion->api_key_id,
        'chat_id' => $completion->chat_id,
        'workspace_id' => $completion->workspace_id,
        'team_id' => $completion->team_id,
        'status' => $options['journal_status'] ?? 'completed',
        'execution_kind' => $options['kind'] ?? 'turn',
        'started_at' => $startedAt,
        'finished_at' => $finishedAt,
    ]);
}

describe('Observed Teams model performance', function (): void {
    beforeEach(function (): void {
        ModelDefault::query()->delete();
        LlmModel::query()->delete();
    });

    it('reports the measured project turn duration without inferring provider speed or including detached tasks', function (): void {
        $project = $this->createProject($this->createCompany());
        $other = $this->createProject($this->createCompany());
        [, $token] = $this->projectKey($project);
        $model = LlmModel::factory()->create(['id' => 'vendor/measured-model']);
        $unmeasured = LlmModel::factory()->create(['id' => 'vendor/unmeasured-model']);

        recordModelPerformanceCompletion($project, $model->getKey(), 1000);
        recordModelPerformanceCompletion($project, $model->getKey(), 3000);
        recordModelPerformanceCompletion($project, $model->getKey(), 999999, ['kind' => 'task']);
        recordModelPerformanceCompletion($project, $model->getKey(), 999999, ['no_journal' => true]);
        recordModelPerformanceCompletion($project, $model->getKey(), 999999, ['status' => 'failed']);
        recordModelPerformanceCompletion($project, $model->getKey(), 999999, ['journal_status' => 'failed']);
        recordModelPerformanceCompletion($project, $model->getKey(), 999999, ['start' => now()->subDays(31)]);
        recordModelPerformanceCompletion($project, $model->getKey(), 999999, ['start' => now()->addHour()]);
        recordModelPerformanceCompletion($project, $model->getKey(), 999999, ['unfinished' => true]);
        recordModelPerformanceCompletion($project, $model->getKey(), null);
        recordModelPerformanceCompletion($project, $model->getKey(), 0);
        recordModelPerformanceCompletion($other, $model->getKey(), 999999);

        $this->withToken($token)->getJson('/api/v1/models')
            ->assertOk()
            ->assertJsonPath('data.0.id', $model->getKey())
            ->assertJsonPath('data.0.observed_team_performance', [
                'window_days' => 30,
                'measured_turns' => 2,
                'duration_p50_ms' => 2000,
                'duration_p95_ms' => 2900,
            ])
            ->assertJsonPath('data.1.id', $unmeasured->getKey())
            ->assertJsonMissingPath('data.1.observed_team_performance');
    });

    it('omits all project timing when the catalog has no resolved project', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $model = LlmModel::factory()->create(['id' => 'vendor/measured-model']);
        recordModelPerformanceCompletion($project, $model->getKey(), 1000);

        $this->actingAs($user)->getJson('/api/v1/models')
            ->assertOk()
            ->assertJsonPath('data.0.id', $model->getKey())
            ->assertJsonMissingPath('data.0.observed_team_performance');
    });
});
