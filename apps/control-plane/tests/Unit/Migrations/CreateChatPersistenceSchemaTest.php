<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Project;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

/**
 * @param  array<string, mixed>  $overrides
 */
function createChatEventRow(Chat $chat, array $overrides = []): void
{
    DB::table('chat_events')->insert([
        'id' => 'evt_'.(string) Str::ulid(),
        'project_id' => $chat->project_id,
        'api_key_id' => ApiKey::factory()->create(['project_id' => $chat->project_id])->getKey(),
        'chat_id' => $chat->getKey(),
        'workspace_id' => $chat->workspace_id,
        'seq' => DB::table('chat_events')->where('chat_id', $chat->getKey())->count() + 1,
        'turn_id' => null,
        'type' => 'turn.started',
        'ts' => now(),
        'agent' => null,
        'data' => json_encode([], JSON_THROW_ON_ERROR),
        ...$overrides,
    ]);
}

describe('chat persistence schema', function (): void {
    it('creates the chat_events table with the expected columns', function (): void {
        expect(Schema::hasTable('chat_events'))->toBeTrue();

        expect(Schema::getColumnListing('chat_events'))->toContain(...[
            'id',
            'chat_id',
            'workspace_id',
            'seq',
            'turn_id',
            'type',
            'ts',
            'agent',
            'data',
        ]);
    });

    it('creates the chat_contexts table with the expected columns', function (): void {
        expect(Schema::hasTable('chat_contexts'))->toBeTrue();

        expect(Schema::getColumnListing('chat_contexts'))->toContain(...[
            'chat_id',
            'workspace_id',
            'context',
            'compact_at_seq',
            'updated_at',
        ]);
    });

    it('uses the expected column types', function (): void {
        $eventColumns = collect(Schema::getColumns('chat_events'))->keyBy('name');
        $contextColumns = collect(Schema::getColumns('chat_contexts'))->keyBy('name');

        expect($eventColumns['seq']['type'])->toBe('bigint');
        expect($eventColumns['ts']['type'])->toContain('with time zone');
        expect($eventColumns['agent']['type'])->toBe('jsonb');
        expect($eventColumns['data']['type'])->toBe('jsonb');
        expect($eventColumns['data']['default'])->not->toBeNull();

        expect($contextColumns['compact_at_seq']['type'])->toBe('bigint');
        expect($contextColumns['context']['type'])->toBe('jsonb');
        expect($contextColumns['updated_at']['type'])->toContain('with time zone');
        expect($contextColumns['updated_at']['default'])->not->toBeNull();
    });

    it('rejects a chat event referencing a missing chat', function (): void {
        $chat = Chat::factory()->create();

        expect(fn () => createChatEventRow($chat, [
            'chat_id' => 'cht_doesnotexist',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a chat context referencing a missing chat', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        expect(fn () => DB::table('chat_contexts')->insert([
            'chat_id' => 'cht_doesnotexist',
            'project_id' => $project->getKey(),
            'workspace_id' => $workspace->getKey(),
            'context' => json_encode([], JSON_THROW_ON_ERROR),
        ]))->toThrow(QueryException::class);
    });

    it('enforces unique sequence numbers per chat', function (): void {
        $chat = Chat::factory()->create();

        createChatEventRow($chat, ['seq' => 1]);

        expect(fn () => createChatEventRow($chat, ['seq' => 1]))->toThrow(QueryException::class);
    });

    it('allows the same sequence number across different chats', function (): void {
        $first = Chat::factory()->create();
        $second = Chat::factory()->create();

        createChatEventRow($first, ['seq' => 1]);
        createChatEventRow($second, ['seq' => 1]);

        expect(DB::table('chat_events')->count())->toBe(2);
    });

    it('cascades chat event deletion when the chat is deleted', function (): void {
        $chat = Chat::factory()->create();

        createChatEventRow($chat);

        $chat->forceDelete();

        expect(DB::table('chat_events')->count())->toBe(0);
    });

    it('cascades chat context deletion when the chat is deleted', function (): void {
        $chat = Chat::factory()->create();

        DB::table('chat_contexts')->insert([
            'chat_id' => $chat->getKey(),
            'project_id' => $chat->project_id,
            'workspace_id' => $chat->workspace_id,
            'context' => json_encode(['compact' => [], 'messages' => []], JSON_THROW_ON_ERROR),
            'compact_at_seq' => 5,
        ]);

        $chat->forceDelete();

        expect(DB::table('chat_contexts')->count())->toBe(0);
    });
});
