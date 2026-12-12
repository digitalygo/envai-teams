<?php

declare(strict_types=1);

use App\Models\ChatAttachment;
use App\Services\Wiki\RawObjectStore;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

function directTextUrl(): string
{
    return '/api/v1/internal/chat-attachments/resolve';
}

function directTextBody($test, array $ids, array $overrides = []): array
{
    return [
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'message' => 'Read the attachment',
        'attachment_ids' => $ids,
        'idempotency_key' => 'direct-text',
        'anonymize' => true,
        ...$overrides,
    ];
}

function directTextUpload($test, string $key, string $contents, string $filename = 'private notes.txt'): ChatAttachment
{
    $response = $test->withToken($test->token)->withHeader('Idempotency-Key', $key)
        ->post($test->base, ['file' => UploadedFile::fake()->createWithContent($filename, $contents)])
        ->assertAccepted()
        ->assertJsonPath('data.lifecycle', 'ready');

    return ChatAttachment::query()->findOrFail($response->json('data.attachment_id'));
}

function directTextCandidate($test, string $format, string $mime, string $name, string $contents): ChatAttachment
{
    $id = 'catt_'.Str::ulid();
    $storageKey = 'chat-attachments/'.$test->project->id.'/'.$test->chat->workspace_id.'/'.$test->chat->id.'/'.$id.'/original';
    Storage::disk('attachment-test')->put($storageKey, $contents);

    return ChatAttachment::query()->create([
        'id' => $id,
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'created_by_user_id' => null,
        'workspace_id' => $test->chat->workspace_id,
        'chat_id' => $test->chat->id,
        'idempotency_key' => 'direct-'.$id,
        'payload_hash' => hash('sha256', $id),
        'original_name' => $name,
        'mime_type' => $mime,
        'byte_size' => strlen($contents),
        'original_sha256' => hash('sha256', $contents),
        'storage_disk' => 'attachment-test',
        'storage_key' => $storageKey,
        'lifecycle' => 'ready',
        'conversion_status' => 'not_required',
        'expires_at' => now()->addDay(),
        'metadata' => ['format' => $format, 'mime_type' => $mime],
    ]);
}

function directTextTurnBinding($test, string $turnId): array
{
    $binding = cronRunningTurn($test->workspace, $test->chat, $test->key->id, $turnId);
    DB::table('execution_turn_journal')->where('turn_id', $turnId)->update(['completion_payload' => json_encode(['anonymize' => true], JSON_THROW_ON_ERROR), 'lease_expires_at' => now()->addMinutes(2)]);

    return ['turn_id' => $turnId, ...$binding];
}

function prepareDirectTextRead($test, string $key, string $contents): array
{
    $source = directTextUpload($test, $key.'-upload', $contents);
    $prepared = $test->withToken('attachment-service')->postJson(directTextUrl(), directTextBody($test, [$source->id], ['direct_text_supported' => true, 'idempotency_key' => $key]))
        ->assertOk()
        ->assertJsonPath('data.manifest.0.mode', 'direct_text');
    $inputId = $prepared->json('data.input_id');
    $turnId = $prepared->json('data.turn_id');
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now(), 'updated_at' => now()]);
    $binding = directTextTurnBinding($test, $turnId);

    return [$source, [
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'content' => [
            'input_id' => $inputId,
            'attachment_id' => $source->id,
            'revision' => 1,
            'sha256' => hash('sha256', $contents),
            'bytes' => strlen($contents),
            'purpose' => 'direct_text',
            ...$binding,
        ],
    ], $binding];
}

it('validates canonical text at upload only when direct text support is enabled', function (): void {
    directTextUpload($this, 'invalid-off', "ok\x07text");

    config(['chat_attachments.direct_text_enabled' => true]);
    $this->withToken($this->token)->withHeader('Idempotency-Key', 'invalid-on')
        ->post($this->base, ['file' => UploadedFile::fake()->createWithContent('private notes.txt', "ok\x07text")])
        ->assertUnprocessable()
        ->assertJsonPath('error.code', 'attachment_direct_text_invalid');

    expect(ChatAttachment::query()->count())->toBe(1);
    Queue::assertNothingPushed();
});

