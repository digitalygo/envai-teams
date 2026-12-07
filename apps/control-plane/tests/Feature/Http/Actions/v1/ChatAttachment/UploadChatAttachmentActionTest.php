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

function chatAttachmentUploadFixture(string $format): UploadedFile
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
        $archive->addFromString('[Content_Types].xml', '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/></Types>');
        $archive->addFromString('word/document.xml', '<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Synthetic DOCX text</w:t></w:r></w:p></w:body></w:document>');
        $mainPart = 'word/document.xml';
    } else {
        $archive->addFromString('[Content_Types].xml', '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/></Types>');
        $archive->addFromString('xl/workbook.xml', '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>');
        $archive->addFromString('xl/_rels/workbook.xml.rels', '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>');
        $archive->addFromString('xl/worksheets/sheet1.xml', '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Synthetic XLSX text</t></is></c></row></sheetData></worksheet>');
        $mainPart = 'xl/workbook.xml';
    }
    $archive->addFromString('_rels/.rels', '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="'.$mainPart.'"/></Relationships>');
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

it('rejects newly uploaded non-native formats when protected OCR is off', function (string $format): void {
    config(['chat_attachments.protected_ocr_enabled' => false]);

    $this->withHeader('Idempotency-Key', 'unsupported-'.$format)
        ->post($this->base, ['file' => chatAttachmentUploadFixture($format)])
        ->assertUnprocessable()
        ->assertJsonPath('error.code', 'unsupported_native_format');

    expect(ChatAttachment::query()->count())->toBe(0)
        ->and(FileConversionJob::query()->count())->toBe(0)
        ->and(AiUsageScope::query()->count())->toBe(0)
        ->and(Storage::disk('attachment-test')->allFiles('chat-attachments'))->toBe([]);
    Queue::assertNothingPushed();
})->with(['docx', 'xlsx', 'png']);

it('prepares an ordinary Office upload for protected OCR without starting OCR or billing', function (string $format, string $mime): void {
    config(['chat_attachments.protected_ocr_enabled' => true, 'billing.enabled' => true]);
    $file = chatAttachmentUploadFixture($format);
    $contents = file_get_contents($file->getRealPath());

    $upload = $this->withHeader('Idempotency-Key', 'office-upload')
        ->post($this->base, ['file' => $file])
        ->assertAccepted()
        ->assertJsonPath('data.lifecycle', 'ready')
        ->assertJsonPath('data.mime_type', $mime)
        ->assertJsonPath('data.conversion.status', 'not_required')
        ->assertJsonPath('data.usage_cost.invocation_count', 0)
        ->assertJsonMissingPath('data.mode');
    $source = ChatAttachment::query()->findOrFail($upload->json('data.attachment_id'));
    expect($source->metadata['format'])->toBe($format)
        ->and(Storage::disk('attachment-test')->get($source->storage_key))->toBe($contents)
        ->and(Storage::disk('attachment-test')->getVisibility($source->storage_key))->toBe('private');
    $this->assertDatabaseEmpty('chat_message_inputs');

    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', [
        'project_id' => $this->project->id,
        'api_key_id' => $this->key->id,
        'workspace_id' => $this->workspace->id,
        'chat_id' => $this->chat->id,
        'idempotency_key' => 'office-prepare',
        'message' => 'Read the attachment',
        'attachment_ids' => [$source->id],
        'anonymize' => true,
    ])->assertOk()
        ->assertJsonPath('data.prepared_input', 'Read the attachment')
        ->assertJsonPath('data.manifest.0.attachment_id', $source->id)
        ->assertJsonPath('data.manifest.0.mode', 'ocr_text')
        ->assertJsonPath('data.manifest.0.original_name', 'protected-document')
        ->assertJsonPath('data.manifest.0.mime_type', $mime)
        ->assertJsonPath('data.manifest.0.sha256', hash('sha256', $contents))
        ->assertJsonPath('data.manifest.0.conversion.status', 'pending');

    $this->assertDatabaseEmpty('file_conversion_jobs');
    $this->assertDatabaseEmpty('ai_usage_scopes');
    $this->assertDatabaseEmpty('billing_reservations');
    $this->assertDatabaseEmpty('chat_protected_ocr_attempts');
    Queue::assertNothingPushed();
})->with([
    'docx' => ['docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'],
    'xlsx' => ['xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'],
]);

it('rejects unsupported types and mismatched Office files even when protected OCR is on', function (): void {
    config(['chat_attachments.protected_ocr_enabled' => true]);
    $xlsx = chatAttachmentUploadFixture('xlsx');

    $this->withHeader('Idempotency-Key', 'unsupported-png')
        ->post($this->base, ['file' => chatAttachmentUploadFixture('png')])
        ->assertUnprocessable()
        ->assertJsonPath('error.code', 'unsupported_native_format');
    $this->withHeader('Idempotency-Key', 'mismatched-office')
        ->post($this->base, ['file' => UploadedFile::fake()->createWithContent('notes.docx', file_get_contents($xlsx->getRealPath()))])
        ->assertUnprocessable()
        ->assertJsonPath('error.code', 'source_mime_mismatch');

    $this->assertDatabaseEmpty('chat_attachments');
    expect(Storage::disk('attachment-test')->allFiles('chat-attachments'))->toBe([]);
    Queue::assertNothingPushed();
});

it('rejects new legacy protected text uploads when protected OCR is on', function (): void {
    config(['chat_attachments.protected_ocr_enabled' => true, 'chat_attachments.protected_text_enabled' => true]);

    $this->withHeader('Idempotency-Key', 'legacy-protected-upload')
        ->post($this->base, [
            'file' => UploadedFile::fake()->createWithContent('protected.pdf', protectedPdfContents([['text' => 'Protected source text']])),
            'mode' => 'protected_text',
        ])
        ->assertStatus(426)
        ->assertJsonPath('error.code', 'chat_attachments_unavailable');

    $this->assertDatabaseEmpty('chat_attachments');
    expect(Storage::disk('attachment-test')->allFiles('chat-attachments'))->toBe([]);
    Queue::assertNothingPushed();
});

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
