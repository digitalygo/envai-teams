<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ConversionFixtures.php';

use App\Jobs\Wiki\ConvertWikiSource;
use Illuminate\Filesystem\FilesystemAdapter;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

beforeEach(function () {
    config(['queue.default' => 'database']);
    Storage::fake('s3');
    Queue::fake();
    config(['wiki_conversion.elevenlabs.account_id' => 'account-one', 'wiki_conversion.elevenlabs.webhook_secret' => 'callback-secret']);
});

function sendConversionCallback($test, string $body, string $signature)
{
    return $test->call('POST', '/api/v1/wiki/providers/elevenlabs/callback', [], [], [], ['CONTENT_TYPE' => 'application/json', 'HTTP_ELEVENLABS_SIGNATURE' => $signature], $body);
}

it('authenticates the exact callback raw body outside owner authentication and acknowledges duplicates', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body, $signature] = callbackForConversion($source, $attempt);
    sendConversionCallback($this, $body, $signature)->assertSuccessful()->assertJson(['accepted' => true, 'duplicate' => false]);
    sendConversionCallback($this, $body, $signature)->assertSuccessful()->assertJson(['duplicate' => true]);
    Queue::assertPushed(ConvertWikiSource::class);
});

it('rejects callback signature failures before parsing or changing state', function () {
    sendConversionCallback($this, '{invalid', '')->assertUnauthorized()->assertJsonPath('error.code', 'callback_signature_missing');
    sendConversionCallback($this, '{}', 't='.time().',v0='.str_repeat('a', 64))->assertUnauthorized()->assertJsonPath('error.code', 'callback_signature_invalid');
    Queue::assertNothingPushed();
});

it('rejects callback bodies exceeding the bounded memory policy', function () {
    config(['wiki_conversion.callback_max_bytes' => 3]);
    sendConversionCallback($this, '1234', '')->assertStatus(413)->assertJsonPath('error.code', 'callback_body_too_large');
});

it('returns a conflict for a second authenticated but different transcript', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body, $signature] = callbackForConversion($source, $attempt);
    sendConversionCallback($this, $body, $signature)->assertSuccessful();
    [$body, $signature] = callbackForConversion($source, $attempt, 'provider-request', 'conflicting words');
    sendConversionCallback($this, $body, $signature)->assertConflict()->assertJsonPath('error.code', 'callback_result_conflict');
});

it('does not acknowledge a callback when durable transport storage fails', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body, $signature] = callbackForConversion($source, $attempt);
    $disk = Mockery::mock(FilesystemAdapter::class);
    $disk->shouldReceive('put')->once()->andReturn(false);
    Storage::shouldReceive('disk')->with('s3')->andReturn($disk);
    sendConversionCallback($this, $body, $signature)->assertStatus(503)->assertJsonPath('error.code', 'conversion_spool_unavailable');
    expect($attempt->fresh()->callback_storage_key)->toBeNull();
    Queue::assertNothingPushed();
});

it('returns an explicit invalid payload response for authenticated malformed JSON', function () {
    $body = '{';
    $signature = 't='.time().',v0='.hash_hmac('sha256', time().'.'.$body, 'callback-secret');
    sendConversionCallback($this, $body, $signature)->assertUnprocessable()->assertJsonPath('error.code', 'callback_invalid_json');
});

it('prunes only expired terminal or orphan spools and preserves active recovery payloads', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    $prefix = 'wiki-conversion-spool/'.$source->workspace_id.'/'.$source->id.'/';
    $liveKey = $prefix.$attempt->id.'/'.str_repeat('a', 64).'.json';
    $orphanKey = $prefix.'wca_missing/'.str_repeat('b', 64).'.json';
    $ignoredKey = 'wiki-conversion-spool/not-a-transport-payload';
    foreach ([$liveKey, $orphanKey, $ignoredKey] as $key) {
        Storage::disk('s3')->put($key, '{}');
        touch(Storage::disk('s3')->path($key), time() - 90000);
    }
    $this->artisan('wiki:prune-conversion-spools')->assertSuccessful();
    Storage::disk('s3')->assertExists([$liveKey, $ignoredKey]);
    Storage::disk('s3')->assertMissing($orphanKey);
    Queue::assertPushed(ConvertWikiSource::class);
    $attempt->update(['status' => 'completed', 'callback_storage_key' => $liveKey]);
    $this->artisan('wiki:prune-conversion-spools')->assertSuccessful();
    Storage::disk('s3')->assertMissing($liveKey);
    expect($attempt->fresh()->callback_storage_key)->toBeNull();
});

it('keeps callback conversion asynchronous even when the queue is configured inline', function () {
    config(['queue.default' => 'sync']);
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body, $signature] = callbackForConversion($source, $attempt);
    sendConversionCallback($this, $body, $signature)->assertSuccessful();
    expect($attempt->fresh()->status)->toBe('result_received')->and($job->fresh()->status)->toBe('queued');
    Queue::assertNothingPushed();
});

it('refuses non-durable conversion queues and leaves the recovery obligation intact', function (string $connection) {
    config(['queue.default' => $connection]);
    [$source, $job] = conversionSource();
    expect(ConvertWikiSource::dispatchDurably($job->id))->toBeFalse();
    $this->artisan('wiki:recover-conversions')->expectsOutput('async_queue_required')->assertFailed();
    expect($job->fresh()->status)->toBe('queued')->and($source->fresh()->lifecycle)->toBe('uploaded');
    Queue::assertNothingPushed();
})->with(['sync', 'null', 'deferred', 'background', 'failover', 'missing']);

it('dispatches supported durable queue drivers after commit', function (string $driver) {
    config(['queue.default' => 'conversion-test', 'queue.connections.conversion-test.driver' => $driver]);
    expect(ConvertWikiSource::dispatchDurably('wcv_queue_test'))->toBeTrue();
    Queue::assertPushed(ConvertWikiSource::class, fn (ConvertWikiSource $message) => $message->conversionJobId === 'wcv_queue_test' && $message->connection === 'conversion-test' && $message->afterCommit === true);
})->with(['database', 'redis', 'sqs', 'beanstalkd']);
