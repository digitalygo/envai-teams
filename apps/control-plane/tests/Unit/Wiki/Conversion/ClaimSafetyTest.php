<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ConversionFixtures.php';

use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\FileConversionAttempt;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionCompletion;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionRunner;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

beforeEach(function () {
    Storage::fake('s3');
    Queue::fake();
    Http::preventStrayRequests();
    config(['queue.default' => 'database', 'wiki_conversion.elevenlabs.account_id' => 'account-one', 'wiki_conversion.mistral.api_key' => 'test-only', 'wiki_conversion.mistral.account_id' => 'ocr-account', 'wiki_conversion.mistral.limits_verified' => true]);
    $this->filesystem = new ConversionTestFilesystem;
    app()->instance(ManagedFilesystem::class, $this->filesystem);
});

function waitPastConversionLease($source, $job, string $table, string $id, Closure $action): void
{
    expect(DB::getDriverName())->toBe('pgsql');
    DB::table('file_conversion_jobs')->where('id', $job->id)->update(['lease_expires_at' => DB::raw("clock_timestamp() + interval '2 seconds'")]);
    DB::commit();
    $signal = tempnam(sys_get_temp_dir(), 'conversion-lock-');
    unlink($signal);
    $script = <<<'CHILD'
$pdo = new PDO('pgsql:host='.getenv('DB_HOST').';port='.getenv('DB_PORT').';dbname='.getenv('DB_DATABASE'), getenv('DB_USERNAME'), getenv('DB_PASSWORD') ?: '');
$pdo->beginTransaction();
$query = $pdo->prepare('SELECT id FROM '.$argv[1].' WHERE id=? FOR UPDATE');
$query->execute([$argv[2]]);
file_put_contents($argv[3], 'locked');
usleep(3000000);
$pdo->commit();
CHILD;
    $process = proc_open([PHP_BINARY, '-r', $script, $table, $id, $signal], [1 => ['pipe', 'w'], 2 => ['pipe', 'w']], $pipes);
    expect(is_resource($process))->toBeTrue();
    try {
        $until = microtime(true) + 5;
        while (! file_exists($signal) && microtime(true) < $until) {
            usleep(10000);
        }
        expect(file_exists($signal))->toBeTrue();
        DB::beginTransaction();
        DB::scalar('SELECT CURRENT_TIMESTAMP');
        $started = microtime(true);
        $action();
        expect(microtime(true) - $started)->toBeGreaterThan(2);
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
        $invocations = DB::table('ai_invocations')->where('origin_id', $source->id)->pluck('id');
        DB::table('usage_cost_observations')->whereIn('invocation_id', $invocations)->delete();
        DB::table('ai_invocations')->where('origin_id', $source->id)->delete();
        DB::table('ai_usage_scopes')->where('origin_id', $source->id)->delete();
        DB::table('file_conversion_attempts')->where('conversion_job_id', $job->id)->delete();
        DB::table('file_conversion_jobs')->where('id', $job->id)->delete();
        DB::table('wiki_sources')->where('id', $source->id)->delete();
        DB::table('wiki_workspace_state')->where('workspace_id', $source->workspace_id)->delete();
        DB::table('workspaces')->where('id', $source->workspace_id)->delete();
        DB::table('users')->where('id', $source->user_id)->delete();
    }
}

it('never resurrects a claim when renewal waits past expiry on a real row lock', function () {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    waitPastConversionLease($source, $job, 'file_conversion_jobs', $job->id, function () use ($claim, $job) {
        $expiry = $job->fresh()->lease_expires_at;
        expect(fn () => app(ConversionClaims::class)->renew($claim))->toThrow(ConversionException::class, 'conversion_claim_lost');
        expect($job->fresh()->lease_expires_at->equalTo($expiry))->toBeTrue();
    });
});

