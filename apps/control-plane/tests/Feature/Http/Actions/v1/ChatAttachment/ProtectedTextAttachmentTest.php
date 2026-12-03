<?php

declare(strict_types=1);

use App\Models\AiUsageScope;
use App\Models\ChatAttachment;
use App\Models\FileConversionJob;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\Wiki\WikiException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\WikiFixtures;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
    config(['chat_attachments.protected_text_enabled' => true]);
});

function protectedUploadResponse($test, string $key, string $contents, string $filename = 'protected.pdf', ?string $mode = 'protected_text')
{
    $payload = ['file' => UploadedFile::fake()->createWithContent($filename, $contents)];
    if ($mode !== null) {
        $payload['mode'] = $mode;
    }

    return $test->withToken($test->token)->withHeader('Idempotency-Key', $key)->post($test->base, $payload);
}

function protectedResolveBody($test, array $ids, string $key = 'protected-message', string $message = 'Read the protected file'): array
{
    return ['project_id' => $test->project->id, 'api_key_id' => $test->key->id, 'workspace_id' => $test->workspace->id, 'chat_id' => $test->chat->id, 'message' => $message, 'attachment_ids' => $ids, 'idempotency_key' => $key, 'anonymize' => true];
}

function protectedTurnBinding($test, string $turnId): array
{
    $binding = cronRunningTurn($test->workspace, $test->chat, $test->key->id, $turnId);
    DB::table('execution_turn_journal')->where('turn_id', $turnId)->update(['completion_payload' => json_encode(['anonymize' => true], JSON_THROW_ON_ERROR), 'lease_expires_at' => now()->addMinutes(2)]);

    return ['turn_id' => $turnId, ...$binding];
}

function acceptProtectedInput(string $inputId): void
{
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now(), 'updated_at' => now()]);
}

