<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\DownloadSourceWikiAction;
use App\Models\Workspace;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\WikiException;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Routing\Exceptions\StreamedResponseException;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\VersionedObjectDisk;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config(['wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'wiki.service_token' => 'testing-service-token']);
    Storage::fake('wiki-test');
    Queue::fake();
    $tenant = WikiFixtures::tenant();
    $this->workspace = $tenant['workspace'];
    $this->key = $tenant['key'];
    $this->token = $tenant['token'];
    $this->withToken($this->token);
    $this->base = '/api/v1/workspaces/'.$this->workspace->id;
});

it('streams an active original and refuses withdrawn source bytes', function (): void {
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw']);
    Storage::disk('wiki-test')->put($source->storage_key, 'text');
    $response = $this->get($this->base.'/files/sources/'.$source->id.'/download')->assertSuccessful();
    expect($response->streamedContent())->toBe('text');
    app(SourceStagingService::class)->withdraw($this->workspace->id, $source->id);
    $this->get($this->base.'/files/sources/'.$source->id.'/download')->assertNotFound();
});

it('streams the exact long S3 version and refuses an unreadable object stream', function (): void {
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw', 'storage_disk' => 's3', 'storage_version_id' => str_repeat('version-', 50)]);
    $disk = new VersionedObjectDisk;
    Storage::shouldReceive('disk')->with('s3')->andReturn($disk);
    $response = $this->get($this->base.'/files/sources/'.$source->id.'/download')->assertSuccessful();
    expect($response->streamedContent())->toBe('text')->and($disk->calls[0][1]['VersionId'])->toBe($source->storage_version_id);
    $source->update(['storage_disk' => 'missing-stream']);
    $bad = new class
    {
        public function readStream(string $key): false
        {
            return false;
        }
    };
    Storage::shouldReceive('disk')->with('missing-stream')->andReturn($bad);
    $this->get($this->base.'/files/sources/'.$source->id.'/download')->assertStatus(503);
});

it('rechecks withdrawal after storage fetch and before the first deferred response byte', function (): void {
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw', 'storage_disk' => 's3']);
    $disk = new VersionedObjectDisk;
    $disk->duringGet = fn () => app(SourceStagingService::class)->withdraw($this->workspace->id, $source->id);
    Storage::shouldReceive('disk')->with('s3')->andReturn($disk);
    $this->get($this->base.'/files/sources/'.$source->id.'/download')->assertNotFound();
    $second = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw', 'storage_disk' => 's3']);
    $disk->duringGet = null;
    $response = $this->get($this->base.'/files/sources/'.$second->id.'/download')->assertSuccessful()->assertHeader('Content-Length', '4');
    app(SourceStagingService::class)->withdraw($this->workspace->id, $second->id);
    ob_start();
    try {
        expect(fn () => $response->baseResponse->sendContent())->toThrow(StreamedResponseException::class, 'source unavailable');
        expect(ob_get_contents())->toBe('');
    } finally {
        ob_end_clean();
    }
});

it('withholds a newly read chunk when the source is withdrawn while storage reads', function (): void {
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw', 'storage_disk' => 'delayed-read']);
    $filter = new class extends php_user_filter
    {
        private bool $fired = false;

        public function filter($in, $out, &$consumed, bool $closing): int
        {
            while ($bucket = stream_bucket_make_writeable($in)) {
                if (! $this->fired) {
                    $this->fired = true;
                    ($this->params)();
                }
                $consumed += $bucket->datalen;
                stream_bucket_append($out, $bucket);
            }

            return PSFS_PASS_ON;
        }
    };
    stream_filter_register('wiki-withdraw-read', $filter::class);
    $stream = fopen('php://temp', 'w+b');
    fwrite($stream, 'text');
    rewind($stream);
    stream_filter_append($stream, 'wiki-withdraw-read', STREAM_FILTER_READ, fn () => app(SourceStagingService::class)->withdraw($this->workspace->id, $source->id));
    $disk = new class($stream)
    {
        public function __construct(private $stream) {}

        public function readStream(string $path)
        {
            return $this->stream;
        }
    };
    Storage::shouldReceive('disk')->with('delayed-read')->andReturn($disk);
    $response = $this->get($this->base.'/files/sources/'.$source->id.'/download')->assertSuccessful();
    ob_start();
    try {
        expect(fn () => $response->baseResponse->sendContent())->toThrow(StreamedResponseException::class, 'source unavailable');
        expect(ob_get_contents())->toBe('');
    } finally {
        ob_end_clean();
    }
    expect($source->fresh()->lifecycle)->toBe('outbox');
});

it('runs a scoped original download without an HTTP request and returns source metadata with byte chunks', function (): void {
    auth()->logout();
    $content = str_repeat('source bytes ', 10000);
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw', 'byte_size' => strlen($content)]);
    Storage::disk('wiki-test')->put($source->storage_key, $content);

    $download = DownloadSourceWikiAction::run(collect(), $this->workspace, $source->id);

    expect($download['source']->is($source))->toBeTrue()
        ->and(implode('', iterator_to_array($download['chunks'])))->toBe($content)
        ->and(fn () => DownloadSourceWikiAction::run(collect(), Workspace::factory()->create(), $source->id))->toThrow(ModelNotFoundException::class);
    $source->update(['withdrawn_at' => now()]);
    expect(fn () => DownloadSourceWikiAction::run(collect(), $this->workspace, $source->id))->toThrow(WikiException::class, 'source unavailable');
});

it('rechecks a direct download before yielding bytes after withdrawal', function (): void {
    auth()->logout();
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw']);
    Storage::disk('wiki-test')->put($source->storage_key, 'text');
    $download = DownloadSourceWikiAction::run(collect(), $this->workspace, $source->id);
    app(SourceStagingService::class)->withdraw($this->workspace->id, $source->id);

    expect(fn () => iterator_to_array($download['chunks']))->toThrow(WikiException::class, 'source unavailable');
});
