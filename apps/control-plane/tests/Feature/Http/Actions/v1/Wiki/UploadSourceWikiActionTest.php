<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\UploadSourceWikiAction;
use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiUsageScope;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Models\Workspace;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    config(['queue.default' => 'database', 'wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'wiki.service_token' => 'testing-service-token']);
    Storage::fake('wiki-test');
    Queue::fake();
    $this->workspace = Workspace::factory()->create();
    $this->actingAs($this->workspace->owner);
    $this->base = '/api/v1/workspaces/'.$this->workspace->id;
});

it('accepts durable original before asynchronous conversion and deduplicates replay', function (): void {
    $file = UploadedFile::fake()->createWithContent('manual.md', "# Manual\n");
    $result = $this->withHeader('Idempotency-Key', 'upload-1')->post($this->base.'/files/sources', ['file' => $file])->assertAccepted()->assertJsonPath('data.conversion.status', 'queued')->assertJsonPath('data.indexing.status', 'pending_conversion');
    $id = $result->json('data.file_id');
    $source = WikiSource::query()->findOrFail($id);
    Storage::disk('wiki-test')->assertExists($source->storage_key);
    expect(Storage::disk('wiki-test')->get($source->storage_key))->toBe("# Manual\n");
    $this->withHeader('Idempotency-Key', 'upload-1')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('manual.md', "# Manual\n")])->assertAccepted()->assertJsonPath('data.file_id', $id);
    expect(WikiSource::query()->count())->toBe(1);
    Queue::assertPushed(ConvertWikiSource::class, 1);
});

it('stages an explicit original source without conversion, scope or automatic analysis', function (): void {
    $file = UploadedFile::fake()->createWithContent('original.md', "# Original source\n");
    $result = $this->withHeader('Idempotency-Key', 'original-1')->post($this->base.'/files/sources', ['file' => $file, 'processing' => 'original'])->assertAccepted()->assertJsonPath('data.conversion.status', 'not_required')->assertJsonPath('data.indexing.status', 'pending')->assertJsonPath('data.lifecycle', 'inbox');
    $source = WikiSource::query()->findOrFail($result->json('data.file_id'));
    expect(Storage::disk('wiki-test')->get($source->storage_key))->toBe("# Original source\n");
    expect(FileConversionJob::query()->count())->toBe(0)->and(AiUsageScope::query()->count())->toBe(0);
    Queue::assertNothingPushed();
    $this->withHeader('Idempotency-Key', 'original-1')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', "# Original source\n"), 'processing' => 'original'])->assertAccepted()->assertJsonPath('data.file_id', $source->id);
    $this->withHeader('Idempotency-Key', 'original-1')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', "# Original source\n")])->assertConflict();
    $this->postJson($this->base.'/wiki/outbox/files', ['file_id' => $source->id])->assertSuccessful()->assertJsonPath('data.lifecycle', 'outbox');
    expect(WikiSource::query()->count())->toBe(1);
});

it('rejects changed upload replay unsupported formats missing key and byte overflow', function (): void {
    $this->post($this->base.'/files/sources', [])->assertUnprocessable();
    $this->withHeader('Idempotency-Key', 'bad')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('x.png', 'x')])->assertUnprocessable();
    $this->withHeader('Idempotency-Key', 'stable')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('x.txt', 'one')])->assertAccepted();
    $this->withHeader('Idempotency-Key', 'stable')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('x.txt', 'two')])->assertConflict();
    config(['wiki.max_upload_bytes' => 2]);
    $this->withHeader('Idempotency-Key', 'large')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('x.txt', 'three')])->assertStatus(413);
});

it('accepts only the durable obligation when a synchronous queue is misconfigured', function (): void {
    config(['queue.default' => 'sync']);
    $result = $this->withHeader('Idempotency-Key', 'sync-boundary')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('source.txt', 'text')])->assertAccepted();
    expect(WikiSource::query()->findOrFail($result->json('data.file_id'))->conversion_status)->toBe('queued');
    Queue::assertNotPushed(ConvertWikiSource::class);
});

it('runs durable source upload from validated data without an HTTP request', function (): void {
    auth()->logout();
    $content = "# Direct upload\n";
    $data = collect(['file' => UploadedFile::fake()->createWithContent('direct.md', $content), 'idempotency_key' => 'direct-upload']);

    $source = UploadSourceWikiAction::run($data, $this->workspace);

    expect($source)->toBeInstanceOf(WikiSource::class)
        ->and($source->workspace_id)->toBe($this->workspace->id)
        ->and($source->conversion_status)->toBe('queued')
        ->and(Storage::disk('wiki-test')->get($source->storage_key))->toBe($content)
        ->and(UploadSourceWikiAction::run($data, $this->workspace)->is($source))->toBeTrue();
    Queue::assertPushed(ConvertWikiSource::class, 1);
});