it('prepares a direct text manifest and reads the snapshot under the live claim', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $contents = "\xEF\xBB\xBFHello Alice\r\nsecond line";
    $source = directTextUpload($this, 'direct-upload', $contents);

    $prepared = $this->withToken('attachment-service')->postJson(directTextUrl(), directTextBody($this, [$source->id], ['direct_text_supported' => true]))
        ->assertOk()
        ->assertJsonPath('data.anonymize', true)
        ->assertJsonPath('data.manifest.0.mode', 'direct_text')
        ->assertJsonPath('data.manifest.0.original_name', 'protected.txt')
        ->assertJsonPath('data.manifest.0.mime_type', 'text/plain')
        ->assertJsonPath('data.manifest.0.sha256', hash('sha256', $contents))
        ->assertJsonPath('data.manifest.0.bytes', strlen($contents))
        ->assertJsonPath('data.manifest.0.conversion.status', 'completed');

    expect($prepared->json('data.prepared_input'))->toBe('Read the attachment')
        ->and(json_encode($prepared->json(), JSON_THROW_ON_ERROR))->not->toContain('private notes.txt', 'Hello Alice');

    $inputId = $prepared->json('data.input_id');
    $turnId = $prepared->json('data.turn_id');
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now(), 'updated_at' => now()]);
    $binding = directTextTurnBinding($this, $turnId);
    $content = [
        'project_id' => $this->project->id,
        'api_key_id' => $this->key->id,
        'workspace_id' => $this->workspace->id,
        'chat_id' => $this->chat->id,
        'content' => [
            'input_id' => $inputId,
            'attachment_id' => $source->id,
            'revision' => 1,
            'sha256' => hash('sha256', $contents),
            'bytes' => strlen($contents),
            'purpose' => 'direct_text',
            ...$binding,
        ],
    ];

    $read = $this->withToken('attachment-service')->postJson(directTextUrl(), $content)
        ->assertOk()
        ->assertJsonPath('data.mode', 'direct_text')
        ->assertJsonPath('data.original_name', 'protected.txt');
    expect(base64_decode((string) $read->json('data.data_base64'), true))->toBe($contents);

    $content['content']['fence'] = $binding['fence'] + 9;
    $this->withToken('attachment-service')->postJson(directTextUrl(), $content)
        ->assertNotFound()
        ->assertJsonPath('error.code', 'attachment_input_unavailable');
});

it('fails closed without the internal hint and never falls back to OCR for text', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => true]);
    $source = directTextUpload($this, 'direct-no-hint', 'Hello Alice');

    $this->withToken('attachment-service')->postJson(directTextUrl(), directTextBody($this, [$source->id]))
        ->assertUnprocessable()
        ->assertJsonPath('error.code', 'attachment_protected_ocr_unsupported_format');

    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('fails closed when the direct flag is off even though OCR is on', function (): void {
    config(['chat_attachments.direct_text_enabled' => false, 'chat_attachments.protected_ocr_enabled' => true]);
    $source = directTextCandidate($this, 'txt', 'text/plain', 'private notes.txt', 'Hello Alice');

    $this->withToken('attachment-service')->postJson(directTextUrl(), directTextBody($this, [$source->id], ['direct_text_supported' => true]))
        ->assertUnprocessable()
        ->assertJsonPath('error.code', 'attachment_protected_ocr_unsupported_format');

    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('prepares mixed direct and OCR entries in selection order', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => true]);
    $direct = directTextCandidate($this, 'md', 'text/markdown', 'private notes.md', "# Hello Alice\n");
    $ocr = directTextCandidate($this, 'pdf', 'application/pdf', 'private contract.pdf', protectedPdfContents([['image' => true]]));

    $this->withToken('attachment-service')->postJson(directTextUrl(), directTextBody($this, [$direct->id, $ocr->id], ['direct_text_supported' => true]))
        ->assertOk()
        ->assertJsonPath('data.manifest.0.mode', 'direct_text')
        ->assertJsonPath('data.manifest.0.original_name', 'protected.txt')
        ->assertJsonPath('data.manifest.1.mode', 'ocr_text')
        ->assertJsonPath('data.manifest.1.original_name', 'protected-document');
});