function insertLegacyPlaintextInput($test, string $key, string $message, bool $anonymize): string
{
    $hash = $anonymize
        ? hash('sha256', json_encode(['hash_version' => 2, 'anonymize' => true, 'message' => $message, 'attachment_ids' => [], 'dictionary' => []], JSON_THROW_ON_ERROR))
        : hash('sha256', json_encode([$message, []], JSON_THROW_ON_ERROR));
    $id = 'cmi_'.Str::ulid();
    DB::table('chat_message_inputs')->insert([
        'id' => $id,
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'actor_user_id' => null,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'idempotency_key' => $key,
        'payload_hash' => $hash,
        'turn_id' => 'cmpl_'.Str::ulid(),
        'message' => $message,
        'prepared_input' => $message,
        'manifest' => json_encode([], JSON_THROW_ON_ERROR),
        'private_files' => json_encode([], JSON_THROW_ON_ERROR),
        'snapshot_plan' => json_encode([], JSON_THROW_ON_ERROR),
        'snapshot_state' => 'ready',
        'snapshot_fence' => 0,
        'snapshot_claim_token' => null,
        'snapshot_lease_expires_at' => null,
        'retention_days' => 14,
        'draft_retention_hours' => 24,
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    return $id;
}

it('accepts a digital protected pdf as ready without conversion work', function (): void {
    $response = protectedUploadResponse($this, 'protected-digital', protectedPdfContents([['text' => 'First page'], ['text' => 'Second page']]))->assertAccepted();
    expect($response->json('data.mode'))->toBe('protected_text');
    $source = ChatAttachment::query()->findOrFail($response->json('data.attachment_id'));
    expect($source->mode)->toBe('protected_text')->and($source->lifecycle)->toBe('ready')->and($source->conversion_status)->toBe('completed')->and($source->mime_type)->toBe('application/pdf');
    expect(Storage::disk('attachment-test')->get($source->storage_key))->toBe(protectedPdfContents([['text' => 'First page'], ['text' => 'Second page']]));
    expect(FileConversionJob::query()->count())->toBe(0)->and(AiUsageScope::query()->count())->toBe(0);
    Queue::assertNothingPushed();
    $this->getJson($this->base.'/'.$source->id)->assertOk()->assertJsonPath('data.mode', 'protected_text')->assertJsonPath('data.conversion.status', 'completed')->assertJsonPath('data.derived', null);
});

it('keeps native upload responses without a mode field', function (): void {
    $response = protectedUploadResponse($this, 'native-no-mode', 'Complete source text', 'notes.txt', null)->assertAccepted();
    expect($response->json('data'))->not->toHaveKey('mode');
    $source = ChatAttachment::query()->findOrFail($response->json('data.attachment_id'));
    expect($source->mode)->toBe('native');
    $this->getJson($this->base.'/'.$source->id)->assertOk();
    expect($this->getJson($this->base.'/'.$source->id)->json('data'))->not->toHaveKey('mode');
});

it('rejects protected uploads while the protected flag is disabled', function (): void {
    config(['chat_attachments.protected_text_enabled' => false]);
    protectedUploadResponse($this, 'protected-flag-off', protectedPdfContents([['text' => 'Text']]))->assertStatus(426)->assertJsonPath('error.code', 'chat_attachments_unavailable');
    expect(ChatAttachment::query()->count())->toBe(0)->and(Storage::disk('attachment-test')->allFiles('chat-attachments'))->toBe([]);
    Queue::assertNothingPushed();
});

it('rejects non pdf files in protected mode', function (): void {
    protectedUploadResponse($this, 'protected-txt', 'Complete source text', 'notes.txt')->assertUnprocessable()->assertJsonPath('error.code', 'protected_text_requires_pdf');
    expect(ChatAttachment::query()->count())->toBe(0);
});

it('rejects scanned and mixed pdfs without extractable text on every page', function (array $pages): void {
    protectedUploadResponse($this, 'protected-scanned-'.count($pages), protectedPdfContents($pages))->assertUnprocessable()->assertJsonPath('error.code', 'protected_text_pdf_invalid');
    expect(ChatAttachment::query()->count())->toBe(0)->and(FileConversionJob::query()->count())->toBe(0);
})->with([
    'scanned' => [[[]]],
    'mixed' => [[['text' => 'First page'], []]],
]);

it('rejects pdfs with a detected raster image', function (): void {
    protectedUploadResponse($this, 'protected-image', protectedPdfContents([['text' => 'With image', 'image' => 1]]))->assertUnprocessable()->assertJsonPath('error.code', 'protected_text_pdf_invalid');
    expect(ChatAttachment::query()->count())->toBe(0);
});

it('rejects malformed and unknown bytes in protected mode', function (): void {
    protectedUploadResponse($this, 'protected-unknown', '%PDF-1.4\nnot a document', 'unknown.pdf')->assertUnprocessable();
    expect(ChatAttachment::query()->count())->toBe(0);
});

it('honours the protected per file and per turn limits', function (): void {
    $contents = protectedPdfContents([['text' => 'Limited text']]);
    config(['chat_attachments.max_protected_bytes' => strlen($contents) - 1]);
    protectedUploadResponse($this, 'protected-too-large', $contents)->assertStatus(413)->assertJsonPath('error.code', 'upload_too_large');
    config(['chat_attachments.max_protected_bytes' => strlen($contents)]);
    $first = uploadProtectedChatAttachment($this, 'protected-limit-one', $contents);
    $second = uploadProtectedChatAttachment($this, 'protected-limit-two', $contents);
    config(['chat_attachments.max_protected_total_bytes' => strlen($contents)]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$first->id, $second->id], 'protected-total-limit'))->assertUnprocessable()->assertJsonPath('error.code', 'attachment_protected_resource_limit');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('binds the mode to upload idempotency on both directions', function (): void {
    $contents = protectedPdfContents([['text' => 'Stable bytes']]);
    $created = protectedUploadResponse($this, 'protected-idempotent', $contents)->assertAccepted();
    expect(protectedUploadResponse($this, 'protected-idempotent', $contents)->json('data.attachment_id'))->toBe($created->json('data.attachment_id'));
    protectedUploadResponse($this, 'protected-idempotent', $contents, 'protected.pdf', null)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    protectedUploadResponse($this, 'protected-idempotent', $contents, 'protected.pdf', 'native')->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    protectedUploadResponse($this, 'protected-idempotent', protectedPdfContents([['text' => 'Changed bytes']]))->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $native = protectedUploadResponse($this, 'native-idempotent', 'Complete source text', 'notes.txt', null)->assertAccepted();
    protectedUploadResponse($this, 'native-idempotent', 'Complete source text', 'notes.txt', 'protected_text')->assertUnprocessable()->assertJsonPath('error.code', 'protected_text_requires_pdf');
    $nativePdf = protectedUploadResponse($this, 'native-pdf-idempotent', $contents, 'protected.pdf', null)->assertAccepted();
    protectedUploadResponse($this, 'native-pdf-idempotent', $contents, 'protected.pdf', 'protected_text')->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(ChatAttachment::query()->count())->toBe(3);
});

it('prepares protected attachments as a manifest without projecting content', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-prepare', protectedPdfContents([['text' => 'Hidden source text']]));
    $response = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-prepare-message', 'Summarize the protected file'))->assertOk();
    expect($response->json('data.prepared_input'))->toBe('Summarize the protected file');
    expect($response->json('data.message'))->toBe('Summarize the protected file');
    expect($response->json('data.manifest.0.mode'))->toBe('protected_text');
    expect($response->json('data.manifest.0.sha256'))->toBe(hash('sha256', protectedPdfContents([['text' => 'Hidden source text']])));
    expect($response->json('data.manifest.0.conversion.status'))->toBe('completed');
    $inputId = $response->json('data.input_id');
    $row = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
    expect($row->message)->toBe('')->and($row->prepared_input)->toBe('')->and($row->protected_payload)->not->toBeNull()->and((int) $row->protected_payload_version)->toBe(1);
    expect($row->protected_payload)->not->toContain('Summarize the protected file');
    expect($row->manifest)->not->toContain('Hidden source text');
    expect($response->json('data.manifest.0.original_name'))->toBe('protected.pdf');
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-prepare-message', 'Summarize the protected file'))->assertOk()->assertJsonPath('data.turn_id', $response->json('data.turn_id'))->assertJsonPath('data.message', 'Summarize the protected file');
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-prepare-message', 'Changed text'))->assertConflict();
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('rejects protected preparation while the protected flag is disabled', function (): void {
    $source = uploadProtectedChatAttachment($this);
    config(['chat_attachments.protected_text_enabled' => false]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-flag-message'))->assertStatus(426)->assertJsonPath('error.code', 'chat_attachments_unavailable');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('serves protected bytes only with the matching purpose and a live turn binding', function (): void {
    $contents = protectedPdfContents([['text' => 'Private snapshot text']]);
    $source = uploadProtectedChatAttachment($this, 'protected-content', $contents);
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-content-message'))->assertOk();
    $inputId = $prepared->json('data.input_id');
    $manifest = $prepared->json('data.manifest.0');
    $binding = protectedTurnBinding($this, $prepared->json('data.turn_id'));
    $base = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id];
    $content = ['input_id' => $inputId, 'attachment_id' => $manifest['attachment_id'], 'revision' => $manifest['revision'], 'sha256' => $manifest['sha256'], 'bytes' => $manifest['bytes']];
    $url = '/api/v1/internal/chat-attachments/resolve';
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => $content])->assertNotFound()->assertJsonPath('error.code', 'attachment_input_unavailable');
    acceptProtectedInput($inputId);
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => [...$content, 'purpose' => 'protected_text']])->assertUnprocessable();
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => [...$content, 'purpose' => 'protected_text', ...$binding, 'claim_token' => 'claim_wrong']])->assertNotFound()->assertJsonPath('error.code', 'attachment_input_unavailable');
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => [...$content, 'purpose' => 'protected_text', ...$binding, 'fence' => 99]])->assertNotFound();
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => [...$content, 'purpose' => 'protected_text', ...$binding, 'turn_id' => 'cmpl_other']])->assertNotFound();
    $read = $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => [...$content, 'purpose' => 'protected_text', ...$binding]])->assertOk();
    expect($read->json('data.data_base64'))->toBe(base64_encode($contents));
    expect($read->json('data.mode'))->toBe('protected_text');
    expect($read->json('data.original_name'))->toBe('protected.pdf');
    expect($read->headers->get('Cache-Control'))->toContain('no-store');
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => [...$content, 'purpose' => 'protected_text', ...$binding, 'sha256' => str_repeat('a', 64)]])->assertConflict()->assertJsonPath('error.code', 'attachment_checksum_mismatch');
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => [...$content, 'purpose' => 'native']])->assertUnprocessable();
    $this->deleteJson($this->base.'/'.$source->id)->assertAccepted();
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => [...$content, 'purpose' => 'protected_text', ...$binding]])->assertOk()->assertJsonPath('data.data_base64', base64_encode($contents));
    [$reader] = WikiFixtures::secondKey($this->workspace);
    $this->withToken('attachment-service')->postJson($url, [...$base, 'api_key_id' => $reader->id, 'content' => [...$content, 'purpose' => 'protected_text', ...$binding]])->assertNotFound();
});

