<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

function resolveAttachmentBody($test, array $ids, string $key = 'message-one', string $message = 'Read the attachment'): array
{
    return ['user_id' => $test->chat->user_id, 'workspace_id' => $test->workspace->id, 'chat_id' => $test->chat->id, 'message' => $message, 'attachment_ids' => $ids, 'idempotency_key' => $key];
}

function acceptMessageInput(string $inputId): void
{
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now(), 'updated_at' => now()]);
}

it('prepares native original references without text and rejects changed replay or order', function (): void {
    $first = uploadChatAttachment($this, 'upload-one', 'First original');
    $second = uploadChatAttachment($this, 'upload-two', 'Second original');
    $body = resolveAttachmentBody($this, [$first->id, $second->id]);
    $url = '/api/v1/internal/chat-attachments/resolve';
    $prepared = $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.accepted', false);
    expect($prepared->json('data.prepared_input'))->toBe('Read the attachment');
    expect($prepared->json('data.manifest.0.mode'))->toBe('native')->and($prepared->json('data.manifest.0.mime_type'))->toBe('text/plain');
    expect($prepared->json('data.manifest.0.sha256'))->toBe(hash('sha256', 'First original'))->and($prepared->json('data.manifest.0.bytes'))->toBe(strlen('First original'));
    $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.turn_id', $prepared->json('data.turn_id'));
    $this->withToken('attachment-service')->postJson($url, [...$body, 'message' => 'changed'])->assertConflict();
    $this->withToken('attachment-service')->postJson($url, [...$body, 'attachment_ids' => [$second->id, $first->id]])->assertConflict();
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('keeps legacy converted input replay unchanged without a paid resubmission', function (): void {
    $source = legacyChatAttachment($this);
    convertChatAttachment($source);
    $body = resolveAttachmentBody($this, [$source->id]);
    $url = '/api/v1/internal/chat-attachments/resolve';
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk();
    expect($first->json('data.prepared_input'))->toContain('Complete source text', $source->id);
    expect($first->json('data.manifest.0'))->not->toHaveKey('mode');
    $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'));
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('blocks pending failed foreign and oversized native input before accepting a message', function (): void {
    $legacy = legacyChatAttachment($this);
    $body = resolveAttachmentBody($this, [$legacy->id]);
    $url = '/api/v1/internal/chat-attachments/resolve';
    $this->withToken('attachment-service')->postJson($url, $body)->assertConflict()->assertJsonPath('error.code', 'attachment_not_ready');
    $legacy->update(['conversion_status' => 'failed']);
    $this->withToken('attachment-service')->postJson($url, $body)->assertConflict()->assertJsonPath('error.code', 'attachment_failed');
    $legacy->update(['conversion_status' => 'queued']);
    convertChatAttachment($legacy);
    $native = uploadChatAttachment($this, 'native-limit');
    config(['chat_attachments.max_original_bytes' => 2]);
    $this->withToken('attachment-service')->postJson($url, resolveAttachmentBody($this, [$native->id], 'native-limit-message'))->assertUnprocessable()->assertJsonPath('error.code', 'attachment_original_resource_limit');
    config(['chat_attachments.max_original_bytes' => 20_971_520, 'chat_attachments.max_context_bytes' => 2]);
    $this->withToken('attachment-service')->postJson($url, resolveAttachmentBody($this, [$legacy->id], 'legacy-limit-message'))->assertUnprocessable();
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $this->withToken('wrong')->postJson($url, resolveAttachmentBody($this, [$native->id], 'wrong-token'))->assertForbidden();
});

it('prepares idempotent text while attachments are disabled and keeps files disabled', function (): void {
    $source = uploadChatAttachment($this);
    config(['chat_attachments.enabled' => false]);
    $body = ['user_id' => $this->chat->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Text only', 'attachment_ids' => [], 'idempotency_key' => 'text-message'];
    $url = '/api/v1/internal/chat-attachments/resolve';
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk();
    $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'))->assertJsonPath('data.prepared_input', 'Text only');
    $this->withToken('attachment-service')->postJson($url, [...$body, 'message' => 'Changed'])->assertConflict();
    $this->withToken('attachment-service')->postJson($url, [...$body, 'attachment_ids' => [$source->id]])->assertStatus(426);
    $this->withToken('wrong')->postJson($url, $body)->assertForbidden();
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('never persists input after an image projection regex failure', function (): void {
    $source = legacyChatAttachment($this, 'projection', '![alt](data:image/png;base64,AA==)');
    convertChatAttachment($source);
    $limit = ini_get('pcre.backtrack_limit');
    try {
        ini_set('pcre.backtrack_limit', '1');
        (new ReflectionMethod(MessagePreparation::class, 'projectText'))->invoke(app(MessagePreparation::class), '![alt](data:image/png;base64,AA==)');
        test()->fail('Projection failure was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_projection_failed')->and($error->status)->toBe(503);
    } finally {
        ini_set('pcre.backtrack_limit', $limit);
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0)->and($source->fresh()->lifecycle)->toBe('ready');
});

it('serves private accepted original bytes after local withdrawal and rejects stale or forged references', function (): void {
    $source = uploadChatAttachment($this, 'content-upload', 'Exact original bytes');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', resolveAttachmentBody($this, [$source->id], 'content-message'))->assertOk();
    $input = $prepared->json('data.input_id');
    $manifest = $prepared->json('data.manifest.0');
    $content = ['user_id' => $this->chat->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'content' => ['input_id' => $input, 'attachment_id' => $source->id, 'revision' => $manifest['revision'], 'sha256' => $manifest['sha256'], 'bytes' => $manifest['bytes']]];
    $url = '/api/v1/internal/chat-attachments/resolve';
    $this->withToken('attachment-service')->postJson($url, $content)->assertNotFound()->assertJsonPath('error.code', 'attachment_input_unavailable');
    acceptMessageInput($input);
    $this->withToken('attachment-service')->postJson($url, $content)->assertOk()->assertJsonPath('data.sha256', hash('sha256', 'Exact original bytes'))->assertJsonPath('data.data_base64', base64_encode('Exact original bytes'));
    $this->deleteJson($this->base.'/'.$source->id)->assertAccepted();
    Storage::disk('attachment-test')->assertMissing($source->storage_key);
    $this->withToken('attachment-service')->postJson($url, resolveAttachmentBody($this, [$source->id], 'withdrawn-before-prepare'))->assertNotFound();
    $this->withToken('attachment-service')->postJson($url, $content)->assertOk()->assertJsonPath('data.data_base64', base64_encode('Exact original bytes'));
    $this->withToken('attachment-service')->postJson($url, [...$content, 'content' => [...$content['content'], 'sha256' => str_repeat('a', 64)]])->assertConflict()->assertJsonPath('error.code', 'attachment_checksum_mismatch');
    $other = Workspace::factory()->create();
    $this->withToken('attachment-service')->postJson($url, ['user_id' => $other->user_id, 'workspace_id' => $other->id, 'chat_id' => $this->chat->id, 'content' => $content['content']])->assertNotFound();
    $this->withToken('attachment-service')->postJson($url, [...$content, 'user_id' => User::factory()->create()->id])->assertNotFound();
});

it('fails closed for expired input references and tampered accepted snapshots', function (): void {
    $source = uploadChatAttachment($this, 'tamper-upload', 'Snapshot bytes');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', resolveAttachmentBody($this, [$source->id], 'tamper-message'))->assertOk();
    $input = $prepared->json('data.input_id');
    $manifest = $prepared->json('data.manifest.0');
    $content = ['user_id' => $this->chat->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'content' => ['input_id' => $input, 'attachment_id' => $source->id, 'revision' => $manifest['revision'], 'sha256' => $manifest['sha256'], 'bytes' => $manifest['bytes']]];
    acceptMessageInput($input);
    $private = json_decode((string) DB::table('chat_message_inputs')->where('id', $input)->value('private_files'), true, 64, JSON_THROW_ON_ERROR);
    Storage::disk('attachment-test')->put($private[0]['storage_key'], 'tampered');
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $content)->assertStatus(503)->assertJsonPath('error.code', 'original_checksum_mismatch');
    Storage::disk('attachment-test')->put($private[0]['storage_key'], 'Snapshot bytes');
    DB::table('chat_message_inputs')->where('id', $input)->update(['accepted_at' => now()->subDays(30)]);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $content)->assertNotFound();
});

it('rejects invalid native selections and expired legacy derivatives before storing input', function (): void {
    $first = uploadChatAttachment($this, 'invalid-one', 'First');
    $second = uploadChatAttachment($this, 'invalid-two', 'Second');
    $url = '/api/v1/internal/chat-attachments/resolve';
    $this->withToken('attachment-service')->postJson($url, resolveAttachmentBody($this, [$first->id, $first->id], 'duplicate-ids'))->assertUnprocessable();
    config(['chat_attachments.max_total_original_bytes' => 5]);
    $this->withToken('attachment-service')->postJson($url, resolveAttachmentBody($this, [$first->id, $second->id], 'total-limit'))->assertUnprocessable()->assertJsonPath('error.code', 'attachment_original_resource_limit');
    config(['chat_attachments.max_total_original_bytes' => 25165824]);
    $first->update(['lifecycle' => 'uploaded']);
    $this->withToken('attachment-service')->postJson($url, resolveAttachmentBody($this, [$first->id], 'not-ready'))->assertConflict()->assertJsonPath('error.code', 'attachment_not_ready');
    $first->update(['lifecycle' => 'ready']);
    $legacy = legacyChatAttachment($this, 'derivative-missing');
    $legacy->update(['lifecycle' => 'ready', 'conversion_status' => 'completed']);
    $this->withToken('attachment-service')->postJson($url, resolveAttachmentBody($this, [$legacy->id], 'derivative-missing'))->assertUnprocessable()->assertJsonPath('error.code', 'attachment_derivative_resource_limit');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('fails closed when the private snapshot row or original object is missing', function (): void {
    $source = uploadChatAttachment($this, 'missing-private', 'Private bytes');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', resolveAttachmentBody($this, [$source->id], 'missing-private'))->assertOk();
    $input = $prepared->json('data.input_id');
    $manifest = $prepared->json('data.manifest.0');
    acceptMessageInput($input);
    $content = ['user_id' => $this->chat->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'content' => ['input_id' => $input, 'attachment_id' => $source->id, 'revision' => $manifest['revision'], 'sha256' => $manifest['sha256'], 'bytes' => $manifest['bytes']]];
    $url = '/api/v1/internal/chat-attachments/resolve';
    DB::table('chat_message_inputs')->where('id', $input)->update(['private_files' => '[]']);
    $this->withToken('attachment-service')->postJson($url, $content)->assertNotFound();
    $private = [['attachment_id' => $source->id, 'original_name' => $source->original_name, 'mime_type' => 'text/plain', 'sha256' => $manifest['sha256'], 'bytes' => $manifest['bytes'], 'storage_disk' => 'attachment-test', 'storage_key' => 'chat-message-inputs/missing', 'storage_version_id' => null]];
    DB::table('chat_message_inputs')->where('id', $input)->update(['private_files' => json_encode($private, JSON_THROW_ON_ERROR)]);
    $this->withToken('attachment-service')->postJson($url, $content)->assertNotFound();
    config(['chat_attachments.max_original_bytes' => 2]);
    $this->withToken('attachment-service')->postJson($url, $content)->assertUnprocessable()->assertJsonPath('error.code', 'attachment_original_resource_limit');
});

it('binds strict model policy to prepared and accepted message idempotency', function (): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = resolveAttachmentBody($this, [], 'model-policy');
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.strict_model', false);
    $inputId = $first->json('data.input_id');
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->value('payload_hash'))->toBe(hash('sha256', json_encode([$body['message'], []], JSON_THROW_ON_ERROR)));
    $this->withToken('attachment-service')->postJson($url, [...$body, 'strict_model' => false])->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'));
    $this->withToken('attachment-service')->postJson($url, [...$body, 'strict_model' => true])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    acceptMessageInput($inputId);
    $this->withToken('attachment-service')->postJson($url, [...$body, 'strict_model' => true])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');

    $strict = [...$body, 'idempotency_key' => 'strict-policy', 'strict_model' => true];
    $strictFirst = $this->withToken('attachment-service')->postJson($url, $strict)->assertOk()->assertJsonPath('data.strict_model', true);
    acceptMessageInput($strictFirst->json('data.input_id'));
    $this->withToken('attachment-service')->postJson($url, $strict)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.turn_id', $strictFirst->json('data.turn_id'))->assertJsonPath('data.strict_model', true);
    $this->withToken('attachment-service')->postJson($url, [...$strict, 'strict_model' => false])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $this->withToken('attachment-service')->postJson($url, [...$strict, 'strict_model' => 'invalid'])->assertUnprocessable();
    expect(DB::table('chat_message_inputs')->count())->toBe(2);
});

it('binds native task execution to prepared and accepted message idempotency', function (bool $strict): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = [...resolveAttachmentBody($this, [], 'execution-policy'), 'strict_model' => $strict];
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.native_tasks', false);
    $inputId = $first->json('data.input_id');
    $legacyPayload = [$body['message'], []];
    if ($strict) {
        $legacyPayload[] = ['strict_model' => true];
    }
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->value('payload_hash'))->toBe(hash('sha256', json_encode($legacyPayload, JSON_THROW_ON_ERROR)));
    $this->withToken('attachment-service')->postJson($url, [...$body, 'native_tasks' => false])->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'));
    $this->withToken('attachment-service')->postJson($url, [...$body, 'native_tasks' => true])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    acceptMessageInput($inputId);
    $this->withToken('attachment-service')->postJson($url, [...$body, 'native_tasks' => true])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $native = [...$body, 'idempotency_key' => 'native-policy', 'native_tasks' => true];
    $nativeFirst = $this->withToken('attachment-service')->postJson($url, $native)->assertOk()->assertJsonPath('data.native_tasks', true)->assertJsonPath('data.strict_model', $strict);
    acceptMessageInput($nativeFirst->json('data.input_id'));
    $this->withToken('attachment-service')->postJson($url, $native)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.turn_id', $nativeFirst->json('data.turn_id'))->assertJsonPath('data.native_tasks', true);
    $this->withToken('attachment-service')->postJson($url, [...$native, 'native_tasks' => false])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $this->withToken('attachment-service')->postJson($url, [...$native, 'native_tasks' => 'invalid'])->assertUnprocessable();
    expect(DB::table('chat_message_inputs')->count())->toBe(2);
})->with([false, true]);
