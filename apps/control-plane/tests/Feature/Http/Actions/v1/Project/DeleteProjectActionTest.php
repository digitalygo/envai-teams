<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\Completion;
use App\Models\ContentCleanupIntent;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\Workspace;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Delete Project endpoint', function (): void {
    it('cuts the project graph, revokes keys and preserves accounting', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company, 'Project to delete');
        [$key, $token] = $this->projectKey($project);
        $member = $this->companyUser($company);
        $this->assignProject($project, $member);
        [$workspace, , $chat] = $this->conversation($project);
        $agent = AgentDefinition::factory()->create([
            'project_id' => $project->getKey(),
            'system_prompt' => 'sensitive prompt',
            'config' => ['token' => 'secret'],
        ]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $agent->getKey(),
            'description' => 'sensitive team',
        ]);
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'description' => 'sensitive tool',
            'parameters' => ['secret' => true],
        ]);
        $this->seedChatContent($project, $workspace, $chat, $key);
        $completion = $this->seedCompletion($project, $workspace, $chat, $key);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $response = $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey());

        $response->assertOk()
            ->assertJsonPath('data.resource_type', 'project');

        $intents = collect($response->json('data.cleanup'));
        $rollup = $intents->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();

        expect($intents->where('kind', ContentCleanupIntent::KIND_WORKSPACE)->sole()['status'])->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($rollup['status'])->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($rollup['finished_at'])->toBeNull()
            ->and($rollup['last_error_code'])->toBe('cleanup_media_unconfirmed')
            ->and(Project::query()->whereKey($project->getKey())->exists())->toBeFalse()
            ->and(Project::withTrashed()->findOrFail($project->getKey())->name)->toStartWith('deleted-')
            ->and(Project::withTrashed()->findOrFail($project->getKey())->description)->toBeNull()
            ->and($key->fresh()->revoked_at)->not->toBeNull()
            ->and($key->fresh()->name)->toStartWith('deleted-')
            ->and(ProjectMembership::query()->where('project_id', $project->getKey())->exists())->toBeFalse()
            ->and(Chat::query()->whereKey($chat->getKey())->exists())->toBeFalse()
            ->and(AgentDefinition::withTrashed()->findOrFail($agent->getKey())->system_prompt)->toBe('')
            ->and(AgentDefinition::withTrashed()->findOrFail($agent->getKey())->config)->toBe([])
            ->and(Team::withTrashed()->findOrFail($team->getKey())->description)->toBeNull()
            ->and(ProjectTool::withTrashed()->findOrFail($tool->getKey())->parameters)->toBe([])
            ->and(Completion::query()->whereKey($completion->getKey())->exists())->toBeTrue();
    });

    it('rejects project deletion while a cron origin or delivery is protected', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        $activeCron = ChatCron::factory()->forChat($chat)->create(['prompt' => 'active cron prompt']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        $activeCron->forceFill(['status' => 'cancelled', 'prompt' => ''])->save();
        $pendingCron = ChatCron::factory()->forChat($chat)->cancelled()->create(['prompt' => '']);
        $pendingOccurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $pendingCron->getKey(),
            'status' => 'admitted',
            'execution_api_key_id' => $pendingCron->api_key_id,
            'turn_id' => 'turn-project-delete-guard',
            'dispatch_mode' => 'turn_started',
        ]);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertStatus(409);

        $pendingOccurrence->forceFill(['status' => 'delivered', 'prompt' => null])->save();
        cronRunningTurn($workspace, $chat, $pendingCron->api_key_id, $pendingOccurrence->turn_id);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect(Project::query()->whereKey($project->getKey())->exists())->toBeTrue()
            ->and($workspace->fresh()->deleted_at)->toBeNull()
            ->and($chat->fresh()->deleted_at)->toBeNull()
            ->and(ContentCleanupIntent::query()->count())->toBe(0);
    });

    it('forbids a company user and hides the project from another company admin', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);
        $outsider = $this->companyAdmin($this->createCompany());

        $this->actingAs($user)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertForbidden();

        $this->actingAs($outsider)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertNotFound();

        expect(Project::query()->whereKey($project->getKey())->exists())->toBeTrue();
    });

    it('allows deleting the last project when the company has one admin', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        expect(Project::query()->whereKey($project->getKey())->exists())->toBeFalse();
    });

    it('does not affect a sibling project or its key', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $sibling = $this->createProject($company);
        [$siblingKey] = $this->projectKey($sibling);
        [$workspace] = $this->conversation($project);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        expect(Project::query()->whereKey($sibling->getKey())->exists())->toBeTrue()
            ->and($siblingKey->fresh()->revoked_at)->toBeNull();
    });

    it('rejects creating a workspace after the project was deleted', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key, $token] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $this->withToken($token)
            ->postJson('/api/v1/workspaces', ['name' => 'Resurrected'])
            ->assertUnauthorized();

        $this->withoutHeader('Authorization');
        $this->app['auth']->forgetGuards();

        $this->actingAs($admin)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->postJson('/api/v1/workspaces', ['name' => 'Resurrected'])
            ->assertNotFound();

        expect(Workspace::query()->where('name', 'Resurrected')->exists())->toBeFalse();
    });
});