it('fails closed for expired protected inputs and tampers', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-expiry');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-expiry-message'))->assertOk();
    $inputId = $prepared->json('data.input_id');
    $manifest = $prepared->json('data.manifest.0');
    $binding = protectedTurnBinding($this, $prepared->json('data.turn_id'));
    $content = ['input_id' => $inputId, 'attachment_id' => $manifest['attachment_id'], 'revision' => $manifest['revision'], 'sha256' => $manifest['sha256'], 'bytes' => $manifest['bytes'], 'purpose' => 'protected_text', ...$binding];
    $base = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id];
    $url = '/api/v1/internal/chat-attachments/resolve';
    acceptProtectedInput($inputId);
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now()->subDays(30)]);
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => $content])->assertNotFound()->assertJsonPath('error.code', 'attachment_input_unavailable');
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now(), 'protected_payload' => 'tampered']);
    try {
        app(MessagePreparation::class)->prepare(protectedResolveBody($this, [$source->id], 'protected-expiry-message'));
        $this->fail('A tampered protected payload was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_checksum_mismatch')->and($error->status)->toBe(503);
    }
});

it('rejects mixed native and protected turns because native cannot be anonymized', function (): void {
    $native = uploadChatAttachment($this, 'mixed-native', 'Native original text');
    $protected = uploadProtectedChatAttachment($this, 'mixed-protected', protectedPdfContents([['text' => 'Mixed hidden text']]));
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$native->id, $protected->id], 'mixed-message', 'Mixed message'))->assertUnprocessable()->assertJsonPath('error.code', 'attachment_anonymization_unsupported');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('rejects not ready and oversized protected selections at preparation', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-state-one');
    $source->update(['lifecycle' => 'uploaded']);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-state-message'))->assertConflict()->assertJsonPath('error.code', 'attachment_not_ready');
    $source->update(['lifecycle' => 'ready']);
    config(['chat_attachments.max_protected_bytes' => 16]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-state-message'))->assertUnprocessable()->assertJsonPath('error.code', 'attachment_protected_resource_limit');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('rejects a protected payload sealed for another row scope', function (): void {
    $one = uploadProtectedChatAttachment($this, 'protected-scope-one');
    $two = uploadProtectedChatAttachment($this, 'protected-scope-two');
    $first = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$one->id], 'protected-scope-message-one'))->assertOk();
    $second = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$two->id], 'protected-scope-message-two'))->assertOk();
    $firstPayload = DB::table('chat_message_inputs')->where('id', $first->json('data.input_id'))->value('protected_payload');
    DB::table('chat_message_inputs')->where('id', $second->json('data.input_id'))->update(['protected_payload' => $firstPayload]);
    try {
        app(MessagePreparation::class)->prepare(protectedResolveBody($this, [$two->id], 'protected-scope-message-two'));
        $this->fail('A cross-scope protected payload was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_checksum_mismatch')->and($error->status)->toBe(503);
    }
});

