<?php

declare(strict_types=1);

use App\Jobs\PruneChatContexts;
use App\Models\Chat;
use Illuminate\Support\Facades\DB;

/**
 * @param  array<string, mixed>  $overrides
 */
function createPrunableChatContext(Chat $chat, array $overrides = []): void
{
    DB::table('chat_contexts')->insert([
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'workspace_id' => $chat->workspace_id,
        'context' => json_encode(['compact' => [], 'messages' => []], JSON_THROW_ON_ERROR),
        'compact_at_seq' => null,
        'updated_at' => now(),
        ...$overrides,
    ]);
}

describe('PruneChatContexts', function (): void {
    it('deletes only contexts older than the retention window', function (): void {
        config(['envai.chats.context_retention_days' => 14]);

        $oldChat = Chat::factory()->create();
        $newChat = Chat::factory()->create();
        $futureChat = Chat::factory()->create();

        createPrunableChatContext($oldChat, ['updated_at' => now()->subDays(20)]);
        createPrunableChatContext($newChat, ['updated_at' => now()->subDays(5)]);
        createPrunableChatContext($futureChat, ['updated_at' => now()->addHour()]);

        (new PruneChatContexts)->handle();

        expect(DB::table('chat_contexts')->count())->toBe(2);
        expect(DB::table('chat_contexts')->where('chat_id', $oldChat->getKey())->exists())->toBeFalse();
        expect(DB::table('chat_contexts')->where('chat_id', $newChat->getKey())->exists())->toBeTrue();
        expect(DB::table('chat_contexts')->where('chat_id', $futureChat->getKey())->exists())->toBeTrue();
    });

    it('respects a custom retention window', function (): void {
        config(['envai.chats.context_retention_days' => 7]);

        $oldChat = Chat::factory()->create();
        $recentChat = Chat::factory()->create();

        createPrunableChatContext($oldChat, ['updated_at' => now()->subDays(10)]);
        createPrunableChatContext($recentChat, ['updated_at' => now()->subDays(3)]);

        (new PruneChatContexts)->handle();

        expect(DB::table('chat_contexts')->count())->toBe(1);
        expect(DB::table('chat_contexts')->where('chat_id', $recentChat->getKey())->exists())->toBeTrue();
    });

    it('does not delete anything when the table is empty', function (): void {
        config(['envai.chats.context_retention_days' => 14]);

        (new PruneChatContexts)->handle();

        expect(DB::table('chat_contexts')->count())->toBe(0);
    });
});
