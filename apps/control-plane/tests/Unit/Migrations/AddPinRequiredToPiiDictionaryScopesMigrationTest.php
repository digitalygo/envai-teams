<?php

declare(strict_types=1);

use App\Models\Chat;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

describe('add pin required to pii dictionary scopes migration', function (): void {
    it('refuses rollback while any scope is pinned and preserves the column and row', function (): void {
        $migration = require database_path('migrations/2026_11_07_000002_add_pin_required_to_pii_dictionary_scopes.php');

        $chat = Chat::factory()->create();

        DB::table('pii_dictionary_scopes')->insert([
            'chat_id' => $chat->getKey(),
            'project_id' => $chat->project_id,
            'workspace_id' => $chat->workspace_id,
            'revision' => 1,
            'pin_required' => true,
            'envelope' => 'ciphertext',
            'expires_at' => now()->addDay(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(fn () => $migration->down())
            ->toThrow(RuntimeException::class, 'PII dictionary pin-required rollback preflight failed and no schema was changed');

        expect(Schema::hasColumn('pii_dictionary_scopes', 'pin_required'))->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->value('pin_required'))->toBeTrue();

        DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->update(['pin_required' => false]);

        $migration->down();

        expect(Schema::hasColumn('pii_dictionary_scopes', 'pin_required'))->toBeFalse();

        $migration->up();

        expect(Schema::hasColumn('pii_dictionary_scopes', 'pin_required'))->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->value('pin_required'))->toBeFalse();
    });
});