it('allows protected attachments on anonymized turns', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-anonymize');
    $body = [...protectedResolveBody($this, [$source->id], 'protected-anonymize-message'), 'anonymize' => true];
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk();
    expect($prepared->json('data.prepared_input'))->toBe('Read the protected file');
    expect($prepared->json('data.manifest.0.mode'))->toBe('protected_text');
});

it('reads legacy plaintext protected rows without a protected payload', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-legacy', protectedPdfContents([['text' => 'Legacy protected text']]));
    $message = 'Legacy plain message';
    $hash = hash('sha256', json_encode(['hash_version' => 2, 'anonymize' => true, 'message' => $message, 'attachment_ids' => [$source->id], 'dictionary' => []], JSON_THROW_ON_ERROR));
    $id = 'cmi_'.Str::ulid();
    DB::table('chat_message_inputs')->insert([
        'id' => $id,
        'project_id' => $this->project->id,
        'api_key_id' => $this->key->id,
        'actor_user_id' => null,
        'workspace_id' => $this->workspace->id,
        'chat_id' => $this->chat->id,
        'idempotency_key' => 'protected-legacy-message',
        'payload_hash' => $hash,
        'turn_id' => 'cmpl_'.Str::ulid(),
        'message' => $message,
        'prepared_input' => $message,
        'manifest' => json_encode([['attachment_id' => $source->id, 'original_name' => $source->original_name, 'mime_type' => $source->mime_type, 'revision' => $source->source_revision, 'sha256' => $source->original_sha256, 'bytes' => $source->byte_size, 'mode' => 'protected_text', 'conversion' => ['status' => 'not_required']]], JSON_THROW_ON_ERROR),
        'private_files' => json_encode([], JSON_THROW_ON_ERROR),
        'snapshot_plan' => json_encode([], JSON_THROW_ON_ERROR),
        'snapshot_state' => 'ready',
        'snapshot_fence' => 0,
        'snapshot_claim_token' => null,
        'snapshot_lease_expires_at' => null,
        'retention_days' => 14,
        'draft_retention_hours' => 24,
        'created_at' => now(),
        'updated_at' => now(),
    ]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-legacy-message', $message))->assertOk()->assertJsonPath('data.input_id', $id)->assertJsonPath('data.message', $message)->assertJsonPath('data.prepared_input', $message)->assertJsonPath('data.manifest.0.mode', 'protected_text')->assertJsonPath('data.manifest.0.original_name', 'protected.pdf');
});

