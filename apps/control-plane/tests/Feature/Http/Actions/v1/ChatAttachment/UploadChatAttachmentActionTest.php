<?php

declare(strict_types=1);
use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\WikiSource;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('stores immutable originals, deduplicates uploads and converts without Wiki indexing', function (): void {
    $source = uploadChatAttachment($this);
    expect(uploadChatAttachment($this)->id)->toBe($source->id);
    expect(WikiSource::query()->count())->toBe(0);
    convertChatAttachment($source);
    $source->refresh();
    expect($source->lifecycle)->toBe('ready')->and($source->conversion_status)->toBe('completed');
    expect(Storage::disk('attachment-test')->get($source->storage_key))->toBe('Complete source text');
    expect(Storage::disk('attachment-test')->get($source->metadata['derived']['key']))->toBe('Complete source text');
    $this->getJson($this->base.'/'.$source->id)->assertOk()->assertJsonPath('data.usage_cost.invocation_count', 0);
    Queue::assertPushed(ConvertWikiSource::class, 1);
});

it('rejects changed replay, unsupported formats, missing keys and upload overflow', function (): void {
    uploadChatAttachment($this);
    $this->withHeader('Idempotency-Key', 'upload-one')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', 'different')])->assertConflict();
    $this->withHeader('Idempotency-Key', 'unsupported')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.png', 'bytes')])->assertUnprocessable();
    $this->withHeader('Idempotency-Key', '')->post($this->base, [])->assertUnprocessable();
    config(['chat_attachments.max_upload_bytes' => 2]);
    $this->withHeader('Idempotency-Key', 'large')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', 'large')])->assertStatus(413);
});