it('fences provider submission after waiting on attempt or accounting locks', function (string $table) {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'elevenlabs', []);
    $id = $table === 'file_conversion_attempts' ? $attempt->id : AiUsageScope::query()->where('origin_id', $source->id)->value('id');
    waitPastConversionLease($source, $job, $table, $id, function () use ($source, $claim, $attempt) {
        expect(fn () => app(ConversionAttempts::class)->begin($source, $claim, $attempt))->toThrow(ConversionException::class, 'conversion_claim_lost');
        expect($attempt->fresh()->status)->toBe('prepared')->and(AiInvocation::query()->findOrFail($attempt->invocation_id)->status)->toBe('prepared');
        Http::assertNothingSent();
    });
})->with(['file_conversion_attempts', 'ai_usage_scopes']);

it('rolls back invocation preparation when accounting lock waits consume the lease', function () {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $scope = AiUsageScope::query()->where('origin_id', $source->id)->firstOrFail();
    waitPastConversionLease($source, $job, 'ai_usage_scopes', $scope->id, function () use ($source, $claim, $job) {
        expect(fn () => app(ConversionAttempts::class)->prepare($source, $claim, 'elevenlabs', []))->toThrow(ConversionException::class, 'conversion_claim_lost');
        expect(FileConversionAttempt::query()->where('conversion_job_id', $job->id)->count())->toBe(0)
            ->and(AiInvocation::query()->where('origin_id', $source->id)->count())->toBe(0);
    });
});

it('does not publish late failure or close scope after an authoritative lock expires the claim', function () {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    waitPastConversionLease($source, $job, 'file_conversion_jobs', $job->id, function () use ($source, $job, $claim) {
        (new ReflectionMethod(ConversionRunner::class, 'fail'))->invoke(app(ConversionRunner::class), $source, $claim, new ConversionException('terminal_failure'));
        expect($job->fresh()->status)->toBe('running')->and($job->fresh()->error_code)->toBeNull()
            ->and($source->fresh()->conversion_status)->toBe('running')
            ->and(AiUsageScope::query()->where('origin_id', $source->id)->firstOrFail()->close_requested_at)->toBeNull();
    });
});

it('keeps retryable pre-provider scopes open and successfully prepares the later paid intent', function () {
    [$source, $job] = conversionSource('docx-source', 'docx');
    $this->filesystem->onReceipt = fn () => throw new WikiException('storage_unavailable', 503);
    app(ConversionRunner::class)->run($job->id);
    $scope = AiUsageScope::query()->where('origin_id', $source->id)->firstOrFail();
    expect($scope->status)->toBe('open')->and($scope->close_requested_at)->toBeNull()->and($job->fresh()->next_retry_at)->not->toBeNull();
    $this->filesystem->onReceipt = null;
    $job->refresh()->update(['next_retry_at' => now()->subSecond()]);
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn () => 'https://signed.example/private');
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'ocr-4-1', 'pages' => [['index' => 0, 'markdown' => 'complete OCR']], 'usage_info' => ['pages_processed' => 1]])]);
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')->and(AiInvocation::query()->where('origin_id', $source->id)->count())->toBe(1)
        ->and($scope->fresh()->status)->toBe('closed');
    Http::assertSentCount(1);
});

it('uses database wall time for acquire and validation despite application clock skew', function () {
    [$source, $job] = conversionSource();
    $this->travelTo(now()->addDays(30));
    $claims = app(ConversionClaims::class);
    $claim = $claims->acquire($job->id);
    expect($claim->lease_expires_at->diffInSeconds($claims->databaseNow(), true))->toBeLessThanOrEqual(600);
    expect($claims->acquire($job->id))->toBeNull();
    $claims->assertCurrent($claim, $claim);
    $this->travelTo(now()->subDays(60));
    DB::table('file_conversion_jobs')->where('id', $job->id)->update(['lease_expires_at' => DB::raw("clock_timestamp() - interval '1 second'")]);
    expect(fn () => $claims->assertCurrent($claim, $job->fresh()))->toThrow(ConversionException::class, 'conversion_claim_lost');
    expect($claims->acquire($job->id)->fence)->toBe($claim->fence + 1);
    $this->travelBack();
});

