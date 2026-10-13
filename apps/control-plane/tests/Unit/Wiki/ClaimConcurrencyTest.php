<?php

declare(strict_types=1);

use App\Models\Workspace;
use App\Services\Wiki\OperationCompletion;
use App\Services\Wiki\WikiDispatch;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;
use Tests\Support\WikiFixtures;

it('checks the current database clock after a real workspace lock waits past claim expiry', function (string $lockTarget): void {
    expect(DB::getDriverName())->toBe('pgsql');
    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace);
    $operation = WikiFixtures::operation($workspace);
    if ($lockTarget === 'workspace') {
        WikiFixtures::assign($operation, $source);
    }
    DB::commit();
    $signal = tempnam(sys_get_temp_dir(), 'wiki-lock-signal');
    unlink($signal);
    $script = <<<'CHILD'
$pdo = new PDO('pgsql:host='.getenv('DB_HOST').';port='.getenv('DB_PORT').';dbname='.getenv('DB_DATABASE'), getenv('DB_USERNAME'), getenv('DB_PASSWORD') ?: '');
$pdo->beginTransaction();
$q = $pdo->prepare($argv[3] === 'workspace' ? 'SELECT id FROM workspaces WHERE id=? FOR UPDATE' : "SELECT id FROM ai_usage_scopes WHERE origin_type='wiki_operation' AND origin_id=? FOR UPDATE");
$q->execute([$argv[1]]);
file_put_contents($argv[2], 'locked');
usleep(4000000);
$pdo->commit();
CHILD;
    $process = proc_open([PHP_BINARY, '-r', $script, $lockTarget === 'workspace' ? $workspace->id : $operation->id, $signal, $lockTarget], [1 => ['pipe', 'w'], 2 => ['pipe', 'w']], $pipes);
    expect(is_resource($process))->toBeTrue();
    try {
        $until = microtime(true) + 5;
        while (! file_exists($signal) && microtime(true) < $until) {
            usleep(10000);
        }
        expect(file_exists($signal))->toBeTrue();
        DB::table('wiki_operations')->where('id', $operation->id)->update(['lease_expires_at' => DB::raw("clock_timestamp() + interval '2 seconds'")]);
        DB::beginTransaction();
        DB::scalar('SELECT CURRENT_TIMESTAMP');
        $started = microtime(true);
        expect(fn () => $lockTarget === 'workspace' ? app(WikiDispatch::class)->execute(WikiFixtures::actor($operation), 'create_category_with_raw', ['file_id' => $source->id, 'name' => 'Blocked', 'description' => 'Must not commit', 'entry_description' => 'Source']) : app(OperationCompletion::class)->finish(WikiFixtures::actor($operation), ['status' => 'completed', 'phases' => []]))->toThrow(WikiException::class, 'lease lost');
        expect(microtime(true) - $started)->toBeGreaterThan(1.5);
        expect(DB::table('wiki_categories')->where('workspace_id', $workspace->id)->count())->toBe(0);
        expect($operation->fresh()->status)->toBe('running')->and(DB::table('wiki_webhook_events')->where('operation_id', $operation->id)->count())->toBe(0)->and(DB::table('ai_usage_scopes')->where('origin_id', $operation->id)->value('close_requested_at'))->toBeNull();
        DB::rollBack();
    } finally {
        while (DB::transactionLevel() > 0) {
            DB::rollBack();
        }
        foreach ($pipes as $pipe) {
            fclose($pipe);
        }
        proc_close($process);
        if (file_exists($signal)) {
            unlink($signal);
        }
        foreach (['wiki_operation_files', 'wiki_operations', 'wiki_workspace_state', 'ai_usage_scopes', 'wiki_sources'] as $table) {
            DB::table($table)->where('workspace_id', $workspace->id)->delete();
        }
        DB::table('workspaces')->where('id', $workspace->id)->delete();
        DB::table('users')->where('id', $workspace->user_id)->delete();
    }
})->with(['workspace', 'usage_scope']);
