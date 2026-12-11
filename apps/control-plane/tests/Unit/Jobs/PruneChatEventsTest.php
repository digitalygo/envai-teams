<?php

declare(strict_types=1);

use App\Jobs\PruneChatEvents;
use App\Models\ApiKey;
use App\Models\Chat;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

/**
 * @param  array<string, mixed>  $overrides
 */
function createPrunableChatEvent(Chat $chat, array $overrides = []): void
{
    DB::table('chat_events')->insert([
        'id' => 'evt_'.(string) Str::ulid(),
        'project_id' => $chat->project_id,
        'api_key_id' => ApiKey::factory()->create(['project_id' => $chat->project_id])->getKey(),
        'chat_id' => $chat->getKey(),
        'workspace_id' => $chat->workspace_id,
        'seq' => DB::table('chat_events')->where('chat_id', $chat->getKey())->count() + 1,
        'turn_id' => 'cmpl_'.(string) Str::ulid(),
        'type' => 'turn.completed',
        'ts' => now(),
        'agent' => null,
        'data' => json_encode(['cost_usd' => 0.01], JSON_THROW_ON_ERROR),
        ...$overrides,
    ]);
}

describe('PruneChatEvents', function (): void {
    beforeEach(function (): void {
        $this->chat = Chat::factory()->create();
    });

    it('deletes only events older than the retention window', function (): void {
        config(['envai.chats.event_retention_days' => 30]);

        createPrunableChatEvent($this->chat, ['ts' => now()->subDays(40)]);
        createPrunableChatEvent($this->chat, ['ts' => now()->subDays(31)]);
        createPrunableChatEvent($this->chat, ['ts' => now()->subDays(10)]);
        createPrunableChatEvent($this->chat, ['ts' => now()->addHour()]);

        (new PruneChatEvents)->handle();

        expect(DB::table('chat_events')->count())->toBe(2);
        expect(DB::table('chat_events')->where('ts', now()->subDays(40))->exists())->toBeFalse();
        expect(DB::table('chat_events')->where('ts', now()->subDays(31))->exists())->toBeFalse();
        expect(DB::table('chat_events')->where('ts', now()->subDays(10))->exists())->toBeTrue();
        expect(DB::table('chat_events')->where('ts', now()->addHour())->exists())->toBeTrue();
    });

    it('respects a custom retention window', function (): void {
        config(['envai.chats.event_retention_days' => 7]);

        createPrunableChatEvent($this->chat, ['ts' => now()->subDays(10)]);
        createPrunableChatEvent($this->chat, ['ts' => now()->subDays(5)]);

        (new PruneChatEvents)->handle();

        expect(DB::table('chat_events')->count())->toBe(1);
        expect(DB::table('chat_events')->where('ts', now()->subDays(5))->exists())->toBeTrue();
    });

    it('does not delete anything when the table is empty', function (): void {
        config(['envai.chats.event_retention_days' => 30]);

        (new PruneChatEvents)->handle();

        expect(DB::table('chat_events')->count())->toBe(0);
    });
});
