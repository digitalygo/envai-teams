<?php

declare(strict_types=1);

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiUsageScope;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\FileConversionJob;
use App\Models\Project;
use App\Models\WikiSource;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

function unsupportedChatAttachmentUpload(string $format): UploadedFile
{
    if ($format === 'png') {
        $contents = base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/af8AAAAASUVORK5CYII=', true);

        return UploadedFile::fake()->createWithContent('notes.png', $contents);
    }

    $path = tempnam(sys_get_temp_dir(), 'chat-attachment-ooxml');
    if ($path === false) {
        throw new RuntimeException('Unable to create OOXML fixture');
    }
    $archive = new ZipArchive;
    if ($archive->open($path, ZipArchive::OVERWRITE) !== true) {
        unlink($path);
        throw new RuntimeException('Unable to create OOXML fixture');
    }
    if ($format === 'docx') {
        $archive->addFromString('[Content_Types].xml', '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>');
        $archive->addFromString('word/document.xml', '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body/></w:document>');
    } else {
        $archive->addFromString('[Content_Types].xml', '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>');
        $archive->addFromString('xl/workbook.xml', '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheets/></workbook>');
    }
    $archive->close();
    try {
        $contents = file_get_contents($path);
    } finally {
        unlink($path);
    }
    if ($contents === false) {
        throw new RuntimeException('Unable to read OOXML fixture');
    }

    return UploadedFile::fake()->createWithContent('notes.'.$format, $contents);
}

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

it('stores legacy converted originals and converts without Wiki indexing', function (): void {
    $source = legacyChatAttachment($this);
    convertChatAttachment($source);
    $source->refresh();
    expect(WikiSource::query()->count())->toBe(0);
    expect($source->lifecycle)->toBe('ready')->and($source->conversion_status)->toBe('completed');
    expect(Storage::disk('attachment-test')->get($source->storage_key))->toBe('Complete source text');
    expect(Storage::disk('attachment-test')->get($source->metadata['derived']['key']))->toBe('Complete source text');
    $this->getJson($this->base.'/'.$source->id)->assertOk()->assertJsonPath('data.usage_cost.invocation_count', 0);
    Queue::assertPushed(ConvertWikiSource::class, 1);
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

it('rejects newly uploaded non-native formats before creating conversion work', function (string $format): void {
    $this->withHeader('Idempotency-Key', 'unsupported-'.$format)
        ->post($this->base, ['file' => unsupportedChatAttachmentUpload($format)])
        ->assertUnprocessable()
        ->assertJsonPath('error.code', 'unsupported_native_format');

    expect(ChatAttachment::query()->count())->toBe(0)
        ->and(FileConversionJob::query()->count())->toBe(0)
        ->and(AiUsageScope::query()->count())->toBe(0)
        ->and(Storage::disk('attachment-test')->allFiles('chat-attachments'))->toBe([]);
    Queue::assertNothingPushed();
})->with(['docx', 'xlsx', 'png']);

it('rejects changed native replay unsupported formats missing keys and upload overflow', function (): void {
    uploadChatAttachment($this);
    $this->withHeader('Idempotency-Key', 'upload-one')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', 'different')])->assertConflict();
    $this->withHeader('Idempotency-Key', 'unsupported')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.png', 'bytes')])->assertUnprocessable();
    $this->withHeader('Idempotency-Key', '')->post($this->base, [])->assertUnprocessable();
    config(['chat_attachments.max_upload_bytes' => 2]);
    $this->withHeader('Idempotency-Key', 'large')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', 'large')])->assertStatus(413);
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

it('never publishes derived content when a chat workspace or project is deleted after queueing', function (string $parent): void {
    $source = legacyChatAttachment($this);
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    match ($parent) {
        'chat' => Chat::query()->whereKey($this->chat->id)->delete(),
        'workspace' => Workspace::query()->whereKey($this->workspace->id)->delete(),
        'project' => Project::query()->whereKey($this->workspace->project_id)->delete(),
    };

    expect(fn () => convertChatAttachment($source))->toThrow(ModelNotFoundException::class);
    expect($source->fresh()->lifecycle)->toBe('uploaded')->and($source->fresh()->metadata)->not->toHaveKey('derived')->and($job->fresh()->status)->not->toBe('completed');
    expect(Storage::disk('attachment-test')->allFiles('chat-attachments/'.$this->project->id.'/'.$this->workspace->id.'/'.$this->chat->id.'/'.$source->id.'/derived'))->toBe([]);
})->with(['chat', 'workspace', 'project']);