it('keeps the accepted direct classification on replay and requires the hint', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $source = directTextUpload($this, 'direct-replay', 'Hello Alice');
    $body = directTextBody($this, [$source->id], ['direct_text_supported' => true]);

    $this->withToken('attachment-service')->postJson(directTextUrl(), $body)->assertOk();
    $inputId = DB::table('chat_message_inputs')->value('id');

    $this->withToken('attachment-service')->postJson(directTextUrl(), directTextBody($this, [$source->id]))
        ->assertStatus(426)
        ->assertJsonPath('error.code', 'attachment_direct_text_unavailable');
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->value('manifest'))->toContain('"direct_text"');

    $this->withToken('attachment-service')->postJson(directTextUrl(), $body)
        ->assertOk()
        ->assertJsonPath('data.input_id', $inputId)
        ->assertJsonPath('data.manifest.0.mode', 'direct_text');
});

it('keeps non-protected text attachments native', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $source = directTextUpload($this, 'direct-native', 'Hello Alice');

    $this->withToken('attachment-service')->postJson(directTextUrl(), directTextBody($this, [$source->id], ['anonymize' => false]))
        ->assertOk()
        ->assertJsonPath('data.anonymize', false)
        ->assertJsonPath('data.manifest.0.mode', 'native')
        ->assertJsonPath('data.manifest.0.original_name', 'private notes.txt');
});

it('fails closed on a raw direct read when master or direct flags are off or malformed', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $contents = 'Hello Alice secret';
    [, $content] = prepareDirectTextRead($this, 'direct-flags', $contents);

    foreach ([['chat_attachments.direct_text_enabled' => false], ['chat_attachments.enabled' => false], ['chat_attachments.direct_text_enabled' => 'false']] as $override) {
        config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.enabled' => true]);
        config($override);
        $read = $this->withToken('attachment-service')->postJson(directTextUrl(), $content)
            ->assertStatus(426)
            ->assertJsonPath('error.code', 'attachment_direct_text_unavailable');
        expect($read->json())->not->toHaveKey('data')
            ->and($read->getContent())->not->toContain('"bytes"', base64_encode($contents), $contents);
    }
});

it('revalidates claim fence after storage I/O before disclosing direct text', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $contents = 'Hello Alice secret';
    [, $content, $binding] = prepareDirectTextRead($this, 'direct-late-fence', $contents);
    $turnId = $content['content']['turn_id'];
    $realStore = app(RawObjectStore::class);
    $store = Mockery::mock(RawObjectStore::class)->makePartial();
    $store->shouldReceive('verify')->once()->andReturnUsing(function (string $disk, string $key, ?string $version, string $sha256, int $bytes) use ($realStore, $turnId, $binding): array {
        $result = $realStore->verify($disk, $key, $version, $sha256, $bytes);
        DB::table('execution_turn_journal')->where('turn_id', $turnId)->update(['fence' => $binding['fence'] + 9]);

        return $result;
    });
    app()->instance(RawObjectStore::class, $store);

    $read = $this->withToken('attachment-service')->postJson(directTextUrl(), $content)
        ->assertNotFound()
        ->assertJsonPath('error.code', 'attachment_input_unavailable');
    expect($read->json())->not->toHaveKey('data')
        ->and($read->getContent())->not->toContain('"bytes"', base64_encode($contents), $contents);
    app()->instance(RawObjectStore::class, $realStore);
});

it('requires the bound sealed payload on direct replay without plaintext degradation', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $source = directTextUpload($this, 'direct-sealed-replay', 'Hello Alice');
    $body = directTextBody($this, [$source->id], ['direct_text_supported' => true, 'idempotency_key' => 'direct-sealed']);
    $this->withToken('attachment-service')->postJson(directTextUrl(), $body)->assertOk();
    $inputId = DB::table('chat_message_inputs')->value('id');
    DB::table('chat_message_inputs')->where('id', $inputId)->update([
        'protected_payload_version' => null,
        'protected_payload' => null,
        'message' => 'Read the attachment',
        'prepared_input' => 'Read the attachment Hello Alice',
    ]);

    $this->withToken('attachment-service')->postJson(directTextUrl(), $body)
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'attachment_checksum_mismatch');
});

