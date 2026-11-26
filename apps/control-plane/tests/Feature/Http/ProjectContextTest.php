<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Auth\ApiKeyService;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithHumanSession::class);

describe('project context request boundary', function (): void {
    it('derives the project from a project key and ignores another project header', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        [, $token] = $this->projectKey($project);

        $this->withToken($token)->getJson('/api/v1/workspaces')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $workspace->getKey());
    });

    it('rejects a key request whose project header names another project', function (): void {
        $project = Project::factory()->create();
        $other = Project::factory()->create();
        [, $token] = $this->projectKey($project);

        $this->withToken($token)
            ->withHeader('X-Envai-Project-Id', $other->getKey())
            ->getJson('/api/v1/workspaces')
            ->assertForbidden();
    });

    it('rejects any authorization header as a key without falling back to the session', function (): void {
        $user = User::factory()->create();
        $this->projectFor($user);
        $this->actingAs($user);

        $this->withHeader('Authorization', 'Bearer ')
            ->getJson('/api/v1/workspaces')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('does not let a super admin session authenticate a malformed key request', function (): void {
        $admin = User::factory()->superAdmin()->create();
        $this->actingAs($admin);

        $this->withHeader('Authorization', 'Bearer not-a-project-key')
            ->getJson('/api/v1/workspaces')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('requires an explicit project header for a human root collection', function (): void {
        $user = User::factory()->create();
        $this->projectFor($user);
        $this->actingAs($user);

        $this->getJson('/api/v1/workspaces')
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.project_id', ['The X-Envai-Project-Id header is required.']);
    });

    it('lists the explicitly selected project for a human session', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->getJson('/api/v1/workspaces')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $workspace->getKey());
    });

    it('returns 404 when a human names a project they cannot see', function (): void {
        $user = User::factory()->create();
        $this->projectFor($user);
        $foreign = Project::factory()->create();
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $foreign->getKey());

        $this->getJson('/api/v1/workspaces')->assertNotFound();
    });

    it('creates a workspace through a real session and csrf with the creator audit', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $this->bootstrapHumanSession();
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $response = $this->postWithHumanCsrf('/api/v1/workspaces', ['name' => 'Session workspace']);

        $response
            ->assertCreated()
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.created_by_user_id', $user->getKey());
    });

    it('rejects a session mutation without csrf', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $this->bootstrapHumanSession();
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->postWithHumanCsrfToken('/api/v1/workspaces', ['name' => 'No csrf'], null)
            ->assertStatus(419)
            ->assertJsonPath('error.type', 'csrf_token_mismatch');

        expect(Workspace::query()->count())->toBe(0);
    });

    it('refuses paid work for a human session', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $this->bootstrapHumanSession();
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->postWithHumanCsrf('/api/v1/images/uploads', [])
            ->assertForbidden();
    });

    it('lets a project key reach the paid admission boundary', function (): void {
        $project = Project::factory()->create();
        [, $token] = $this->projectKey($project);

        $response = $this->withToken($token)->postJson('/api/v1/images/uploads', []);

        expect($response->status())->not->toBe(403);
    });

    it('keeps a key valid after the creator loses project access', function (): void {
        $creator = User::factory()->create();
        $project = $this->projectFor($creator);
        [, $token] = $this->projectKey($project, $creator);
        $membership = $creator->companyMemberships()->firstOrFail();
        $membership->delete();

        $this->withToken($token)->getJson('/api/v1/workspaces')->assertOk();
    });

    it('rejects a revoked key at the HTTP boundary', function (): void {
        $project = Project::factory()->create();
        [$apiKey, $token] = $this->projectKey($project);
        app(ApiKeyService::class)->revoke($apiKey);

        $this->withToken($token)
            ->getJson('/api/v1/workspaces')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('reinitializes the request context for each project key', function (): void {
        $first = Project::factory()->create();
        $second = Project::factory()->create();
        $firstWorkspace = Workspace::factory()->create(['project_id' => $first->getKey()]);
        $secondWorkspace = Workspace::factory()->create(['project_id' => $second->getKey()]);
        [, $firstToken] = $this->projectKey($first);
        [, $secondToken] = $this->projectKey($second);

        $this->withToken($firstToken)->getJson('/api/v1/workspaces')
            ->assertOk()
            ->assertJsonPath('data.0.id', $firstWorkspace->getKey());

        $this->app['auth']->forgetGuards();

        $this->withToken($secondToken)->getJson('/api/v1/workspaces')
            ->assertOk()
            ->assertJsonPath('data.0.id', $secondWorkspace->getKey());
    });

    it('derives the project context from a parent workspace for a human', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $this->actingAs($user);

        $this->getJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk()
            ->assertJsonPath('data.project_id', $project->getKey());

        $this->getJson('/api/v1/workspaces/'.$workspace->getKey().'/chats')
            ->assertOk();
    });

    it('derives the project context from agent team and tool route ids for a human', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $tool = ProjectTool::factory()->create(['project_id' => $project->getKey()]);
        $this->actingAs($user);

        $this->getJson('/api/v1/agents/'.$agent->getKey())
            ->assertOk()
            ->assertJsonPath('data.project_id', $project->getKey());

        $this->getJson('/api/v1/teams/'.$team->getKey())
            ->assertOk()
            ->assertJsonPath('data.project_id', $project->getKey());

        $this->getJson('/api/v1/tools/'.$tool->name)
            ->assertOk()
            ->assertJsonPath('data.id', $tool->getKey());
    });

    it('derives the project context from an api key route id for a human', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $this->bootstrapHumanSession();
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        [$apiKey] = $this->projectKey($project, $user);
        $this->actingAs($user);

        $this->deleteWithHumanCsrf('/api/v1/api-keys/'.$apiKey->getKey())->assertNoContent();
    });

    it('binds a parent workspace through an explicit project header', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->getJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk()
            ->assertJsonPath('data.id', $workspace->getKey());
    });

    it('allows the global models catalog without a project header for a human', function (): void {
        $user = User::factory()->create();
        $this->actingAs($user);

        $this->getJson('/api/v1/models')
            ->assertOk()
            ->assertJsonPath('object', 'list')
            ->assertJsonPath('data', []);
    });
});
