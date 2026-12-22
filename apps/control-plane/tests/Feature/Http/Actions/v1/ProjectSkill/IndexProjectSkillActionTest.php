<?php

declare(strict_types=1);

use App\Actions\v1\ProjectSkill\IndexProjectSkillAction;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Index project skills endpoint', function (): void {
    it('lists only the current project skills ordered by name with resource fields', function (): void {
        $project = Project::factory()->create();
        $foreignProject = Project::factory()->create();
        $token = projectToken($project);
        $second = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'zeta',
            'description' => 'Last skill',
            'content' => '# Zeta',
        ]);
        $first = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'alpha',
            'description' => null,
            'content' => '# Alpha',
        ]);
        ProjectSkill::factory()->create([
            'project_id' => $foreignProject->getKey(),
            'name' => 'foreign',
        ]);

        $response = $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills');

        $response->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.0.project_id', $project->getKey())
            ->assertJsonPath('data.0.created_by_user_id', null)
            ->assertJsonPath('data.0.name', 'alpha')
            ->assertJsonPath('data.0.description', null)
            ->assertJsonPath('data.0.content', '# Alpha')
            ->assertJsonStructure([
                'data' => [[
                    'id',
                    'project_id',
                    'created_by_user_id',
                    'name',
                    'description',
                    'content',
                    'created_at',
                    'updated_at',
                ]],
            ]);

        expect($response->json('data.1.id'))->toBe($second->getKey());
    });

    it('allows assigned users, company admins, and super admins to list project skills', function (): void {
        $company = $this->createCompany();
        $assignedUser = $this->companyUser($company);
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $assignedUser);
        ProjectSkill::factory()->create(['project_id' => $project->getKey()]);

        $this->actingAs($assignedUser)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills')
            ->assertOk()
            ->assertJsonCount(1, 'data');

        $this->app['auth']->forgetGuards();
        $this->flushHeaders();

        $this->actingAs($admin)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills')
            ->assertOk()
            ->assertJsonCount(1, 'data');

        $this->app['auth']->forgetGuards();
        $this->flushHeaders();

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills')
            ->assertOk()
            ->assertJsonCount(1, 'data');
    });

    it('keeps project keys and skills independent of their creator and accessible to a second key', function (): void {
        $company = $this->createCompany();
        $creator = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $creator);
        [$firstKey, $firstToken] = $this->projectKey($project, $creator);
        [, $secondToken] = $this->projectKey($project);

        $created = $this->actingAs($creator)
            ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                'name' => 'shared',
                'content' => '# Shared instructions',
                'description' => 'Project-wide procedure for this test.',
            ]);

        $created->assertCreated()
            ->assertJsonPath('data.created_by_user_id', $creator->getKey());
        $skillId = $created->json('data.id');
        $creator->delete();

        expect($firstKey->fresh()->created_by_user_id)->toBeNull()
            ->and(ProjectSkill::query()->findOrFail($skillId)->created_by_user_id)->toBeNull();

        $this->app['auth']->forgetGuards();
        $this->flushHeaders()->withToken($firstToken)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills')
            ->assertOk()
            ->assertJsonPath('data.0.id', $skillId);

        $this->app['auth']->forgetGuards();
        $this->flushHeaders()->withToken($secondToken)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills')
            ->assertOk()
            ->assertJsonPath('data.0.content', '# Shared instructions');
    });

    it('rejects unauthenticated and invalid bearer requests without session fallback', function (): void {
        $project = Project::factory()->create();

        $this->getJson('/api/v1/projects/'.$project->getKey().'/skills')
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');

        $this->app['auth']->forgetGuards();
        $this->flushHeaders();

        $this->actingAs(User::factory()->superAdmin()->create())
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills')
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('rejects a project header that differs from the project key scope', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $token = projectToken($project);

        $this->withToken($token)
            ->withHeader('X-Envai-Project-Id', $otherProject->getKey())
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');
    });

    it('scopes direct action handling to the supplied project context', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $owned = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);
        ProjectSkill::factory()->create(['project_id' => $otherProject->getKey()]);
        $action = new IndexProjectSkillAction;

        $result = $action->handle(ProjectContext::forJob($project->getKey(), null, null));

        expect($result->modelKeys())->toBe([$owned->getKey()]);
    });

    it('creates the prefixed project-owned schema with unique names and nullable creator audit', function (): void {
        expect(Schema::hasTable('project_skills'))->toBeTrue()
            ->and(Schema::hasColumn('project_skills', 'id'))->toBeTrue()
            ->and(Schema::hasColumn('project_skills', 'project_id'))->toBeTrue()
            ->and(Schema::hasColumn('project_skills', 'created_by_user_id'))->toBeTrue()
            ->and(Schema::hasColumn('project_skills', 'name'))->toBeTrue()
            ->and(Schema::hasColumn('project_skills', 'description'))->toBeTrue()
            ->and(Schema::hasColumn('project_skills', 'content'))->toBeTrue()
            ->and(Schema::hasColumn('project_skills', 'deleted_at'))->toBeFalse()
            ->and(Schema::hasColumn('project_skills', 'user_id'))->toBeFalse()
            ->and(Schema::hasColumn('project_skills', 'workspace_id'))->toBeFalse()
            ->and(Schema::hasIndex('project_skills', 'project_skills_project_id_name_unique'))->toBeTrue();

        $skill = ProjectSkill::factory()->create();
        $creator = User::factory()->create();
        $attributed = ProjectSkill::factory()->create([
            'project_id' => $skill->project_id,
            'name' => 'attributed',
            'created_by_user_id' => $creator->getKey(),
        ]);
        $creator->delete();

        expect($skill->getKey())->toStartWith('psk_')
            ->and(strlen($skill->getKey()))->toBe(30)
            ->and(Str::isUlid(substr($skill->getKey(), 4)))->toBeTrue()
            ->and($attributed->fresh()->created_by_user_id)->toBeNull();

        expect(fn () => ProjectSkill::factory()->create([
            'project_id' => $skill->project_id,
            'name' => $skill->name,
        ]))->toThrow(QueryException::class);

        expect(fn () => ProjectSkill::factory()->create([
            'project_id' => 'prj_missing',
        ]))->toThrow(QueryException::class);
    });
});