it('requires anonymize for protected preparation and replay before any snapshot', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-no-anonymize');
    $body = protectedResolveBody($this, [$source->id], 'protected-no-anonymize-message');
    unset($body['anonymize']);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertUnprocessable()->assertJsonPath('error.code', 'attachment_anonymization_unsupported');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-no-anonymize-message'))->assertOk();
    $replay = protectedResolveBody($this, [$source->id], 'protected-no-anonymize-message');
    unset($replay['anonymize']);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $replay)->assertUnprocessable()->assertJsonPath('error.code', 'attachment_anonymization_unsupported');
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('seals every new anonymize intake and keeps non-anonymize plaintext unchanged', function (): void {
    $plain = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Plain intake', 'attachment_ids' => [], 'idempotency_key' => 'plain-intake'];
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $plain)->assertOk();
    $plainRow = DB::table('chat_message_inputs')->where('idempotency_key', 'plain-intake')->firstOrFail();
    expect($plainRow->message)->toBe('Plain intake')->and($plainRow->protected_payload)->toBeNull()->and($plainRow->protected_payload_version)->toBeNull();
    $sealed = [...$plain, 'message' => 'Sealed intake', 'idempotency_key' => 'sealed-intake', 'anonymize' => true];
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $sealed)->assertOk();
    $sealedRow = DB::table('chat_message_inputs')->where('idempotency_key', 'sealed-intake')->firstOrFail();
    expect($sealedRow->message)->toBe('')->and($sealedRow->prepared_input)->toBe('')->and($sealedRow->protected_payload)->not->toBeNull()->and((int) $sealedRow->protected_payload_version)->toBe(1);
    expect($sealedRow->protected_payload)->not->toContain('Sealed intake');
});

