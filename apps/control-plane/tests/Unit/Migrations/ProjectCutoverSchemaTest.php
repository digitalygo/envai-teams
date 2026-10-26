<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Completion;
use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

function columnNames(string $table): array
{
    return collect(Schema::getColumns($table))->pluck('name')->all();
}

function foreignKey(string $table, array $columns): ?array
{
    return collect(Schema::getForeignKeys($table))
        ->first(fn (array $key): bool => $key['columns'] === $columns);
}

function completionInProject(Project $project, array $attributes = []): Completion
{
    $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

    return Completion::factory()->create([
        'workspace_id' => $workspace->getKey(),
        ...$attributes,
    ]);
}

describe('project cutover schema', function (): void {
    it('adds project scope, creator audit and tombstones to the core resources', function (): void {
        expect(columnNames('api_keys'))->toContain('project_id', 'created_by_user_id', 'token_hash', 'expires_at', 'revoked_at')
            ->and(columnNames('api_keys'))->not->toContain('user_id')
            ->and(columnNames('workspaces'))->toContain('project_id', 'created_by_user_id', 'deleted_at')
            ->and(columnNames('chats'))->toContain('project_id', 'created_by_user_id', 'deleted_at')
            ->and(columnNames('teams'))->toContain('project_id', 'created_by_user_id', 'deleted_at')
            ->and(columnNames('agent_definitions'))->toContain('project_id', 'created_by_user_id', 'deleted_at')
            ->and(columnNames('team_agents'))->toContain('project_id')
            ->and(columnNames('team_agents'))->not->toContain('user_id');

        expect(foreignKey('api_keys', ['project_id'])['on_delete'])->toBe('restrict')
            ->and(foreignKey('api_keys', ['created_by_user_id'])['on_delete'])->toBe('set null')
            ->and(foreignKey('workspaces', ['created_by_user_id'])['on_delete'])->toBe('set null')
            ->and(foreignKey('chats', ['workspace_id', 'project_id'])['foreign_table'])->toBe('workspaces')
            ->and(foreignKey('chats', ['team_id', 'project_id'])['foreign_table'])->toBe('teams')
            ->and(foreignKey('teams', ['orchestrator_id', 'project_id'])['foreign_table'])->toBe('agent_definitions')
            ->and(foreignKey('team_agents', ['team_id', 'project_id'])['foreign_table'])->toBe('teams')
            ->and(foreignKey('team_agents', ['agent_definition_id', 'project_id'])['foreign_table'])->toBe('agent_definitions');
    });

    it('replaces the user tool registry with project tools', function (): void {
        expect(columnNames('project_tools'))->toContain('project_id', 'name', 'created_by_user_id', 'deleted_at')
            ->and(columnNames('project_tools'))->not->toContain('user_id', 'workspace_id')
            ->and(Schema::hasTable('user_tools'))->toBeFalse()
            ->and(Schema::hasIndex('project_tools', 'project_tools_project_id_name_unique'))->toBeTrue();
    });

    it('adds project and key provenance to the runtime records', function (): void {
        foreach ([
            'completions',
            'execution_turn_journal',
            'ai_usage_scopes',
            'ai_invocations',
            'wiki_operations',
            'wiki_sources',
            'chat_message_inputs',
            'image_generation_requests',
            'image_uploads',
            'chat_attachments',
        ] as $table) {
            expect(columnNames($table))->toContain('project_id', 'api_key_id');
            expect(columnNames($table))->not->toContain('user_id');
        }

        expect(columnNames('chat_contexts'))->toContain('project_id')
            ->and(columnNames('chat_events'))->toContain('project_id', 'api_key_id', 'actor_api_key_id')
            ->and(columnNames('completions'))->toContain('created_by_user_id')
            ->and(columnNames('execution_turn_journal'))->toContain('actor_user_id')
            ->and(columnNames('ai_usage_scopes'))->toContain('actor_user_id')
            ->and(columnNames('ai_invocations'))->toContain('actor_user_id')
            ->and(columnNames('wiki_operations'))->toContain('actor_user_id')
            ->and(columnNames('wiki_sources'))->toContain('created_by_user_id')
            ->and(columnNames('chat_message_inputs'))->toContain('actor_user_id')
            ->and(columnNames('chat_attachments'))->toContain('created_by_user_id')
            ->and(columnNames('image_generation_requests'))->toContain('created_by_user_id')
            ->and(columnNames('image_uploads'))->toContain('created_by_user_id');
    });

    it('keeps the media object journal free of tenant identifiers', function (): void {
        expect(columnNames('media_storage_objects'))->not->toContain('project_id', 'api_key_id', 'user_id', 'created_by_user_id');
    });

    it('adds the cleanup intent metadata without content', function (): void {
        expect(columnNames('content_cleanup_intents'))->toBe([
            'id',
            'kind',
            'company_id',
            'project_id',
            'workspace_id',
            'chat_id',
            'status',
            'attempts',
            'deadline_at',
            'started_at',
            'finished_at',
            'last_error_code',
            'created_at',
            'updated_at',
        ]);
    });

    it('adds the media billing aggregate with exact totals and no generation identifiers', function (): void {
        expect(columnNames('media_billing_aggregates'))->toContain(
            'project_id',
            'api_key_id',
            'admission_day',
            'currency',
            'cost_category',
            'priced_total',
            'priced_observations',
            'unknown_observations',
        )->not->toContain('generation_id', 'request_id', 'provider_request_id');

        expect(Schema::hasIndex('media_billing_aggregates', 'media_billing_aggregates_scope_unique'))->toBeTrue();
    });

    it('exposes the live media contribution marker for delta accounting', function (): void {
        expect(columnNames('image_generation_requests'))->toContain(
            'billing_contribution_amount',
            'billing_contribution_currency',
            'billing_contribution_category',
            'billing_contribution_provenance',
        );
    });

    it('rejects a completion whose key belongs to another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $foreignKey = ApiKey::factory()->create(['project_id' => $otherProject->getKey()]);

        expect(function () use ($project, $workspace, $team, $chat, $foreignKey): void {
            DB::beginTransaction();

            try {
                Completion::factory()->create([
                    'project_id' => $project->getKey(),
                    'api_key_id' => $foreignKey->getKey(),
                    'workspace_id' => $workspace->getKey(),
                    'chat_id' => $chat->getKey(),
                    'team_id' => $team->getKey(),
                ]);
            } finally {
                DB::rollBack();
            }
        })->toThrow(QueryException::class);
    });

    it('rejects a team member whose agent belongs to another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $foreignAgent = AgentDefinition::factory()->create(['project_id' => $otherProject->getKey()]);

        expect(function () use ($project, $team, $foreignAgent): void {
            DB::beginTransaction();

            try {
                DB::table('team_agents')->insert([
                    'team_id' => $team->getKey(),
                    'project_id' => $project->getKey(),
                    'agent_definition_id' => $foreignAgent->getKey(),
                    'position' => 1,
                    'created_at' => now(),
                    'updated_at' => now(),
                ]);
            } finally {
                DB::rollBack();
            }
        })->toThrow(QueryException::class);
    });

    it('rejects a billing aggregate whose key belongs to another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $foreignKey = ApiKey::factory()->create(['project_id' => $otherProject->getKey()]);

        expect(function () use ($project, $foreignKey): void {
            DB::beginTransaction();

            try {
                DB::table('media_billing_aggregates')->insert([
                    'id' => 'mba_'.(string) Str::ulid(),
                    'project_id' => $project->getKey(),
                    'api_key_id' => $foreignKey->getKey(),
                    'admission_day' => now()->toDateString(),
                    'currency' => 'USD',
                    'cost_category' => 'image_generation',
                    'priced_total' => 0,
                    'priced_observations' => 0,
                    'unknown_observations' => 0,
                    'created_at' => now(),
                    'updated_at' => now(),
                ]);
            } finally {
                DB::rollBack();
            }
        })->toThrow(QueryException::class);
    });

    it('preserves completions and nulls the creator audit when the creator is deleted', function (): void {
        $project = Project::factory()->create();
        $creator = User::factory()->create();
        $completion = completionInProject($project, [
            'created_by_user_id' => $creator->getKey(),
        ]);

        $creator->delete();

        $fresh = Completion::query()->find($completion->getKey());

        expect($fresh)->not->toBeNull()
            ->and($fresh->created_by_user_id)->toBeNull()
            ->and($fresh->project_id)->toBe($project->getKey())
            ->and($fresh->api_key_id)->not->toBeNull();
    });

    it('keeps accounting rows when a workspace is soft deleted', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
        ]);

        $workspace->delete();

        expect(Completion::query()->find($completion->getKey()))->not->toBeNull();
    });

    it('keeps the soft-deleted resources addressable only through withTrashed', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $tool = ProjectTool::factory()->create(['project_id' => $project->getKey()]);

        $workspace->delete();
        $team->delete();
        $agent->delete();
        $tool->delete();

        expect(Workspace::query()->find($workspace->getKey()))->toBeNull()
            ->and(Team::query()->find($team->getKey()))->toBeNull()
            ->and(AgentDefinition::query()->find($agent->getKey()))->toBeNull()
            ->and(ProjectTool::query()->find($tool->getKey()))->toBeNull()
            ->and(Workspace::withTrashed()->find($workspace->getKey()))->not->toBeNull()
            ->and(Team::withTrashed()->find($team->getKey()))->not->toBeNull()
            ->and(AgentDefinition::withTrashed()->find($agent->getKey()))->not->toBeNull()
            ->and(ProjectTool::withTrashed()->find($tool->getKey()))->not->toBeNull();
    });

    it('exposes the project and completion relations on the cutover graph', function (): void {
        $project = Project::factory()->create();
        $creator = User::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create([
            'project_id' => $project->getKey(),
            'orchestrator_id' => $agent->getKey(),
        ]);
        $tool = ProjectTool::factory()->create(['project_id' => $project->getKey()]);
        $key = ApiKey::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $creator->getKey(),
        ]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
            'created_by_user_id' => $creator->getKey(),
        ]);
        $completion = Completion::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'team_id' => $team->getKey(),
            'created_by_user_id' => $creator->getKey(),
        ]);

        expect($project->apiKeys->pluck('id')->all())->toBe([$key->getKey()])
            ->and($project->workspaces->pluck('id')->all())->toBe([$workspace->getKey()])
            ->and($project->chats->pluck('id')->all())->toBe([$chat->getKey()])
            ->and($project->agentDefinitions->pluck('id')->all())->toBe([$agent->getKey()])
            ->and($project->teams->pluck('id')->all())->toBe([$team->getKey()])
            ->and($project->tools->pluck('id')->all())->toBe([$tool->getKey()])
            ->and($project->completions->pluck('id')->all())->toBe([$completion->getKey()]);

        expect($completion->project->getKey())->toBe($project->getKey())
            ->and($completion->apiKey->getKey())->toBe($key->getKey())
            ->and($completion->creator->getKey())->toBe($creator->getKey())
            ->and($completion->workspace->getKey())->toBe($workspace->getKey())
            ->and($completion->chat->getKey())->toBe($chat->getKey())
            ->and($completion->team->getKey())->toBe($team->getKey());
    });

    it('keeps the image creator audit nullable when the creator is deleted', function (): void {
        $project = Project::factory()->create();
        $creator = User::factory()->create();
        $key = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $id = 'igr_'.(string) Str::ulid();

        DB::table('image_generation_requests')->insert([
            'id' => $id,
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'created_by_user_id' => $creator->getKey(),
            'status' => 'accepted',
            'provider' => 'replicate',
            'model' => 'vendor/model',
            'provider_driver' => 'driver',
            'model_driver' => 'driver',
            'webhook_url' => 'https://example.invalid/webhook',
            'callback_token' => 'token',
            'created_at' => now(),
            'updated_at' => now(),
            'expires_at' => now()->addHours(2),
        ]);

        $creator->delete();

        $row = DB::table('image_generation_requests')->where('id', $id)->first();

        expect($row)->not->toBeNull();
        expect($row->created_by_user_id)->toBeNull();
    });
});
