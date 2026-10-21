<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Company;
use App\Models\LlmModel;
use App\Models\Project;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Database\Seeders\ChatTitlePreviewSeeder;
use Illuminate\Support\Facades\DB;

function runPreviewSeederInLocal(): void
{
    app()->detectEnvironment(fn (): string => 'local');

    app(ChatTitlePreviewSeeder::class)->run();
}

function previewModel(string $id = 'openai/gpt-4.1-mini'): LlmModel
{
    return LlmModel::factory()->create([
        'id' => $id,
        'supported_parameters' => ['tools'],
    ]);
}

function previewFixtureCount(): array
{
    return [
        'users' => User::query()->count(),
        'companies' => Company::query()->count(),
        'projects' => Project::query()->count(),
        'workspaces' => Workspace::query()->count(),
        'agents' => AgentDefinition::query()->count(),
        'teams' => Team::query()->count(),
        'chats' => Chat::query()->count(),
    ];
}

it('does nothing outside the local environment', function (): void {
    app()->detectEnvironment(fn (): string => 'testing');

    User::factory()->create();

    app(ChatTitlePreviewSeeder::class)->run();

    expect(previewFixtureCount())->toBe([
        'users' => 1,
        'companies' => 0,
        'projects' => 0,
        'workspaces' => 0,
        'agents' => 0,
        'teams' => 0,
        'chats' => 0,
    ]);
});

it('creates the preview fixture owned by the sole local user', function (): void {
    $user = User::factory()->create();
    previewModel();

    runPreviewSeederInLocal();

    $workspace = Workspace::query()->firstOrFail();
    $orchestrator = AgentDefinition::query()->firstOrFail();
    $team = Team::query()->firstOrFail();
    $chat = Chat::query()->firstOrFail();

    expect($workspace->name)->toBe(ChatTitlePreviewSeeder::WORKSPACE_NAME)
        ->and($workspace->created_by_user_id)->toBe($user->getKey())
        ->and($orchestrator->name)->toBe(ChatTitlePreviewSeeder::AGENT_NAME)
        ->and($orchestrator->created_by_user_id)->toBe($user->getKey())
        ->and($orchestrator->project_id)->toBe($workspace->project_id)
        ->and($orchestrator->mode)->toBe('primary')
        ->and($orchestrator->model)->toBe('openai/gpt-4.1-mini')
        ->and($orchestrator->tools_enabled)->toBe([])
        ->and($orchestrator->external_tools_enabled)->toBe([])
        ->and($orchestrator->permissions)->toBe([])
        ->and($orchestrator->can_write_knowledge)->toBeFalse()
        ->and($orchestrator->can_write_skills)->toBeFalse()
        ->and($orchestrator->system_prompt)->toContain('set_chat_title')
        ->and($orchestrator->system_prompt)->toContain('italiano')
        ->and($team->name)->toBe(ChatTitlePreviewSeeder::TEAM_NAME)
        ->and($team->created_by_user_id)->toBe($user->getKey())
        ->and($team->project_id)->toBe($workspace->project_id)
        ->and($team->orchestrator_id)->toBe($orchestrator->getKey())
        ->and($chat->workspace_id)->toBe($workspace->getKey())
        ->and($chat->project_id)->toBe($workspace->project_id)
        ->and($chat->created_by_user_id)->toBe($user->getKey())
        ->and($chat->team_id)->toBe($team->getKey())
        ->and($chat->title)->toBeNull()
        ->and(DB::table('team_agents')->count())->toBe(0)
        ->and(User::query()->count())->toBe(1);
});

it('is idempotent and preserves the chat title and history', function (): void {
    User::factory()->create();
    previewModel();

    runPreviewSeederInLocal();

    $chat = Chat::query()->firstOrFail();
    $chat->title = 'Titolo umano';
    $chat->save();

    DB::table('chat_events')->insert([
        'id' => 'evt_preview_0000000000000001',
        'project_id' => $chat->project_id,
        'api_key_id' => ApiKey::factory()->create(['project_id' => $chat->project_id])->getKey(),
        'chat_id' => $chat->getKey(),
        'workspace_id' => $chat->workspace_id,
        'seq' => 1,
        'turn_id' => null,
        'type' => 'turn.completed',
        'ts' => now(),
        'agent' => null,
        'data' => '{}',
    ]);

    $ids = [
        'workspace' => Workspace::query()->value('id'),
        'orchestrator' => AgentDefinition::query()->value('id'),
        'team' => Team::query()->value('id'),
        'chat' => Chat::query()->value('id'),
    ];

    runPreviewSeederInLocal();

    expect(Workspace::query()->value('id'))->toBe($ids['workspace'])
        ->and(AgentDefinition::query()->value('id'))->toBe($ids['orchestrator'])
        ->and(Team::query()->value('id'))->toBe($ids['team'])
        ->and(Chat::query()->value('id'))->toBe($ids['chat'])
        ->and(previewFixtureCount())->toBe([
            'users' => 1,
            'companies' => 1,
            'projects' => 1,
            'workspaces' => 1,
            'agents' => 1,
            'teams' => 1,
            'chats' => 1,
        ])
        ->and(Chat::query()->firstOrFail()->title)->toBe('Titolo umano')
        ->and(DB::table('chat_events')->count())->toBe(1);
});