it('rejects unknown or malformed explicit manifest modes on replay and keeps omitted legacy mode', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $source = directTextUpload($this, 'direct-mode-replay', 'Hello Alice');
    $body = directTextBody($this, [$source->id], ['direct_text_supported' => true, 'idempotency_key' => 'direct-mode']);
    $this->withToken('attachment-service')->postJson(directTextUrl(), $body)->assertOk();
    $inputId = DB::table('chat_message_inputs')->value('id');
    $originalManifest = json_decode((string) DB::table('chat_message_inputs')->where('id', $inputId)->value('manifest'), true, 64, JSON_THROW_ON_ERROR);

    $bogus = $originalManifest;
    $bogus[0]['mode'] = 'bogus';
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['manifest' => json_encode($bogus, JSON_THROW_ON_ERROR)]);
    $this->withToken('attachment-service')->postJson(directTextUrl(), $body)
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'attachment_checksum_mismatch');

    $malformed = $originalManifest;
    $malformed[0]['mode'] = 123;
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['manifest' => json_encode($malformed, JSON_THROW_ON_ERROR)]);
    $this->withToken('attachment-service')->postJson(directTextUrl(), $body)
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'attachment_checksum_mismatch');

    $omitted = $originalManifest;
    unset($omitted[0]['mode']);
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['manifest' => json_encode($omitted, JSON_THROW_ON_ERROR)]);
    $replay = $this->withToken('attachment-service')->postJson(directTextUrl(), $body)->assertOk();
    expect($replay->json('data.manifest.0'))->not->toHaveKey('mode');
});

function invalidateAfterJournalLock(callable $invalidate): object
{
    $state = new class
    {
        public bool $fired = false;
    };
    DB::listen(function ($query) use ($invalidate, $state): void {
        if ($state->fired || ! str_contains((string) $query->sql, 'execution_turn_journal') || ! str_contains(strtolower((string) $query->sql), 'for update')) {
            return;
        }
        $state->fired = true;
        $invalidate();
    });

    return $state;
}

it('revalidates the origin key after the journal lock before disclosing direct text', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $contents = 'Hello Alice secret';
    [, $content] = prepareDirectTextRead($this, 'direct-late-key', $contents);
    $state = invalidateAfterJournalLock(function (): void {
        DB::table('api_keys')->where('id', $this->key->id)->update(['revoked_at' => now()]);
    });

    $read = $this->withToken('attachment-service')->postJson(directTextUrl(), $content)
        ->assertForbidden()
        ->assertJsonPath('error.code', 'forbidden_scope');
    expect($state->fired)->toBeTrue()
        ->and($read->json())->not->toHaveKey('data')
        ->and($read->getContent())->not->toContain('"bytes"', base64_encode($contents), $contents);
});

it('revalidates retention after the journal lock before disclosing direct text', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $contents = 'Hello Alice secret';
    [, $content] = prepareDirectTextRead($this, 'direct-late-retention', $contents);
    $inputId = $content['content']['input_id'];
    $state = invalidateAfterJournalLock(function () use ($inputId): void {
        DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now()->subDays(30)]);
    });

    $read = $this->withToken('attachment-service')->postJson(directTextUrl(), $content)
        ->assertNotFound()
        ->assertJsonPath('error.code', 'attachment_input_unavailable');
    expect($state->fired)->toBeTrue()
        ->and($read->json())->not->toHaveKey('data')
        ->and($read->getContent())->not->toContain('"bytes"', base64_encode($contents), $contents);
});

it('revalidates live parents after the journal lock before disclosing direct text', function (): void {
    config(['chat_attachments.direct_text_enabled' => true, 'chat_attachments.protected_ocr_enabled' => false]);
    $contents = 'Hello Alice secret';
    [, $content] = prepareDirectTextRead($this, 'direct-late-parent', $contents);
    $state = invalidateAfterJournalLock(function (): void {
        DB::table('chats')->where('id', $this->chat->id)->update(['deleted_at' => now()]);
    });

    $read = $this->withToken('attachment-service')->postJson(directTextUrl(), $content)
        ->assertNotFound()
        ->assertJsonPath('error.code', 'attachment_input_unavailable');
    expect($state->fired)->toBeTrue()
        ->and($read->json())->not->toHaveKey('data')
        ->and($read->getContent())->not->toContain('"bytes"', base64_encode($contents), $contents);
});
