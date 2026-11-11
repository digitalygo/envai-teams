<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Models\Team;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

function withoutProjectChatCronMigrationForTightening(callable $callback): void
{
    $migration = require database_path('migrations/2026_10_25_000001_create_project_chat_crons_tables.php');

    DB::transaction(function () use ($callback, $migration): void {
        $migration->down();
        $callback();
        $migration->up();
    });
}

function tighteningColumn(string $table, string $column): array
{
    return collect(Schema::getColumns($table))->firstWhere('name', $column);
}

function tighteningForeign(string $table, array $columns): ?array
{
    return collect(Schema::getForeignKeys($table))->firstWhere('columns', $columns);
}

function tighteningRejects(callable $write): void
{
    expect(function () use ($write): void {
        DB::beginTransaction();

        try {
            $write();
        } finally {
            DB::rollBack();
        }
    })->toThrow(QueryException::class);
}

describe('final project tenancy tightening', function (): void {
    it('requires project and key provenance on every active runtime record', function (): void {
        foreach ([
            'api_keys',
            'workspaces',
            'agent_definitions',
            'teams',
            'team_agents',
            'chats',
            'project_tools',
            'completions',
            'execution_turn_journal',
            'ai_usage_scopes',
            'ai_invocations',
            'wiki_operations',
            'wiki_sources',
            'chat_message_inputs',
            'chat_contexts',
            'chat_events',
            'chat_attachments',
            'image_generation_requests',
            'image_uploads',
        ] as $table) {
            expect(tighteningColumn($table, 'project_id')['nullable'])->toBeFalse();
        }

        foreach ([
            'completions',
            'execution_turn_journal',
            'ai_usage_scopes',
            'ai_invocations',
            'wiki_operations',
            'wiki_sources',
            'chat_message_inputs',
            'chat_events',
            'chat_attachments',
            'image_generation_requests',
            'image_uploads',
        ] as $table) {
            expect(tighteningColumn($table, 'api_key_id')['nullable'])->toBeFalse();
        }

        expect(tighteningColumn('completions', 'created_by_user_id')['nullable'])->toBeTrue()
            ->and(tighteningColumn('chat_events', 'actor_api_key_id')['nullable'])->toBeTrue()
            ->and(tighteningColumn('execution_turn_journal', 'actor_user_id')['nullable'])->toBeTrue()
            ->and(tighteningColumn('image_generation_requests', 'idempotency_key_hash')['nullable'])->toBeTrue();
    });

    it('proves chat and workspace agreement through composite keys', function (): void {
        foreach ([
            'completions',
            'execution_turn_journal',
            'ai_usage_scopes',
            'chat_contexts',
            'chat_events',
            'chat_message_inputs',
            'chat_attachments',
        ] as $table) {
            $agreement = tighteningForeign($table, ['chat_id', 'workspace_id', 'project_id']);

            expect($agreement)->not->toBeNull()
                ->and($agreement['foreign_table'])->toBe('chats');
        }

        foreach (['chat_events', 'chat_message_inputs'] as $table) {
            $workspace = tighteningForeign($table, ['workspace_id', 'project_id']);

            expect($workspace)->not->toBeNull()
                ->and($workspace['foreign_table'])->toBe('workspaces');
        }

        $upload = tighteningForeign('image_uploads', ['request_id', 'project_id']);

        expect($upload)->not->toBeNull()
            ->and($upload['foreign_table'])->toBe('image_generation_requests')
            ->and($upload['on_delete'])->toBe('cascade')
            ->and(Schema::hasIndex('chats', 'chats_id_workspace_project_unique'))->toBeTrue()
            ->and(Schema::hasIndex('image_generation_requests', 'image_generation_requests_id_project_id_unique'))->toBeTrue();
    });

    it('rejects a completion whose chat belongs to another workspace of the same project', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $key = ApiKey::factory()->create(['project_id' => $project->getKey()]);

        tighteningRejects(fn (): bool => DB::table('completions')->insert([
            'id' => 'cmpl_'.(string) Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'workspace_id' => $otherWorkspace->getKey(),
            'chat_id' => $chat->getKey(),
            'team_id' => $team->getKey(),
            'usage' => json_encode([], JSON_THROW_ON_ERROR),
            'models_subagents' => json_encode([], JSON_THROW_ON_ERROR),
            'started_at' => now(),
            'status' => 'succeeded',
            'created_at' => now(),
            'updated_at' => now(),
        ]));
    });

    it('rejects a chat event whose workspace disagrees with its chat', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $otherWorkspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $key = ApiKey::factory()->create(['project_id' => $project->getKey()]);

        tighteningRejects(fn (): bool => DB::table('chat_events')->insert([
            'id' => 'evt_'.(string) Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'actor_api_key_id' => null,
            'chat_id' => $chat->getKey(),
            'workspace_id' => $otherWorkspace->getKey(),
            'seq' => 1,
            'turn_id' => null,
            'type' => 'turn.started',
            'ts' => now(),
            'agent' => null,
            'data' => json_encode([], JSON_THROW_ON_ERROR),
        ]));
    });

    it('rejects an upload bound to another project generation', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $key = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $generation = ImageGenerationRequestRecord::factory()->create([
            'project_id' => $otherProject->getKey(),
        ]);

        tighteningRejects(function () use ($project, $key, $generation): void {
            DB::table('image_uploads')->insert([
                'id' => 'igu_'.(string) Str::ulid(),
                'project_id' => $project->getKey(),
                'api_key_id' => $key->getKey(),
                'created_by_user_id' => null,
                'disk' => 'local',
                'file_path' => 'uploads/mismatch.png',
                'mime_type' => 'image/png',
                'size' => 1,
                'original_filename' => 'mismatch.png',
                'expires_at' => now()->addDay(),
                'request_id' => $generation->getKey(),
                'status' => 'ready',
                'created_at' => now(),
                'updated_at' => now(),
            ]);
        });
    });

    it('keeps closed tombstones bound to their project', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);

        $chat->delete();

        expect(Chat::withTrashed()->findOrFail($chat->getKey())->project_id)->toBe($project->getKey());

        tighteningRejects(fn (): int => DB::table('chats')->where('id', $chat->getKey())->update(['project_id' => null]));
    });

    it('fails transactionally on legacy rows without project and leaves rows and schema unchanged', function (): void {
        withoutProjectChatCronMigrationForTightening(function (): void {
            $migration = require database_path('migrations/2026_10_20_000007_tighten_project_tenancy.php');
            $project = Project::factory()->create();
            $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
            $team = Team::factory()->create(['project_id' => $project->getKey()]);
            $chat = Chat::factory()->create([
                'workspace_id' => $workspace->getKey(),
                'project_id' => $project->getKey(),
                'team_id' => $team->getKey(),
            ]);
            $legacyChat = 'cht_'.(string) Str::ulid();
            $legacyCompletion = 'cmpl_'.(string) Str::ulid();

            $migration->down();

            DB::table('chats')->insert([
                'id' => $legacyChat,
                'workspace_id' => $workspace->getKey(),
                'team_id' => $team->getKey(),
                'project_id' => null,
                'created_by_user_id' => null,
                'title' => 'Legacy chat',
                'created_at' => now(),
                'updated_at' => now(),
            ]);

            DB::table('completions')->insert([
                'id' => $legacyCompletion,
                'workspace_id' => $workspace->getKey(),
                'chat_id' => $chat->getKey(),
                'team_id' => $team->getKey(),
                'project_id' => null,
                'api_key_id' => null,
                'created_by_user_id' => null,
                'models_subagents' => json_encode([], JSON_THROW_ON_ERROR),
                'started_at' => now(),
                'usage' => json_encode([], JSON_THROW_ON_ERROR),
                'status' => 'succeeded',
                'created_at' => now(),
                'updated_at' => now(),
            ]);

            expect(fn () => $migration->up())
                ->toThrow(RuntimeException::class, 'Final project tenancy tightening preflight failed');

            expect(tighteningColumn('chats', 'project_id')['nullable'])->toBeTrue()
                ->and(tighteningColumn('completions', 'api_key_id')['nullable'])->toBeTrue()
                ->and(Schema::hasIndex('chats', 'chats_id_workspace_project_unique'))->toBeFalse()
                ->and(Schema::hasIndex('image_generation_requests', 'image_generation_requests_id_project_id_unique'))->toBeFalse()
                ->and(tighteningForeign('completions', ['chat_id', 'workspace_id', 'project_id']))->toBeNull()
                ->and(DB::table('chats')->where('id', $legacyChat)->whereNull('project_id')->exists())->toBeTrue()
                ->and(DB::table('completions')->where('id', $legacyCompletion)->whereNull('project_id')->exists())->toBeTrue();

            DB::table('completions')->where('id', $legacyCompletion)->delete();
            DB::table('chats')->where('id', $legacyChat)->delete();

            $migration->up();

            expect(tighteningColumn('chats', 'project_id')['nullable'])->toBeFalse()
                ->and(tighteningColumn('completions', 'api_key_id')['nullable'])->toBeFalse()
                ->and(Schema::hasIndex('chats', 'chats_id_workspace_project_unique'))->toBeTrue();
        });
    });

    it('rolls back a coherent transaction when a final invalid insert is rejected', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $key = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $valid = 'cmpl_'.(string) Str::ulid();

        expect(function () use ($project, $workspace, $team, $chat, $key, $valid): void {
            DB::transaction(function () use ($project, $workspace, $team, $chat, $key, $valid): void {
                DB::table('completions')->insert([
                    'id' => $valid,
                    'workspace_id' => $workspace->getKey(),
                    'chat_id' => $chat->getKey(),
                    'team_id' => $team->getKey(),
                    'project_id' => $project->getKey(),
                    'api_key_id' => $key->getKey(),
                    'created_by_user_id' => null,
                    'models_subagents' => json_encode([], JSON_THROW_ON_ERROR),
                    'started_at' => now(),
                    'usage' => json_encode([], JSON_THROW_ON_ERROR),
                    'status' => 'succeeded',
                    'created_at' => now(),
                    'updated_at' => now(),
                ]);

                DB::table('completions')->insert([
                    'id' => 'cmpl_'.(string) Str::ulid(),
                    'workspace_id' => $workspace->getKey(),
                    'chat_id' => $chat->getKey(),
                    'team_id' => $team->getKey(),
                    'project_id' => null,
                    'api_key_id' => $key->getKey(),
                    'created_by_user_id' => null,
                    'models_subagents' => json_encode([], JSON_THROW_ON_ERROR),
                    'started_at' => now(),
                    'usage' => json_encode([], JSON_THROW_ON_ERROR),
                    'status' => 'succeeded',
                    'created_at' => now(),
                    'updated_at' => now(),
                ]);
            });
        })->toThrow(QueryException::class);

        expect(DB::table('completions')->where('id', $valid)->exists())->toBeFalse();
    });
});
