<?php

declare(strict_types=1);

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiUsageScope;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('stores immutable native originals without conversion and deduplicates uploads', function (): void {
    $source = uploadChatAttachment($this);
    expect(uploadChatAttachment($this)->id)->toBe($source->id);
    expect($source->lifecycle)->toBe('ready')->and($source->conversion_status)->toBe('not_required');
    expect(Storage::disk('attachment-test')->get($source->storage_key))->toBe('Complete source text');
    expect($source->metadata)->toHaveKey('native_original');
    expect(FileConversionJob::query()->count())->toBe(0)->and(AiUsageScope::query()->count())->toBe(0)->and(WikiSource::query()->count())->toBe(0);
    Queue::assertNothingPushed();
    $this->getJson($this->base.'/'.$source->id)->assertOk()->assertJsonPath('data.conversion.status', 'not_required')->assertJsonPath('data.derived', null)->assertJsonPath('data.usage_cost.invocation_count', 0);
});

it('keeps legacy converted records and their explicit conversion regression working', function (): void {
    $source = legacyChatAttachment($this);
    convertChatAttachment($source);
    $source->refresh();
    expect($source->lifecycle)->toBe('ready')->and($source->conversion_status)->toBe('completed');
    expect(Storage::disk('attachment-test')->get($source->storage_key))->toBe('Complete source text');
    expect(Storage::disk('attachment-test')->get($source->metadata['derived']['key']))->toBe('Complete source text');
    Queue::assertPushed(ConvertWikiSource::class, 1);
});

it('rejects changed replay unsupported formats missing keys and upload overflow', function (): void {
    uploadChatAttachment($this);
    $this->withHeader('Idempotency-Key', 'upload-one')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', 'different')])->assertConflict();
    $this->withHeader('Idempotency-Key', 'unsupported')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.png', 'bytes')])->assertUnprocessable();
    $this->withHeader('Idempotency-Key', '')->post($this->base, [])->assertUnprocessable();
    config(['chat_attachments.max_upload_bytes' => 2]);
    $this->withHeader('Idempotency-Key', 'large')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', 'large')])->assertStatus(413);
    config(['chat_attachments.max_upload_bytes' => 1_000_000_000, 'chat_attachments.max_original_bytes' => 2]);
    $this->withHeader('Idempotency-Key', 'native-large')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', 'large')])->assertStatus(413);
});
