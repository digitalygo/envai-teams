<?php

declare(strict_types=1);

use App\Models\Chat;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

function addTitleToChatsMigration(): object
{
    $files = glob(database_path('migrations/*_add_title_to_chats_table.php'));

    expect($files)->toHaveCount(1);

    return require $files[0];
}

function chatsTitleColumn(): ?array
{
    return collect(Schema::getColumns('chats'))->firstWhere('name', 'title');
}

describe('chats title schema', function (): void {
    it('adds a nullable varchar 255 title column', function (): void {
        $column = chatsTitleColumn();

        expect($column)->not->toBeNull();
        expect($column['type'])->toBe('character varying(255)');
        expect($column['nullable'])->toBeTrue();
        expect($column['default'])->toBeNull();
    });

    it('stores a null title and a 255 character unicode title unchanged', function (): void {
        $chat = Chat::factory()->create();

        expect(DB::table('chats')->where('id', $chat->getKey())->value('title'))->toBeNull();

        $maxUnicodeTitle = str_repeat('🚀', 255);

        $chat->title = $maxUnicodeTitle;
        $chat->save();

        expect(DB::table('chats')->where('id', $chat->getKey())->value('title'))->toBe($maxUnicodeTitle);
        expect(mb_strlen($chat->refresh()->title))->toBe(255);
    });

    it('rejects a unicode title longer than 255 characters', function (): void {
        $chat = Chat::factory()->create();

        $chat->title = str_repeat('🚀', 256);

        expect(fn () => $chat->save())->toThrow(QueryException::class);
    });

    it('rolls back only the title column preserving rows and their team and id', function (): void {
        $chat = Chat::factory()->create();
        $chat->title = 'Preserved title';
        $chat->save();

        $migration = addTitleToChatsMigration();

        $migration->down();

        expect(Schema::hasColumn('chats', 'title'))->toBeFalse();
        expect(DB::table('chats')->count())->toBe(1);

        $row = DB::table('chats')->where('id', $chat->getKey())->first();

        expect($row)->not->toBeNull();
        expect($row->workspace_id)->toBe($chat->workspace_id);
        expect($row->project_id)->toBe($chat->project_id);
        expect($row->created_by_user_id)->toBe($chat->created_by_user_id);
        expect($row->team_id)->toBe($chat->team_id);

        $migration->up();

        expect(Schema::hasColumn('chats', 'title'))->toBeTrue();
        expect(DB::table('chats')->count())->toBe(1);
        expect(DB::table('chats')->where('id', $chat->getKey())->value('title'))->toBeNull();
    });
});
