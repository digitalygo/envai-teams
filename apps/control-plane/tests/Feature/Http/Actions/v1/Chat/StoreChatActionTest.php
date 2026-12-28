<?php

declare(strict_types=1);

use App\Actions\v1\Chat\StoreChatAction;
use App\Models\Chat;
use App\Models\Project;
use App\Models\Team;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Validation\ValidationException;

describe('Store Chat endpoint', function (): void {
    it('rejects a chat without a team', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", []);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('team_id', 'error.details')
            ->assertJsonMissingPath('data');

        expect(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(0);
    });

    it('preserves a canonical 31 character team_id on chat creation', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        expect(strlen($team->getKey()))->toBe(31);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => $team->getKey(),
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.team_id', $team->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.created_by_user_id', null)
            ->assertJsonPath('data.title', null);

        $chat = Chat::query()->where('workspace_id', $workspace->getKey())->sole();
        expect($chat->team_id)->toBe($team->getKey());
        expect($chat->project_id)->toBe($project->getKey());
        expect($chat->title)->toBeNull();
    });

    it('sets the supplied title and compaction threshold in the same creation request', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => $team->getKey(),
            'title' => 'Client supplied title',
            'compaction_threshold' => 0.95,
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.title', 'Client supplied title')
            ->assertJsonPath('data.compaction_threshold', 0.95)
            ->assertJsonStructure(['data' => ['title']]);

        $chat = Chat::query()->where('workspace_id', $workspace->getKey())->sole();
        expect($chat->title)->toBe('Client supplied title')
            ->and($chat->compaction_threshold)->toBe(0.95);

        $this->withToken($token)->getJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey())
            ->assertOk()
            ->assertJsonPath('data.title', 'Client supplied title')
            ->assertJsonPath('data.compaction_threshold', 0.95);
    });

    it('uses the same title normalization as manual title updates', function (?string $value, ?string $expected): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $url = '/api/v1/workspaces/'.$workspace->getKey().'/chats';

        $created = $this->withToken($token)->postJson($url, [
            'team_id' => $team->getKey(),
            'title' => $value,
        ])->assertCreated()
            ->assertJsonPath('data.title', $expected)
            ->json('data.id');
        $manual = Chat::factory()->create([
            'project_id' => $project->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);

        $this->withToken($token)->putJson($url.'/'.$manual->getKey(), ['title' => $value])
            ->assertOk()
            ->assertJsonPath('data.title', $expected);

        expect(Chat::query()->findOrFail($created)->title)->toBe($expected)
            ->and($manual->fresh()->title)->toBe($expected);
    })->with([
        'explicit null' => [null, null],
        'empty' => ['', null],
        'blank' => ['   ', null],
        'padded title' => ['  Project delivery  ', 'Project delivery'],
        'maximum Unicode title' => [str_repeat('🚀', 255), str_repeat('🚀', 255)],
    ]);

    it('rejects the same invalid titles as manual title updates without creating a chat', function (mixed $title): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $existing = Chat::factory()->create([
            'project_id' => $project->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $url = '/api/v1/workspaces/'.$workspace->getKey().'/chats';

        $create = $this->withToken($token)->postJson($url, [
            'team_id' => $team->getKey(),
            'title' => $title,
        ])->assertUnprocessable()
            ->assertJsonValidationErrors('title', 'error.details');
        $update = $this->withToken($token)->putJson($url.'/'.$existing->getKey(), ['title' => $title])
            ->assertUnprocessable()
            ->assertJsonValidationErrors('title', 'error.details');

        expect($create->json('error.details.title'))->toBe($update->json('error.details.title'))
            ->and(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(1)
            ->and($existing->fresh()->title)->toBeNull();
    })->with([
        'number' => [123],
        'boolean' => [false],
        'array' => [['not a title']],
        'overlength' => [str_repeat('🚀', 256)],
    ]);

    it('rejects a team_id longer than 31 characters', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => str_repeat('t', 32),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.team_id', ['The team id field must not be greater than 31 characters.']);
    });

    it('rejects a non-string team_id', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => 123,
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.team_id', ['The team id field must be a string.']);
    });

    it('rejects a team_id of another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $foreignTeam = Team::factory()->create(['project_id' => $otherProject->getKey()]);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => $foreignTeam->getKey(),
            'title' => 'Cannot create in another project',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('team_id', 'error.details')
            ->assertJsonMissingPath('data');
    });

    it('rejects a nonexistent team_id', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => 'team_doesnotexist',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('team_id', 'error.details')
            ->assertJsonMissingPath('data');
    });

    it('rejects a soft-deleted team and leaves no chat behind', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $team->delete();

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => $team->getKey(),
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonValidationErrors('team_id', 'error.details')
            ->assertJsonMissingPath('data');

        expect(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(0);
    });

    it('rejects a deleted team inside the action transaction', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $team->delete();
        $context = ProjectContext::forJob($project->getKey(), null, null);

        expect(fn () => app(StoreChatAction::class)->handle(
            collect(['team_id' => $team->getKey()]),
            $workspace,
            $context,
        ))->toThrow(ValidationException::class);

        expect(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(0);
    });

    it('rejects workspace_id, project_id, created_by_user_id and user_id in the payload', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'workspace_id' => $workspace->getKey(),
            'project_id' => $otherProject->getKey(),
            'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ]);

        $response
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.workspace_id', ['The workspace id field is prohibited.'])
            ->assertJsonPath('error.details.project_id', ['The project id field is prohibited.'])
            ->assertJsonPath('error.details.created_by_user_id', ['The created by user id field is prohibited.'])
            ->assertJsonPath('error.details.user_id', ['The user id field is prohibited.'])
            ->assertJsonMissingPath('data');
    });

    it('returns 404 when the workspace belongs to another project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $otherProject->getKey()]);
        $team = Team::factory()->create(['project_id' => $otherProject->getKey()]);

        $response = $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", [
            'team_id' => $team->getKey(),
            'title' => 'Cannot create in another workspace',
        ]);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');

        expect(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(0);
    });

    it('returns 404 for a non-existent workspace', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->postJson('/api/v1/workspaces/wsp_doesnotexist/chats', []);

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        $response = $this->postJson("/api/v1/workspaces/{$workspace->getKey()}/chats", []);

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
