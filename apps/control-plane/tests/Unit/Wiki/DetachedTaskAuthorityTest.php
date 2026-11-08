<?php

declare(strict_types=1);

use App\Models\AiUsageScope;
use App\Models\Workspace;
use App\Services\Wiki\WikiActor;
use App\Services\Wiki\WikiException;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\WikiFixtures;

function detachedWikiActor(WikiActor $parent, string $kind = 'task'): WikiActor
{
    $row = (array) DB::table('execution_turn_journal')->where('turn_id', $parent->proof['turn_id'])->first();
    $row['turn_id'] = 'cmpl_'.Str::ulid();
    $row['claim_token'] = 'claim_'.Str::ulid();
    $row['execution_kind'] = $kind;
    $row['status'] = 'running';
    DB::table('execution_turn_journal')->insert($row);
    AiUsageScope::query()->create(['project_id' => $parent->projectId, 'api_key_id' => $parent->apiKeyId, 'actor_user_id' => null, 'workspace_id' => $parent->workspaceId, 'chat_id' => $row['chat_id'], 'origin_type' => 'turn', 'origin_id' => $row['turn_id']]);

    return new WikiActor($parent->projectId, $parent->apiKeyId, null, $parent->workspaceId, ['chat_id' => $row['chat_id'], 'turn_id' => $row['turn_id'], 'claim_token' => $row['claim_token'], 'fence' => 1]);
}

it('keeps detached wiki authority independent of parent terminal and next foreground turn', function (): void {
    $parent = WikiFixtures::retrieval(Workspace::factory()->create());
    $task = detachedWikiActor($parent);
    $sibling = detachedWikiActor($parent);
    expect($task->proof['claim_token'])->not->toBe($parent->proof['claim_token']);
    expect($task->operation())->toBeNull();
    expect($sibling->operation())->toBeNull();
    expect(fn () => DB::transaction(fn () => detachedWikiActor($parent, 'turn')))->toThrow(QueryException::class);

    DB::table('execution_turn_journal')->where('turn_id', $parent->proof['turn_id'])->update(['status' => 'completed']);
    AiUsageScope::query()->where('origin_id', $parent->proof['turn_id'])->update(['status' => 'closed', 'close_requested_at' => now()]);
    expect(fn () => $parent->operation())->toThrow(WikiException::class, 'invalid retrieval actor');
    expect($task->operation())->toBeNull();
    $next = detachedWikiActor($parent, 'turn');
    expect($next->operation())->toBeNull();

    AiUsageScope::query()->where('origin_id', $task->proof['turn_id'])->update(['close_requested_at' => now()]);
    expect(fn () => $task->operation())->toThrow(WikiException::class, 'invalid retrieval actor');
    expect($next->operation())->toBeNull();
    expect($sibling->operation())->toBeNull();
});

it('rejects terminal expired forged and foreign detached authority', function (string $failure): void {
    $parent = WikiFixtures::retrieval(Workspace::factory()->create());
    $task = detachedWikiActor($parent);
    if ($failure === 'terminal') {
        DB::table('execution_turn_journal')->where('turn_id', $task->proof['turn_id'])->update(['status' => 'cancelled']);
    } elseif ($failure === 'expired') {
        DB::table('execution_turn_journal')->where('turn_id', $task->proof['turn_id'])->update(['lease_expires_at' => now()->subMinute()]);
    } elseif ($failure === 'foreign') {
        $task = new WikiActor('foreign-project', $task->apiKeyId, null, $task->workspaceId, $task->proof);
    } else {
        $proof = $task->proof;
        $proof[$failure] = $failure === 'fence' ? 2 : 'forged';
        $task = new WikiActor($task->projectId, $task->apiKeyId, null, $task->workspaceId, $proof);
    }
    expect(fn () => $task->operation())->toThrow(WikiException::class, $failure === 'foreign' ? 'forbidden scope' : 'invalid retrieval actor');
    expect($parent->operation())->toBeNull();
})->with(['terminal', 'expired', 'claim_token', 'fence', 'foreign']);

it('refuses journal rollback before changing indexes when task and parent are both running', function (): void {
    $parent = WikiFixtures::retrieval(Workspace::factory()->create());
    $task = detachedWikiActor($parent);
    $migration = require database_path('migrations/2026_10_31_100001_add_detached_task_journal_kind.php');
    expect(fn () => $migration->down())->toThrow(RuntimeException::class, 'Drain tasks first');
    expect(DB::table('execution_turn_journal')->where('chat_id', $parent->proof['chat_id'])->count())->toBe(2);
    expect($task->operation())->toBeNull();
    expect(fn () => DB::transaction(fn () => detachedWikiActor($parent, 'turn')))->toThrow(QueryException::class);
});
