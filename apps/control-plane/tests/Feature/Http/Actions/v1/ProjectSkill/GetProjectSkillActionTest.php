<?php

declare(strict_types=1);

use App\Actions\v1\ProjectSkill\GetProjectSkillAction;
use App\Models\ProjectSkill;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Get project skill endpoint', function (): void {
    it('returns the addressed skill and its complete resource', function (): void {
        $project = $this->createProject($this->createCompany());
        $token = projectToken($project);
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'incident_response',
            'description' => 'Response steps',
            'content' => "# Response\n\n1. Triage\n",
        ]);

        $response = $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey());

        $response->assertOk()
            ->assertJsonPath('data.id', $skill->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.created_by_user_id', null)
            ->assertJsonPath('data.name', 'incident_response')
            ->assertJsonPath('data.description', 'Response steps')
            ->assertJsonPath('data.content', "# Response\n\n1. Triage\n")
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'project_id',
                    'created_by_user_id',
                    'name',
                    'description',
                    'content',
                    'created_at',
                    'updated_at',
                ],
            ]);
    });

    it('allows an assigned human to read a skill', function (): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $user);
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);

        $this->actingAs($user)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey())
            ->assertOk()
            ->assertJsonPath('data.id', $skill->getKey());
    });

    it('returns 404 for missing and cross-project skill ids without leaking content', function (): void {
        $first = $this->createProject($this->createCompany());
        $second = $this->createProject($this->createCompany());
        $token = projectToken($second);
        $foreign = ProjectSkill::factory()->create([
            'project_id' => $first->getKey(),
            'content' => 'private cross-project marker',
        ]);

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$second->getKey().'/skills/'.$foreign->getKey())
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found')
            ->assertDontSee('private cross-project marker');

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$second->getKey().'/skills/psk_01j5abcdefghjkmnpqrstvwxyz')
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect(ProjectSkill::query()->find($foreign->getKey())->content)->toBe('private cross-project marker');
    });

    it('returns 404 when the project path disagrees with the project key', function (): void {
        $project = $this->createProject($this->createCompany());
        $otherProject = $this->createProject($this->createCompany());
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);
        $token = projectToken($otherProject);

        $this->withToken($token)
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey())
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');
    });

    it('rejects unauthenticated and invalid bearer requests without session fallback', function (): void {
        $project = $this->createProject($this->createCompany());
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);

        $this->getJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey())
            ->assertUnauthorized();

        $this->app['auth']->forgetGuards();
        $this->flushHeaders();

        $this->actingAs(User::factory()->superAdmin()->create())
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey())
            ->assertUnauthorized();
    });

    it('returns only a skill found by both id and the direct action project context', function (): void {
        $project = $this->createProject($this->createCompany());
        $otherProject = $this->createProject($this->createCompany());
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);
        $action = new GetProjectSkillAction;

        expect($action->handle($skill->getKey(), ProjectContext::forJob($project->getKey(), null, null))->getKey())
            ->toBe($skill->getKey())
            ->and(fn () => $action->handle($skill->getKey(), ProjectContext::forJob($otherProject->getKey(), null, null)))
            ->toThrow(ModelNotFoundException::class);
    });
});