it('commits terminal conversion and scope closure atomically', function (bool $withdraw) {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $scope = AiUsageScope::query()->where('origin_id', $source->id)->firstOrFail();
    if ($withdraw) {
        $source->update(['withdrawn_at' => now(), 'lifecycle' => 'outbox']);
    }
    $failed = false;
    AiUsageScope::updating(function (AiUsageScope $model) use (&$failed) {
        if (! $failed && $model->close_requested_at !== null) {
            $failed = true;
            throw new RuntimeException('injected scope close failure');
        }
    });
    $completion = app(ConversionCompletion::class);
    $receipt = ['mutation_id' => $job->mutation_id, 'handle' => 'atomic-handle', 'revision' => 1, 'checksum' => hash('sha256', 'text')];
    $action = $withdraw ? fn () => $completion->withdraw($source, $claim) : fn () => $completion->completeReceipt($source, $claim, $receipt);
    expect($action)->toThrow(RuntimeException::class, 'injected scope close failure');
    expect($job->fresh()->status)->toBe('running')->and($scope->fresh()->close_requested_at)->toBeNull()->and($source->fresh()->ffs_handle)->toBeNull();
    $action();
    expect($job->fresh()->status)->toBe($withdraw ? 'withdrawn' : 'completed')->and($scope->fresh()->status)->toBe('closed');
    expect(app(UsageRecorder::class)->project('upload', $source->id)['status'])->toBe('complete');
})->with([false, true]);

it('does not let duplicate deliveries bypass backoff or restart terminal failures', function () {
    [$source, $job] = conversionSource();
    $this->filesystem->onReceipt = fn () => throw new WikiException('storage_unavailable', 503);
    app(ConversionRunner::class)->run($job->id);
    $afterFailure = $job->fresh();
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->attempt_count)->toBe($afterFailure->attempt_count)->and($job->fresh()->metadata['failure_count'])->toBe(1);
    $job->refresh()->update(['status' => 'failed', 'next_retry_at' => null, 'metadata' => []]);
    expect(app(ConversionClaims::class)->acquire($job->id))->toBeNull();
    $job->refresh()->update(['next_retry_at' => now()->subSecond(), 'metadata' => ['technical_retry_exhausted' => true]]);
    expect(app(ConversionClaims::class)->acquire($job->id))->toBeNull();
    Http::assertNothingSent();
});

it('does not overwrite successor cleanup metadata after a delayed receipt lookup', function () {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $source->update(['lifecycle' => 'outbox', 'withdrawn_at' => now()]);
    $claim->update(['status' => 'withdrawn', 'output_handle' => 'cleanup-handle', 'output_revision' => 1]);
    $this->filesystem->onReceipt = function () use ($job) {
        $job->refresh()->update(['claim_token' => 'successor', 'fence' => 9, 'lease_expires_at' => now()->addMinute(), 'metadata' => ['successor' => true]]);
    };
    expect(fn () => app(ConversionCompletion::class)->cleanupWithdrawn($source, $claim))->toThrow(ConversionException::class, 'conversion_claim_lost');
    expect($job->fresh()->metadata)->toBe(['successor' => true])->and($this->filesystem->writes)->toBe([]);
});

it('does not release an already expired withdrawn cleanup claim', function () {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $job->refresh()->update(['lease_expires_at' => now()->subSecond()]);
    expect(fn () => app(ConversionCompletion::class)->cleanupWithdrawn($source, $claim))->toThrow(ConversionException::class, 'conversion_claim_lost');
    expect($job->fresh()->claim_token)->toBe($claim->claim_token);
});

it('finalizes never-submitted provider intents when withdrawal prevents their submission', function () {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'elevenlabs', []);
    $source->update(['lifecycle' => 'outbox', 'withdrawn_at' => now()]);
    app(ConversionCompletion::class)->withdraw($source, $claim);
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);
    expect($attempt->fresh()->status)->toBe('failed')->and($invocation->status)->toBe('cancelled')
        ->and($invocation->error_code)->toBe('provider_not_submitted')
        ->and(AiUsageScope::query()->where('origin_id', $source->id)->value('status'))->toBe('closed');
    Http::assertNothingSent();
});
