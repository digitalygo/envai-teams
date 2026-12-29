<?php

declare(strict_types=1);

use App\Models\Chat;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

it('adds only nullable internal client import policy metadata to existing chat contexts and rolls it back', function (): void {
    $migration = require database_path('migrations/2026_12_29_000001_add_client_import_to_chat_contexts.php');
    $migration->down();
    $chat = Chat::factory()->create();
    $row = ['chat_id' => $chat->getKey(), 'project_id' => $chat->project_id, 'workspace_id' => $chat->workspace_id, 'context' => json_encode(['compact' => [], 'messages' => []], JSON_THROW_ON_ERROR)];
    DB::table('chat_contexts')->insert($row);
    $before = DB::table('chat_contexts')->where('chat_id', $chat->getKey())->first();
    $oldColumns = Schema::getColumnListing('chat_contexts');
    $migration->up();
    $new = ['client_import_digest', 'client_import_api_key_id', 'client_import_consumed_at', 'client_summary_consumed_at'];
    expect(array_values(array_diff(Schema::getColumnListing('chat_contexts'), $oldColumns)))->toBe($new);
    $columns = collect(Schema::getColumns('chat_contexts'))->keyBy('name');
    expect($columns['client_import_digest']['type'])->toBe('character varying(64)')
        ->and($columns['client_import_api_key_id']['type'])->toBe('character varying(30)')
        ->and($columns['client_import_consumed_at']['type'])->toContain('with time zone')
        ->and($columns['client_summary_consumed_at']['type'])->toContain('with time zone');
    foreach ($new as $column) {
        expect($columns[$column]['nullable'])->toBeTrue()->and($columns[$column]['default'])->toBeNull();
        expect(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->value($column))->toBeNull();
    }
    $migration->down();
    expect(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->first())->toEqual($before);
    $migration->up();
    expect(Schema::getColumnListing('chat_contexts'))->toContain(...$new);
});
