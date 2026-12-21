<?php

declare(strict_types=1);

use App\Actions\v1\ProjectSkill\UpdateProjectSkillAction;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Collection;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Update project skill endpoint', function (): void {
    it('partially updates allowed fields and preserves Markdown whitespace exactly', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'incident_response',
            'description' => 'Old description',
            'content' => '# Old content',
        ]);
        $content = "\n  ## Updated café 🧭  \n\n  Exact spacing remains.\n";

        $response = $this->withToken($token)
            ->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), [
                'name' => 'incident_response-v2',
                'content' => $content,
            ]);

        $response->assertOk()
            ->assertJsonPath('data.id', $skill->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.name', 'incident_response-v2')
            ->assertJsonPath('data.description', 'Old description')
            ->assertJsonPath('data.content', $content);

        expect($skill->fresh()->content)->toBe($content);
    });

    it('allows an assigned human to update a skill without changing its project or creator', function (): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $user);
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => User::factory()->create()->getKey(),
        ]);

        $response = $this->actingAs($user)
            ->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), [
                'description' => 'Updated by member',
            ]);

        $response->assertOk()
            ->assertJsonPath('data.description', 'Updated by member')
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.created_by_user_id', $skill->created_by_user_id)
            ->assertJsonPath('data.content', $skill->content);
    });

    it('allows retaining the current name and rejects duplicate or reserved names', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $token = projectToken($project);
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'current_name',
            'description' => 'Use when renaming the skill.',
        ]);
        ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'taken_name',
        ]);
        ProjectSkill::factory()->create([
            'project_id' => $otherProject->getKey(),
            'name' => 'foreign_name',
        ]);

        $this->withToken($token)
            ->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), [
                'name' => 'current_name',
            ])
            ->assertOk()
            ->assertJsonPath('data.name', 'current_name');

        $this->withToken($token)
            ->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), [
                'name' => 'taken_name',
            ])
            ->assertUnprocessable()
            ->assertJsonPath('error.details.name.0', 'The name has already been taken.');

        $this->withToken($token)
            ->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), [
                'name' => 'filesystem',
            ])
            ->assertUnprocessable()
            ->assertJsonPath('error.details.name', ['The name is reserved.']);

        expect(ProjectSkill::query()->whereKey($skill->getKey())->value('name'))->toBe('current_name');
    });

    it('rejects invalid names, content bounds, and body-supplied ownership fields', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);
        $invalidPayloads = [
            ['name' => ''],
            ['name' => 'Upper'],
            ['name' => str_repeat('a', 65)],
            ['content' => "\u{2003}\n"],
            ['content' => "valid\0invalid"],
            ['content' => str_repeat('文', 65536)],
            ['description' => str_repeat('é', 65536)],
            ['description' => "invalid\0text"],
            ['description' => null],
            ['description' => "\u{2003}\u{200B}\u{FEFF}"],
            ['project_id' => Project::factory()->create()->getKey()],
            ['created_by_user_id' => User::factory()->create()->getKey()],
            ['id' => 'psk_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
            ['user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
            ['workspace_id' => 'wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
            ['company_id' => 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
            ['created_at' => '2026-10-27T10:00:00Z'],
            ['updated_at' => '2026-10-27T10:00:00Z'],
        ];

        foreach ($invalidPayloads as $payload) {
            $this->withToken($token)
                ->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), $payload)
                ->assertUnprocessable()
                ->assertJsonPath('error.type', 'validation_error');
        }

        expect($skill->fresh()->name)->toBe($skill->name);
    });

    it('keeps a legacy skill readable and requires a description before updating it', function (): void {
        $project = Project::factory()->create();
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'description' => null,
            'content' => '# Legacy',
        ]);
        $path = '/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey();
        $this->withToken(projectToken($project))->getJson($path)
            ->assertOk()->assertJsonPath('data.description', null);

        $this->putJson($path, ['content' => '# Not saved'])->assertUnprocessable()
            ->assertJsonStructure(['error' => ['details' => ['description']]]);
        expect($skill->fresh()->content)->toBe('# Legacy');
        $this->putJson($path, ['description' => 'Use this when upgrading.', 'content' => '# Updated'])
            ->assertOk()->assertJsonPath('data.description', 'Use this when upgrading.')
            ->assertJsonPath('data.content', '# Updated');
    });

    it('returns 404 for cross-project ids and 403 for a mismatched project header without changes', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'content' => 'must remain private',
        ]);

        $this->withToken(projectToken($otherProject))
            ->putJson('/api/v1/projects/'.$otherProject->getKey().'/skills/'.$skill->getKey(), [
                'content' => '# Cross-project write',
            ])
            ->assertNotFound();

        $this->app['auth']->forgetGuards();
        $this->flushHeaders()->withToken(projectToken($project));

        $this->withHeader('X-Envai-Project-Id', $otherProject->getKey())
            ->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), [
                'content' => '# Header mismatch',
            ])
            ->assertForbidden();

        expect($skill->fresh()->content)->toBe('must remain private');
    });

    it('rejects unauthenticated and invalid bearer requests without session fallback', function (): void {
        $project = Project::factory()->create();
        $skill = ProjectSkill::factory()->create(['project_id' => $project->getKey()]);

        $this->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), [
            'content' => '# Anonymous',
        ])->assertUnauthorized();

        $this->app['auth']->forgetGuards();
        $this->flushHeaders();

        $this->actingAs(User::factory()->superAdmin()->create())
            ->withToken('envai_sk_invalid')
            ->putJson('/api/v1/projects/'.$project->getKey().'/skills/'.$skill->getKey(), [
                'content' => '# Invalid bearer',
            ])
            ->assertUnauthorized();

        expect($skill->fresh()->content)->not->toBe('# Anonymous');
    });

    it('scopes direct action updates by id and project and ignores ownership fields', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $creator = User::factory()->create();
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $creator->getKey(),
            'name' => 'before',
            'description' => 'Use before saving.',
        ]);
        $action = new UpdateProjectSkillAction;
        $context = ProjectContext::forJob($project->getKey(), null, null);

        $updated = $action->handle(new Collection([
            'name' => 'after',
            'content' => '# New content',
            'project_id' => $otherProject->getKey(),
            'created_by_user_id' => $otherProject->getKey(),
        ]), $skill->getKey(), $context);

        expect($updated->project_id)->toBe($project->getKey())
            ->and($updated->created_by_user_id)->toBe($creator->getKey())
            ->and($updated->name)->toBe('after')
            ->and($updated->content)->toBe('# New content');

        expect(fn () => $action->handle(new Collection(['content' => '# No access']), $skill->getKey(), ProjectContext::forJob($otherProject->getKey(), null, null)))
            ->toThrow(ModelNotFoundException::class);
    });
});