it('fails closed when a sealed row loses its envelope', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-missing-envelope');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-missing-envelope-message'))->assertOk();
    DB::table('chat_message_inputs')->where('id', $prepared->json('data.input_id'))->update(['protected_payload' => null]);
    try {
        app(MessagePreparation::class)->prepare(protectedResolveBody($this, [$source->id], 'protected-missing-envelope-message'));
        $this->fail('A sealed row without an envelope was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_checksum_mismatch')->and($error->status)->toBe(503);
    }
});

it('does not write the raw protected filename to intake metadata', function (): void {
    $contents = protectedPdfContents([['text' => 'Neutral name text']]);
    $source = protectedUploadResponse($this, 'protected-neutral', $contents, 'salary-secret-987.pdf')->assertAccepted()->json('data.attachment_id');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source], 'protected-neutral-message'))->assertOk();
    expect($prepared->json('data.manifest.0.original_name'))->toBe('protected.pdf');
    expect($prepared->json('data.prepared_input'))->not->toContain('salary-secret-987');
    $row = DB::table('chat_message_inputs')->where('id', $prepared->json('data.input_id'))->firstOrFail();
    expect($row->manifest)->not->toContain('salary-secret-987')->and($row->snapshot_plan)->not->toContain('salary-secret-987')->and($row->private_files)->not->toContain('salary-secret-987');
    $this->getJson($this->base.'/'.$source)->assertOk()->assertJsonPath('data.original_name', 'salary-secret-987.pdf');
});

it('rejects protected content reads for expired, previous and non-anonymize turns', function (): void {
    $contents = protectedPdfContents([['text' => 'Turn binding text']]);
    $source = uploadProtectedChatAttachment($this, 'protected-turn-binding', $contents);
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-turn-binding-message'))->assertOk();
    $binding = protectedTurnBinding($this, $prepared->json('data.turn_id'));
    acceptProtectedInput($prepared->json('data.input_id'));
    $manifest = $prepared->json('data.manifest.0');
    $base = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id];
    $content = ['input_id' => $prepared->json('data.input_id'), 'attachment_id' => $manifest['attachment_id'], 'revision' => $manifest['revision'], 'sha256' => $manifest['sha256'], 'bytes' => $manifest['bytes'], 'purpose' => 'protected_text', ...$binding];
    $url = '/api/v1/internal/chat-attachments/resolve';
    DB::table('execution_turn_journal')->where('turn_id', $binding['turn_id'])->update(['completion_payload' => json_encode(['anonymize' => false], JSON_THROW_ON_ERROR)]);
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => $content])->assertNotFound();
    DB::table('execution_turn_journal')->where('turn_id', $binding['turn_id'])->update(['completion_payload' => json_encode(['anonymize' => true], JSON_THROW_ON_ERROR), 'lease_expires_at' => now()->subMinute()]);
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => $content])->assertNotFound();
    DB::table('execution_turn_journal')->where('turn_id', $binding['turn_id'])->update(['lease_expires_at' => now()->addMinutes(2), 'status' => 'completed']);
    $this->withToken('attachment-service')->postJson($url, [...$base, 'content' => $content])->assertNotFound();
});

