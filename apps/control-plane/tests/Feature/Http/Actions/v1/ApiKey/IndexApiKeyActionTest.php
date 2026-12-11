<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithHumanSession::class);

beforeEach(function (): void {
    $this->useDatabaseSessionsWithCsrf();
    $this->bootstrapHumanSession();
});

describe('Index ApiKey endpoint', function (): void {
    it('lists only the project keys without the token field', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        $otherProject = $this->projectFor(User::factory()->create(), 'Other');
        $this->projectKey($project, $user, 'first');
        $this->projectKey($project, $user, 'second');
        $this->projectKey($otherProject, null, 'foreign');

        $response = $this->actingAs($user)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->getJson('/api/v1/api-keys');

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data');

        expect(collect($response->json('data'))->pluck('name'))->toContain('first')->toContain('second')->not->toContain('foreign');
        expect(collect($response->json('data'))->pluck('token')->filter())->toBeEmpty();
        expect($response->getContent())->not->toContain('token_hash');
        expect(collect($response->json('data'))->pluck('project_id')->unique()->all())->toBe([$project->getKey()]);
    });

    it('rejects a bearer API key', function (): void {
        $user = User::factory()->create();
        $project = $this->projectFor($user);
        [, $token] = $this->projectKey($project);

        $response = $this->withToken($token)->getJson('/api/v1/api-keys');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('works on the workspaces surface with a bearer api key', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'Product analytics',
        ]);
        [, $token] = $this->projectKey($project);

        $response = $this->withToken($token)->getJson('/api/v1/workspaces');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $workspace->id)
            ->assertJsonPath('data.0.name', 'Product analytics');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $this->getJson('/api/v1/api-keys')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
