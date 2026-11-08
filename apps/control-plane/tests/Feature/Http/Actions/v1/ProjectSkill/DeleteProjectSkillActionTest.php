<?php

declare(strict_types=1);

use App\Actions\v1\ProjectSkill\DeleteProjectSkillAction;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Delete project skill endpoint', function (): void {
    it('hard deletes the skill content and returns 204 for its project key', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'content' => 'sensitive skill content',
        ]);

        $response = $this->withToken($token)
            ->deleteJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey());

        $response->assertNoContent();

        expect(ProjectSkill::query()->whereKey($skill->getKey())->exists())->toBeFalse()
            ->and(ProjectSkill::query()->where('content', 'sensitive skill content')->exists())->toBeFalse();

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey())
            ->assertNotFound();
    });

    it('allows an authorized human to hard delete a skill', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey())
            ->assertNoContent();

        expect(ProjectSkill::query()->whereKey($skill->getKey())->exists())->toBeFalse();
    });

    it('returns 404 for cross-project ids without deleting the foreign skill', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'content' => 'private content remains',
        ]);

        $this->withToken(projectToken($otherProject))
            ->deleteJson('/api/v1/projects/'.$otherProject->getKey().'/skills/'.$skill->getKey())
            ->assertNotFound();

        expect(ProjectSkill::query()->find($skill->getKey())->content)->toBe('private content remains');
    });

    it('rejects unauthenticated and invalid bearer requests without session fallback', function (): void {
        $project = Project::factory()->create();
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);
        $path = '/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey();

        $this->deleteJson($path)->assertUnauthorized();

        $this->app['auth']->forgetGuards();
        $this->flushHeaders();

        $this->actingAs(User::factory()->superAdmin()->create())
            ->withToken('envai_sk_invalid')
            ->deleteJson($path)
            ->assertUnauthorized();

        expect(ProjectSkill::query()->whereKey($skill->getKey())->exists())->toBeTrue();
    });

    it('rejects a project header mismatch and leaves the skill intact', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);

        $this->withToken(projectToken($project))
            ->withHeader('X-Envai-Project-Id', $otherProject->getKey())
            ->deleteJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey())
            ->assertForbidden();

        expect(ProjectSkill::query()->whereKey($skill->getKey())->exists())->toBeTrue();
    });

    it('scopes direct action deletes by id and project context', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);
        $action = new DeleteProjectSkillAction;

        expect(fn () => $action->handle($skill->getKey(), ProjectContext::forJob($otherProject->getKey(), null, null)))
            ->toThrow(ModelNotFoundException::class);
        expect(ProjectSkill::query()->whereKey($skill->getKey())->exists())->toBeTrue();

        $action->handle($skill->getKey(), ProjectContext::forJob($project->getKey(), null, null));

        expect(ProjectSkill::query()->whereKey($skill->getKey())->exists())->toBeFalse();
    });
});