it('rejects protected preparation when the stored conversion status is stale native', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-stale-status');
    $source->update(['conversion_status' => 'not_required']);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-stale-message'))->assertConflict()->assertJsonPath('error.code', 'attachment_not_ready');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $source->update(['conversion_status' => 'completed']);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-stale-message'))->assertOk()->assertJsonPath('data.manifest.0.conversion.status', 'completed');
});

it('rejects protected retry and derived download while original remains available', function (): void {
    $contents = protectedPdfContents([['text' => 'Original only text']]);
    $source = uploadProtectedChatAttachment($this, 'protected-original-only', $contents);
    $this->getJson($this->base.'/'.$source->id)->assertOk()->assertJsonPath('data.conversion.status', 'completed')->assertJsonPath('data.conversion.retryable', false)->assertJsonPath('data.conversion.recoverable', false)->assertJsonPath('data.conversion.error_code', null)->assertJsonPath('data.derived', null);
    $this->withHeader('Idempotency-Key', 'retry-protected')->postJson($this->base.'/'.$source->id.'/retry')->assertConflict()->assertJsonPath('error.code', 'attachment_retry_not_permitted');
    expect(FileConversionJob::query()->count())->toBe(0)->and(AiUsageScope::query()->count())->toBe(0)->and($source->fresh()->metadata)->not->toHaveKey('retries');
    $this->get($this->base.'/'.$source->id.'/download?kind=original')->assertOk()->assertStreamedContent($contents);
    $this->getJson($this->base.'/'.$source->id.'/download?kind=derived')->assertConflict()->assertJsonPath('error.code', 'attachment_not_ready');
});

it('rejects protected replay while the flag is disabled without decrypting', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-replay-flag');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-replay-flag-message'))->assertOk();
    config(['chat_attachments.protected_text_enabled' => false]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-replay-flag-message'))->assertStatus(426)->assertJsonPath('error.code', 'chat_attachments_unavailable');
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
    config(['chat_attachments.protected_text_enabled' => true]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-replay-flag-message'))->assertOk()->assertJsonPath('data.turn_id', $prepared->json('data.turn_id'));
});

it('enforces captured draft retention at the exact boundary for protected replay', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-draft-boundary');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-draft-message'))->assertOk();
    $inputId = $prepared->json('data.input_id');
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '24 hours'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-draft-message'))->assertStatus(503)->assertJsonPath('error.code', 'attachment_input_preparation_pending');
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '23 hours 59 minutes 58 seconds'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-draft-message'))->assertOk()->assertJsonPath('data.turn_id', $prepared->json('data.turn_id'));
});

it('enforces captured accepted retention at the exact boundary for protected replay', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-accepted-boundary');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-accepted-message'))->assertOk();
    $inputId = $prepared->json('data.input_id');
    expect((int) DB::table('chat_message_inputs')->where('id', $inputId)->value('retention_days'))->toBe(14);
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '30 days'"), 'accepted_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '14 days'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-accepted-message'))->assertStatus(503)->assertJsonPath('error.code', 'attachment_input_preparation_pending');
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '13 days 23 hours 59 minutes 58 seconds'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-accepted-message'))->assertOk()->assertJsonPath('data.turn_id', $prepared->json('data.turn_id'));
});

it('enforces sealed anonymize replay expiry while unsealed native replay is unchanged', function (): void {
    $base = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id];
    $sealedBody = [...$base, 'message' => 'Sealed boundary', 'attachment_ids' => [], 'idempotency_key' => 'sealed-boundary-message', 'anonymize' => true];
    $sealed = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $sealedBody)->assertOk();
    $sealedId = $sealed->json('data.input_id');
    DB::table('chat_message_inputs')->where('id', $sealedId)->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '24 hours'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $sealedBody)->assertStatus(503)->assertJsonPath('error.code', 'attachment_input_preparation_pending');
    DB::table('chat_message_inputs')->where('id', $sealedId)->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '23 hours 59 minutes 58 seconds'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $sealedBody)->assertOk()->assertJsonPath('data.turn_id', $sealed->json('data.turn_id'));
    $nativeBody = [...$base, 'message' => 'Native boundary', 'attachment_ids' => [], 'idempotency_key' => 'native-boundary-message'];
    $native = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $nativeBody)->assertOk();
    DB::table('chat_message_inputs')->where('id', $native->json('data.input_id'))->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '30 days'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $nativeBody)->assertOk()->assertJsonPath('data.turn_id', $native->json('data.turn_id'));
});

