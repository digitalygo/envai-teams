<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Models\AiUsageScope;
use App\Models\Chat;
use App\Models\WikiOperation;
use App\Models\WikiOperationFile;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Wiki\OperationService;
use App\Services\Wiki\WikiActor;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class WikiFixtures
{
    public static function source(Workspace $workspace, array $overrides = []): WikiSource
    {
        $id = 'wsrc_'.Str::ulid();
        $source = WikiSource::query()->create(array_merge(['id' => $id, 'workspace_id' => $workspace->id, 'user_id' => $workspace->user_id, 'original_name' => 'source.md', 'mime_type' => 'text/plain', 'byte_size' => 4, 'original_sha256' => hash('sha256', 'text'), 'storage_disk' => 'wiki-test', 'storage_key' => $id, 'canonical_raw_path' => 'raw/'.$id.'.md', 'lifecycle' => 'inbox', 'conversion_status' => 'completed', 'indexing_status' => 'pending', 'ffs_handle' => 'doc-'.$id, 'ffs_revision' => 1, 'ffs_checksum' => hash('sha256', 'text')], $overrides));
        AiUsageScope::query()->create(['user_id' => $workspace->user_id, 'workspace_id' => $workspace->id, 'origin_type' => 'upload', 'origin_id' => $source->id, 'status' => 'closed']);

        return $source;
    }

    public static function operation(Workspace $workspace, string $kind = 'inbox'): WikiOperation
    {
        $operation = app(OperationService::class)->accept($workspace, $kind, 'https://hooks.example/wiki', (string) Str::uuid());
        $operation->update(['status' => 'running', 'claim_token' => (string) Str::uuid(), 'fence' => 1, 'phase' => $kind === 'sync' ? 'inbox' : $kind, 'lease_expires_at' => now()->addMinutes(2), 'phase_results' => [$kind === 'sync' ? 'inbox' : $kind => ['snapshot_at' => now()->toISOString(), 'status' => 'running']]]);

        return $operation;
    }

    public static function assign(WikiOperation $operation, WikiSource $source, int $ordinal = 1): WikiOperationFile
    {
        return WikiOperationFile::query()->create(['operation_id' => $operation->id, 'workspace_id' => $source->workspace_id, 'file_id' => $source->id, 'phase' => $operation->phase, 'ordinal' => $ordinal, 'batch_index' => 0, 'assigned_path' => $operation->phase.'/'.$source->id.'.md', 'source_revision' => $source->source_revision]);
    }

    public static function retrieval(Workspace $workspace): WikiActor
    {
        $chat = Chat::factory()->create(['user_id' => $workspace->user_id, 'workspace_id' => $workspace->id]);
        $turn = 'turn_'.Str::ulid();
        AiUsageScope::query()->create(['user_id' => $workspace->user_id, 'workspace_id' => $workspace->id, 'chat_id' => $chat->id, 'origin_type' => 'turn', 'origin_id' => $turn]);

        $claim = 'claim_'.Str::ulid();
        DB::table('execution_turn_journal')->insert(['turn_id' => $turn, 'chat_id' => $chat->id, 'user_id' => $workspace->user_id, 'workspace_id' => $workspace->id, 'team_id' => $chat->team_id, 'status' => 'running', 'claim_token' => $claim, 'fence' => 1, 'lease_expires_at' => now()->addMinutes(2), 'started_at' => now(), 'created_at' => now(), 'updated_at' => now()]);

        return new WikiActor($workspace->user_id, $workspace->id, ['chat_id' => $chat->id, 'turn_id' => $turn, 'claim_token' => $claim, 'fence' => 1]);
    }

    public static function actor(WikiOperation $operation): WikiActor
    {
        return new WikiActor($operation->user_id, $operation->workspace_id, ['operation_id' => $operation->id, 'claim_token' => $operation->claim_token, 'fence' => $operation->fence, 'phase' => $operation->phase]);
    }
}
