<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\User;
use Illuminate\Support\Facades\Hash;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithHumanSession::class);

beforeEach(function (): void {
    $this->useDatabaseSessionsWithCsrf();
    $this->bootstrapHumanSession();
});

describe('Human session Project Tool endpoints', function (): void {
    it('supports the full lifecycle and records the human creator', function (): void {
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);
        $project = $this->projectFor($user);
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();
        $this->withHeader('X-Envai-Project-Id', $project->getKey());

        $created = $this->postWithHumanCsrf('/api/v1/tools', [
            'name' => 'get_weather',
            'description' => 'Fetch the weather.',
            'parameters' => ['type' => 'object', 'properties' => ['city' => ['type' => 'string']]],
            'timeout_seconds' => 60,
        ]);

        $created
            ->assertCreated()
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonMissingPath('data.user_id');

        $tool = ProjectTool::query()->where('project_id', $project->getKey())->sole();

        expect($tool->created_by_user_id)->toBe($user->getKey())
            ->and($tool->project_id)->toBe($project->getKey());

        $this->getWithHumanSession('/api/v1/tools')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $tool->getKey());

        $this->getWithHumanSession('/api/v1/tools/'.$tool->name)
            ->assertOk()
            ->assertJsonPath('data.id', $tool->getKey());

        $updated = $this->withHeader('X-CSRF-TOKEN', (string) $this->humanCsrfToken())
            ->putJson('/api/v1/tools/'.$tool->name, [
                'description' => 'Updated description.',
                'parameters' => ['type' => 'object'],
            ]);
        $this->withoutHeader('X-CSRF-TOKEN');

        $updated
            ->assertOk()
            ->assertJsonPath('data.name', 'get_weather')
            ->assertJsonPath('data.description', 'Updated description.');

        $this->deleteWithHumanCsrf('/api/v1/tools/'.$tool->name)->assertNoContent();

        expect(ProjectTool::query()->find($tool->getKey()))->toBeNull()
            ->and(ProjectTool::withTrashed()->find($tool->getKey()))->not->toBeNull();
    });

    it('lists only the tools of the explicitly selected project', function (): void {
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);
        $project = $this->projectFor($user);
        $other = Project::factory()->create();
        $mine = ProjectTool::factory()->create(['project_id' => $project->getKey(), 'name' => 'mine_tool']);
        ProjectTool::factory()->create(['project_id' => $other->getKey(), 'name' => 'other_tool']);
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();
        $this->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->getWithHumanSession('/api/v1/tools')
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $mine->getKey())
            ->assertJsonPath('data.0.name', 'mine_tool');
    });

    it('denies an unassigned project to a human session', function (): void {
        $company = $this->createCompany();
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);
        $this->addCompanyMember($company, $user, CompanyRole::User);
        $project = $this->createProject($company);
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();
        $this->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->getWithHumanSession('/api/v1/tools')
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        $this->postWithHumanCsrf('/api/v1/tools', [
            'name' => 'get_weather',
            'parameters' => ['type' => 'object'],
        ])->assertNotFound();

        expect(ProjectTool::query()->count())->toBe(0);
    });

    it('denies cross-project tool access to a human session', function (): void {
        $company = $this->createCompany();
        $user = User::factory()->create(['password' => Hash::make('correct-password')]);
        $this->addCompanyMember($company, $user, CompanyRole::User);
        $project = $this->createProject($company);
        $this->assignProject($project, $user);
        $other = $this->createProject($company);
        $foreign = ProjectTool::factory()->create(['project_id' => $other->getKey(), 'name' => 'foreign_tool']);
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'correct-password',
        ])->assertOk();
        $this->withHeader('X-Envai-Project-Id', $project->getKey());

        $this->getWithHumanSession('/api/v1/tools/'.$foreign->name)->assertNotFound();
        $this->deleteWithHumanCsrf('/api/v1/tools/'.$foreign->name)->assertNotFound();
        $this->withHeader('X-CSRF-TOKEN', (string) $this->humanCsrfToken())
            ->putJson('/api/v1/tools/'.$foreign->name, ['description' => 'Overwrite attempt.'])
            ->assertNotFound();
        $this->withoutHeader('X-CSRF-TOKEN');

        expect($foreign->fresh())->not->toBeNull()
            ->and($foreign->fresh()->description)->not->toBe('Overwrite attempt.');
    });
});