it('fails closed when sealed replay retention policy is uncertain', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-uncertain');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-uncertain-message'))->assertOk();
    DB::table('chat_message_inputs')->where('id', $prepared->json('data.input_id'))->update(['manifest' => '{"tampered":true}']);
    try {
        app(MessagePreparation::class)->prepare(protectedResolveBody($this, [$source->id], 'protected-uncertain-message'));
        $this->fail('A malformed manifest was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_checksum_mismatch')->and($error->status)->toBe(503);
    }
});

it('enforces captured draft and accepted retention for legacy plaintext anonymize inputs', function (): void {
    $message = 'Legacy plain anonymize text';
    $inputId = insertLegacyPlaintextInput($this, 'legacy-plain-anonymize-message', $message, true);
    $body = protectedResolveBody($this, [], 'legacy-plain-anonymize-message', $message);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk()->assertJsonPath('data.input_id', $inputId);
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '24 hours'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertStatus(503)->assertJsonPath('error.code', 'attachment_input_preparation_pending');
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '23 hours 59 minutes 58 seconds'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk()->assertJsonPath('data.input_id', $inputId);
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '14 days'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertStatus(503)->assertJsonPath('error.code', 'attachment_input_preparation_pending');
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '13 days 23 hours 59 minutes 58 seconds'")]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk()->assertJsonPath('data.input_id', $inputId);
});

it('preserves unprotected legacy plaintext replay beyond retention', function (): void {
    $message = 'Legacy plain unprotected text';
    $inputId = insertLegacyPlaintextInput($this, 'legacy-plain-unprotected-message', $message, false);
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['created_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '30 days'")]);
    $body = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => $message, 'attachment_ids' => [], 'idempotency_key' => 'legacy-plain-unprotected-message'];
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk()->assertJsonPath('data.input_id', $inputId)->assertJsonPath('data.message', $message);
});

it('checks retention in result before decrypting sealed payloads', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-result-order');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-result-message'))->assertOk();
    $inputId = $prepared->json('data.input_id');
    $service = app(MessagePreparation::class);
    $method = new ReflectionMethod(MessagePreparation::class, 'result');
    $method->setAccessible(true);
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => DB::scalar("SELECT clock_timestamp() - INTERVAL '14 days'"), 'protected_payload' => 'tampered']);
    $expired = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
    try {
        $method->invoke($service, $expired, $expired->payload_hash, false, false, null, true);
        $this->fail('An expired sealed row was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_input_preparation_pending')->and($error->status)->toBe(503);
    }
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now()]);
    $tampered = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
    try {
        $method->invoke($service, $tampered, $tampered->payload_hash, false, false, null, true);
        $this->fail('A tampered sealed row was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_checksum_mismatch')->and($error->status)->toBe(503);
    }
});

it('reads database time once near release for protected results', function (): void {
    $source = uploadProtectedChatAttachment($this, 'protected-once-time');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', protectedResolveBody($this, [$source->id], 'protected-once-message'))->assertOk();
    $row = DB::table('chat_message_inputs')->where('id', $prepared->json('data.input_id'))->firstOrFail();
    $service = app(MessagePreparation::class);
    $method = new ReflectionMethod(MessagePreparation::class, 'result');
    $method->setAccessible(true);
    $clockReads = 0;
    DB::listen(function ($query) use (&$clockReads): void {
        if (str_contains(strtolower($query->sql), 'clock_timestamp')) {
            $clockReads++;
        }
    });
    $method->invoke($service, $row, $row->payload_hash, false, false, null, true);
    expect($clockReads)->toBe(1);
});
