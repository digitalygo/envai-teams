<?php

declare(strict_types=1);

use App\Actions\v1\ProjectSkill\StoreProjectSkillAction;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Support\Collection;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Store project skill endpoint', function (): void {
    it('creates project-owned skills with exact Markdown and a prefixed id', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $token = projectToken($project);
        $content = "\n  # Title café 🧭  \n\n  Keep this whitespace.\n";

        $response = $this->withToken($token)
            ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                'name' => 'incident_response-v2',
                'description' => 'Operational steps',
                'content' => $content,
            ]);

        $response->assertCreated()
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.created_by_user_id', null)
            ->assertJsonPath('data.name', 'incident_response-v2')
            ->assertJsonPath('data.description', 'Operational steps')
            ->assertJsonPath('data.content', $content)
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

        expect($response->json('data.id'))->toStartWith('psk_')
            ->and(ProjectSkill::query()->where('project_id', $project->getKey())->sole()->content)->toBe($content)
            ->and(ProjectSkill::query()->where('project_id', $otherProject->getKey())->count())->toBe(0);
    });

    it('records the authenticated human as creator for an assigned project member', function (): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $user);

        $response = $this->actingAs($user)
            ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                'name' => 'handoff',
                'description' => '  Explains handoff steps  ',
                'content' => '# Handoff',
            ]);

        $response->assertCreated()
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.created_by_user_id', $user->getKey())
            ->assertJsonPath('data.description', '  Explains handoff steps  ');
    });

    it('allows the same name in another project and rejects duplicates in the current project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'operations',
        ]);

        $this->withToken(projectToken($project))
            ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                'name' => 'operations',
                'content' => '# Duplicate',
                'description' => 'A relevant description.',
            ])
            ->assertUnprocessable()
            ->assertJsonPath('error.details.name.0', 'The name has already been taken.');

        $this->app['auth']->forgetGuards();
        $this->flushHeaders()->withToken(projectToken($otherProject))
            ->postJson('/api/v1/projects/'.$otherProject->getKey().'/skills', [
                'name' => 'operations',
                'content' => '# Other project',
                'description' => 'Helps with operations in the other project.',
            ])
            ->assertCreated()
            ->assertJsonPath('data.name', 'operations');
    });

    it('rejects every reserved built-in skill name', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        foreach (ProjectSkill::RESERVED_NAMES as $name) {
            $this->withToken($token)
                ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                    'name' => $name,
                    'content' => '# Reserved',
                    'description' => 'A relevant description.',
                ])
                ->assertUnprocessable()
                ->assertJsonPath('error.details.name', ['The name is reserved.']);
        }

        expect(ProjectSkill::query()->count())->toBe(0);
    });

    it('validates the exact ASCII name format and 64 character limit', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        foreach (['Upper', '1starts_wrong', 'has.dot', str_repeat('a', 65)] as $name) {
            $this->withToken($token)
                ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                    'name' => $name,
                    'content' => '# Invalid name',
                    'description' => 'A relevant description.',
                ])
                ->assertUnprocessable()
                ->assertJsonPath('error.type', 'validation_error');
        }

        $this->withToken($token)
            ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                'name' => 'a-z_09',
                'content' => '# Valid name',
                'description' => 'Explains work with a valid title.',
            ])
            ->assertCreated()
            ->assertJsonPath('data.name', 'a-z_09');
    });

    it('rejects missing, blank, NUL-containing, or overlong Markdown content', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $payloads = [
            ['content' => '# Missing name'],
            ['name' => 'missing_content'],
            ['name' => 'blank_content', 'content' => "\u{2003}\t\n"],
            ['name' => 'nul_content', 'content' => "valid\0invalid"],
            ['name' => 'long_content', 'content' => str_repeat('λ', 65536)],
        ];

        foreach ($payloads as $payload) {
            $this->withToken($token)
                ->postJson('/api/v1/projects/'.$project->getKey().'/skills', $payload + ['description' => 'A relevant description.'])
                ->assertUnprocessable()
                ->assertJsonPath('error.type', 'validation_error');
        }

        expect(ProjectSkill::query()->count())->toBe(0);
    });

    it('rejects missing and Unicode-blank descriptions for new project skills', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        foreach ([
            [],
            ['description' => null],
            ['description' => ''],
            ['description' => "\u{2003}\u{00a0}\u{200B}\u{FEFF}"],
            ['description' => "\x00"],
        ] as $description) {
            $this->withToken($token)->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                'name' => 'new_skill',
                'content' => '# Valid text',
            ] + $description)->assertUnprocessable()
                ->assertJsonStructure(['error' => ['details' => ['description']]]);
        }
        expect(ProjectSkill::query()->count())->toBe(0);
    });

    it('rejects overlong descriptions and all body-supplied ownership or audit fields', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $invalidPayloads = [
            ['name' => 'long_description', 'description' => str_repeat('é', 65536), 'content' => '# Valid'],
            ['name' => 'nul_description', 'description' => "invalid\0text", 'content' => '# Valid'],
            ['name' => 'project_field', 'project_id' => Project::factory()->create()->getKey(), 'content' => '# Valid'],
            ['name' => 'creator_field', 'created_by_user_id' => User::factory()->create()->getKey(), 'content' => '# Valid'],
            ['name' => 'id_field', 'id' => 'psk_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'content' => '# Valid'],
            ['name' => 'user_field', 'user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'content' => '# Valid'],
            ['name' => 'workspace_field', 'workspace_id' => 'wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'content' => '# Valid'],
            ['name' => 'company_field', 'company_id' => 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV', 'content' => '# Valid'],
            ['name' => 'created_at_field', 'created_at' => '2026-10-27T10:00:00Z', 'content' => '# Valid'],
            ['name' => 'updated_at_field', 'updated_at' => '2026-10-27T10:00:00Z', 'content' => '# Valid'],
        ];

        foreach ($invalidPayloads as $payload) {
            $this->withToken($token)
                ->postJson('/api/v1/projects/'.$project->getKey().'/skills', $payload + ['description' => 'A relevant description.'])
                ->assertUnprocessable()
                ->assertJsonPath('error.type', 'validation_error');
        }

        expect(ProjectSkill::query()->count())->toBe(0);
    });

    it('returns 404 for another project key and 403 for a mismatched key header', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();

        $this->withToken(projectToken($otherProject))
            ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                'name' => 'wrong_scope',
                'content' => '# Wrong project',
            ])
            ->assertNotFound();

        $this->app['auth']->forgetGuards();
        $this->flushHeaders()->withToken(projectToken($project));
        $this->withHeader('X-Envai-Project-Id', $otherProject->getKey())
            ->postJson('/api/v1/projects/'.$project->getKey().'/skills', [
                'name' => 'wrong_header',
                'content' => '# Wrong header',
            ])
            ->assertForbidden();

        expect(ProjectSkill::query()->count())->toBe(0);
    });

    it('rejects unauthenticated and invalid bearer requests without session fallback', function (): void {
        $project = Project::factory()->create();
        $payload = ['name' => 'unauthenticated', 'content' => '# Not created'];

        $this->postJson('/api/v1/projects/'.$project->getKey().'/skills', $payload)
            ->assertUnauthorized();

        $this->app['auth']->forgetGuards();
        $this->flushHeaders();

        $this->actingAs(User::factory()->superAdmin()->create())
            ->withToken('envai_sk_invalid')
            ->postJson('/api/v1/projects/'.$project->getKey().'/skills', $payload)
            ->assertUnauthorized();

        expect(ProjectSkill::query()->count())->toBe(0);
    });

    it('creates through direct action handling using context for immutable ownership', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $user = User::factory()->create();
        $action = new StoreProjectSkillAction;

        $skill = $action->handle(new Collection([
            'name' => 'direct_action',
            'description' => 'Helps when called directly.',
            'content' => "# Direct\n",
            'project_id' => $otherProject->getKey(),
            'created_by_user_id' => $otherProject->getKey(),
        ]), ProjectContext::forJob($project->getKey(), null, $user->getKey()));

        expect($skill->project_id)->toBe($project->getKey())
            ->and($skill->created_by_user_id)->toBe($user->getKey())
            ->and($skill->content)->toBe("# Direct\n");
    });
});