it('leaves an existing team and its orchestrator untouched', function (): void {
    $user = User::factory()->create();
    $company = Company::factory()->create(['created_by_user_id' => null]);
    $project = Project::factory()->create(['company_id' => $company->getKey()]);
    $existingOrchestrator = AgentDefinition::factory()->create([
        'project_id' => $project->getKey(),
        'created_by_user_id' => $user->getKey(),
        'name' => 'existing_orchestrator',
    ]);
    $existingTeam = Team::factory()->create([
        'project_id' => $project->getKey(),
        'created_by_user_id' => $user->getKey(),
        'name' => 'Existing team',
        'orchestrator_id' => $existingOrchestrator->getKey(),
    ]);
    previewModel();

    $teamBefore = Team::query()->findOrFail($existingTeam->getKey())->toArray();
    $orchestratorBefore = AgentDefinition::query()->findOrFail($existingOrchestrator->getKey())->toArray();

    runPreviewSeederInLocal();

    expect(Team::query()->findOrFail($existingTeam->getKey())->toArray())->toBe($teamBefore)
        ->and(AgentDefinition::query()->findOrFail($existingOrchestrator->getKey())->toArray())->toBe($orchestratorBefore)
        ->and(Team::query()->count())->toBe(2)
        ->and(AgentDefinition::query()->count())->toBe(2);
});

it('fails atomically when no sole user exists', function (): void {
    previewModel();

    expect(fn () => runPreviewSeederInLocal())->toThrow(RuntimeException::class);

    expect(previewFixtureCount())->toBe([
        'users' => 0,
        'companies' => 0,
        'projects' => 0,
        'workspaces' => 0,
        'agents' => 0,
        'teams' => 0,
        'chats' => 0,
    ]);
});

it('fails closed when more than one user exists', function (): void {
    User::factory()->count(2)->create();
    previewModel();

    expect(fn () => runPreviewSeederInLocal())->toThrow(RuntimeException::class);

    expect(previewFixtureCount())->toBe([
        'users' => 2,
        'companies' => 0,
        'projects' => 0,
        'workspaces' => 0,
        'agents' => 0,
        'teams' => 0,
        'chats' => 0,
    ]);
});

it('fails atomically when the catalog has no usable model', function (): void {
    User::factory()->create();

    expect(fn () => runPreviewSeederInLocal())->toThrow(RuntimeException::class);

    expect(previewFixtureCount())->toBe([
        'users' => 1,
        'companies' => 0,
        'projects' => 0,
        'workspaces' => 0,
        'agents' => 0,
        'teams' => 0,
        'chats' => 0,
    ]);
});

it('skips candidate models that are sunset and keeps the catalog order', function (): void {
    User::factory()->create();

    LlmModel::factory()->create([
        'id' => 'openai/gpt-4.1-mini',
        'supported_parameters' => ['tools'],
        'sunset_at' => now()->subDay(),
    ]);
    previewModel('openai/gpt-5.4-mini');

    runPreviewSeederInLocal();

    expect(AgentDefinition::query()->firstOrFail()->model)->toBe('openai/gpt-5.4-mini');
});

it('skips candidate models that cannot use tools and keeps the catalog order', function (): void {
    User::factory()->create();

    LlmModel::factory()->create([
        'id' => 'openai/gpt-4.1-mini',
        'supported_parameters' => ['temperature'],
    ]);
    previewModel('openai/gpt-5.4-mini');

    runPreviewSeederInLocal();

    expect(AgentDefinition::query()->firstOrFail()->model)->toBe('openai/gpt-5.4-mini');
});

it('falls back to the cheapest available tools-capable model', function (): void {
    User::factory()->create();

    LlmModel::factory()->create([
        'id' => 'custom/expensive-tools',
        'supported_parameters' => ['tools'],
        'pricing' => ['prompt' => '0.5'],
    ]);
    LlmModel::factory()->create([
        'id' => 'custom/cheap-tools',
        'supported_parameters' => ['tools'],
        'pricing' => ['prompt' => '0.0001'],
    ]);
    LlmModel::factory()->create([
        'id' => 'custom/no-tools',
        'pricing' => ['prompt' => '0.00001'],
    ]);
    LlmModel::factory()->create([
        'id' => 'custom/unavailable-tools',
        'supported_parameters' => ['tools'],
        'pricing' => ['prompt' => '0.00002'],
        'upstream_available' => false,
    ]);

    runPreviewSeederInLocal();

    expect(AgentDefinition::query()->firstOrFail()->model)->toBe('custom/cheap-tools');
});
