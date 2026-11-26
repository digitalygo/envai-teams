<?php

declare(strict_types=1);

use App\Jobs\PrunePiiDictionaries;
use App\Models\ApiKey;
use App\Models\Chat;
use Illuminate\Support\Facades\DB;

function insertPiiPruneJournal(Chat $chat, string $turnId, string $apiKeyId): void
{
    DB::table('execution_turn_journal')->insert([
        'turn_id' => $turnId,
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'api_key_id' => $apiKeyId,
        'workspace_id' => $chat->workspace_id,
        'team_id' => $chat->team_id,
        'status' => 'completed',
        'started_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

function insertPiiPruneScope(Chat $chat, DateTimeInterface $expiresAt): void
{
    DB::table('pii_dictionary_scopes')->insert([
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'workspace_id' => $chat->workspace_id,
        'revision' => 0,
        'envelope' => 'ciphertext',
        'expires_at' => $expiresAt,
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

function insertPiiPruneTurn(Chat $chat, string $turnId, DateTimeInterface $expiresAt): void
{
    $apiKeyId = ApiKey::factory()->create(['project_id' => $chat->project_id])->getKey();
    insertPiiPruneJournal($chat, $turnId, $apiKeyId);
    DB::table('pii_dictionary_turns')->insert([
        'turn_id' => $turnId,
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'workspace_id' => $chat->workspace_id,
        'api_key_id' => $apiKeyId,
        'claim_token' => 'claim-token',
        'claim_fence' => 0,
        'revision' => 0,
        'envelope' => 'ciphertext',
        'expires_at' => $expiresAt,
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

describe('PrunePiiDictionaries', function (): void {
    it('deletes expired turns and scopes while preserving unexpired dictionaries for every owner', function (): void {
        $ownerExpired = Chat::factory()->create();
        $ownerLive = Chat::factory()->create();
        $otherExpired = Chat::factory()->create();
        $otherLive = Chat::factory()->create();

        insertPiiPruneScope($ownerExpired, now()->subMinute());
        insertPiiPruneTurn($ownerExpired, 'trn_prune_owner_expired', now()->subMinute());
        insertPiiPruneScope($ownerLive, now()->addDay());
        insertPiiPruneTurn($ownerLive, 'trn_prune_owner_live', now()->addDay());
        insertPiiPruneScope($otherExpired, now()->subHour());
        insertPiiPruneTurn($otherExpired, 'trn_prune_other_expired', now()->subHour());
        insertPiiPruneScope($otherLive, now()->addHour());
        insertPiiPruneTurn($otherLive, 'trn_prune_other_live', now()->addHour());

        (new PrunePiiDictionaries)->handle();

        expect(DB::table('pii_dictionary_turns')->pluck('turn_id')->all())
            ->toEqualCanonicalizing(['trn_prune_other_live', 'trn_prune_owner_live']);
        expect(DB::table('pii_dictionary_scopes')->pluck('chat_id')->all())
            ->toEqualCanonicalizing([$otherLive->getKey(), $ownerLive->getKey()]);
    });

    it('is idempotent and leaves the live rows untouched on a second run', function (): void {
        $expired = Chat::factory()->create();
        $live = Chat::factory()->create();
        insertPiiPruneScope($expired, now()->subMinute());
        insertPiiPruneTurn($expired, 'trn_prune_repeat_expired', now()->subMinute());
        insertPiiPruneScope($live, now()->addMinute());
        insertPiiPruneTurn($live, 'trn_prune_repeat_live', now()->addMinute());

        (new PrunePiiDictionaries)->handle();
        (new PrunePiiDictionaries)->handle();

        expect(DB::table('pii_dictionary_turns')->pluck('turn_id')->all())->toBe(['trn_prune_repeat_live'])
            ->and(DB::table('pii_dictionary_scopes')->pluck('chat_id')->all())->toBe([$live->getKey()]);
    });

    it('leaves live dictionaries untouched when no expired rows exist', function (): void {
        $chat = Chat::factory()->create();
        insertPiiPruneScope($chat, now()->addHour());
        insertPiiPruneTurn($chat, 'trn_prune_none_expired', now()->addHour());

        (new PrunePiiDictionaries)->handle();

        expect(DB::table('pii_dictionary_turns')->where('turn_id', 'trn_prune_none_expired')->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->exists())->toBeTrue();
    });
});
