<?php

declare(strict_types=1);

use App\Models\ChatAttachment;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Auth\ApiKeyService;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\Wiki\WikiException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Tests\Support\WikiFixtures;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

function resolveAttachmentBody($test, array $ids, string $key = 'message-one', string $message = 'Read the attachment', ?string $apiKeyId = null): array
{
    return ['project_id' => $test->project->id, 'api_key_id' => $apiKeyId ?? $test->key->id, 'workspace_id' => $test->workspace->id, 'chat_id' => $test->chat->id, 'message' => $message, 'attachment_ids' => $ids, 'idempotency_key' => $key];
}

function acceptedAttachmentContentBody($test, string $inputId, array $manifest, ?string $apiKeyId = null): array
{
    return [
        'project_id' => $test->project->id,
        'api_key_id' => $apiKeyId ?? $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'content' => [
            'input_id' => $inputId,
            'attachment_id' => $manifest['attachment_id'],
            'revision' => $manifest['revision'],
            'sha256' => $manifest['sha256'],
            'bytes' => $manifest['bytes'],
        ],
    ];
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

it('prepares complete immutable converted input and rejects changed idempotent replay', function (): void {
    $source = legacyChatAttachment($this);
    convertChatAttachment($source);
    $body = resolveAttachmentBody($this, [$source->id], 'message-one');
    $url = '/api/v1/internal/chat-attachments/resolve';
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.accepted', false);
    expect($first->json('data.prepared_input'))->toContain('Complete source text', $source->id);
    $this->postJson($url, $body)->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'));
    $this->postJson($url, [...$body, 'message' => 'changed'])->assertConflict();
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

it('blocks failed pending and oversized converted attachments before accepting a message', function (): void {
    $source = legacyChatAttachment($this);
    $body = resolveAttachmentBody($this, [$source->id], 'legacy-state');
    $url = '/api/v1/internal/chat-attachments/resolve';
    $this->withToken('attachment-service')->postJson($url, $body)->assertConflict()->assertJsonPath('error.code', 'attachment_not_ready');
    $source->update(['conversion_status' => 'failed']);
    $this->postJson($url, $body)->assertConflict()->assertJsonPath('error.code', 'attachment_failed');
    $source->update(['conversion_status' => 'queued']);
    convertChatAttachment($source);
    config(['chat_attachments.max_context_bytes' => 2]);
    $this->postJson($url, $body)->assertUnprocessable();
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $this->withToken('wrong')->postJson($url, $body)->assertForbidden();
});

it('blocks pending failed and oversized native inputs before accepting a message', function (): void {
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
    $body = resolveAttachmentBody($this, [], 'text-message', 'Text only');
    $url = '/api/v1/internal/chat-attachments/resolve';
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk();

    foreach ([
        [...$body, 'attachment_ids' => 'not-an-array'],
        [...$body, 'attachment_ids' => [$source->id, $source->id]],
    ] as $invalidBody) {
        try {
            app(MessagePreparation::class)->prepare($invalidBody);
            test()->fail('Invalid attachment IDs were accepted during replay');
        } catch (WikiException $exception) {
            expect($exception->errorCode)->toBe('invalid_attachment_ids')->and($exception->status)->toBe(422);
        }
    }

    config(['chat_attachments.enabled' => false]);
    $this->postJson($url, $body)->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'))->assertJsonPath('data.prepared_input', 'Text only');
    $this->postJson($url, [...$body, 'message' => 'Changed'])->assertConflict();
    $this->postJson($url, [...$body, 'attachment_ids' => [$source->id]])->assertStatus(426);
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

it('returns original project and key on idempotent replay with another valid key', function (): void {
    $source = legacyChatAttachment($this);
    convertChatAttachment($source);
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = resolveAttachmentBody($this, [$source->id], 'payer-replay');
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk();
    [$second] = WikiFixtures::secondKey($this->workspace);
    $replay = $this->withToken('attachment-service')->postJson($url, [...$body, 'api_key_id' => $second->id])->assertOk();

    expect($replay->json('data.project_id'))->toBe($first->json('data.project_id'))
        ->and($replay->json('data.api_key_id'))->toBe($this->key->id)
        ->and($replay->json('data.input_id'))->toBe($first->json('data.input_id'));
});

it('rejects missing service tokens public keys and mismatched parent provenance', function (): void {
    $source = legacyChatAttachment($this);
    convertChatAttachment($source);
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = resolveAttachmentBody($this, [$source->id], 'negative-provenance');

    $this->flushHeaders();
    $this->postJson($url, $body)->assertForbidden();
    $this->withToken($this->token)->postJson($url, $body)->assertForbidden();
    config(['chat_attachments.service_token' => $this->token]);
    $this->withToken($this->token)->postJson($url, $body)->assertForbidden();
    config(['chat_attachments.service_token' => 'attachment-service']);
    $this->withToken('attachment-service')->postJson($url, array_diff_key($body, ['project_id' => true]))->assertUnprocessable();

    $foreign = WikiFixtures::tenant();
    $this->withToken('attachment-service')->postJson($url, [...$body, 'project_id' => $foreign['project']->id, 'api_key_id' => $foreign['key']->id])->assertNotFound();
    $this->withToken('attachment-service')->postJson($url, [...$body, 'workspace_id' => $foreign['workspace']->id])->assertNotFound();
});

it('serves private accepted original bytes after local withdrawal and rejects stale or forged references', function (): void {
    $source = uploadChatAttachment($this, 'content-upload', 'Exact original bytes');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', resolveAttachmentBody($this, [$source->id], 'content-message'))->assertOk();
    $input = $prepared->json('data.input_id');
    $manifest = $prepared->json('data.manifest.0');
    $content = acceptedAttachmentContentBody($this, $input, $manifest);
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
    $this->withToken('attachment-service')->postJson($url, [...$content, 'workspace_id' => $other->id])->assertNotFound();
    $this->withToken('attachment-service')->postJson($url, [...$content, 'user_id' => User::factory()->create()->id])->assertUnprocessable();
});

it('fails closed for expired input references and tampered accepted snapshots', function (): void {
    $source = uploadChatAttachment($this, 'tamper-upload', 'Snapshot bytes');
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', resolveAttachmentBody($this, [$source->id], 'tamper-message'))->assertOk();
    $input = $prepared->json('data.input_id');
    $manifest = $prepared->json('data.manifest.0');
    $content = acceptedAttachmentContentBody($this, $input, $manifest);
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
    $content = acceptedAttachmentContentBody($this, $input, $manifest);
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

it('binds exact per-turn model to prepared and accepted message idempotency', function (): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = resolveAttachmentBody($this, [], 'model-omitted');
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.model', null);
    $inputId = $first->json('data.input_id');
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->value('payload_hash'))->toBe(hash('sha256', json_encode([$body['message'], []], JSON_THROW_ON_ERROR)));
    $this->withToken('attachment-service')->postJson($url, [...$body, 'model' => 'vendor/default'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');

    $explicit = [...resolveAttachmentBody($this, [], 'model-explicit'), 'model' => 'vendor/default'];
    $explicitFirst = $this->withToken('attachment-service')->postJson($url, $explicit)->assertOk()->assertJsonPath('data.model', 'vendor/default');
    $explicitInputId = $explicitFirst->json('data.input_id');
    $hash = hash('sha256', json_encode([$explicit['message'], [], ['model' => 'vendor/default']], JSON_THROW_ON_ERROR));
    expect(DB::table('chat_message_inputs')->where('id', $explicitInputId)->value('payload_hash'))->toBe($hash);
    expect(DB::table('chat_message_inputs')->where('id', $explicitInputId)->value('prepared_input'))->toBe($explicit['message']);
    $this->withToken('attachment-service')->postJson($url, $explicit)->assertOk()->assertJsonPath('data.turn_id', $explicitFirst->json('data.turn_id'));
    $this->withToken('attachment-service')->postJson($url, [...$body, 'idempotency_key' => 'model-explicit'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $this->withToken('attachment-service')->postJson($url, [...$explicit, 'model' => 'Vendor/Default'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $this->withToken('attachment-service')->postJson($url, [...$explicit, 'model' => null])->assertUnprocessable();
    $this->withToken('attachment-service')->postJson($url, [...$explicit, 'model' => 7])->assertUnprocessable();
    $this->withToken('attachment-service')->postJson($url, [...$explicit, 'model' => ' vendor/default '])->assertUnprocessable();

    acceptMessageInput($explicitInputId);
    [$readerKey] = WikiFixtures::secondKey($this->workspace);
    $replay = $this->withToken('attachment-service')->postJson($url, [...resolveAttachmentBody($this, [], 'model-explicit', $explicit['message'], $readerKey->id), 'model' => 'vendor/default'])->assertOk();
    expect($replay->json('data.accepted'))->toBeTrue()
        ->and($replay->json('data.model'))->toBe('vendor/default')
        ->and($replay->json('data.turn_id'))->toBe($explicitFirst->json('data.turn_id'))
        ->and($replay->json('data.api_key_id'))->toBe($this->key->id)
        ->and(DB::table('chat_message_inputs')->where('id', $explicitInputId)->value('payload_hash'))->toBe($hash)
        ->and(DB::table('chat_message_inputs')->count())->toBe(2);
});

it('trims prepared message text without coercing the exact model', function (): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = [...resolveAttachmentBody($this, [], 'padded-message', '  Read the attachment  '), 'model' => 'vendor/default'];

    $prepared = $this->withToken('attachment-service')->postJson($url, $body)->assertOk();
    expect($prepared->json('data.model'))->toBe('vendor/default')
        ->and($prepared->json('data.prepared_input'))->toBe('Read the attachment')
        ->and(DB::table('chat_message_inputs')->where('id', $prepared->json('data.input_id'))->value('payload_hash'))
        ->toBe(hash('sha256', json_encode(['Read the attachment', [], ['model' => 'vendor/default']], JSON_THROW_ON_ERROR)));
});

it('rejects invalid model shapes inside message preparation', function (mixed $model): void {
    $body = resolveAttachmentBody($this, [], 'service-model');

    try {
        app(MessagePreparation::class)->prepare([...$body, 'model' => $model]);
        $this->fail('invalid model was accepted');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe('invalid_model')->and($exception->status)->toBe(422);
    }
})->with([
    'null' => null,
    'empty' => '',
    'padded' => ' vendor/default ',
    'number' => 7,
    'array' => [['vendor/default']],
]);

it('replays accepted input from another active project key after its key creator is removed', function (): void {
    $creator = User::factory()->create();
    [$originKey, $originToken] = app(ApiKeyService::class)->createForProject($this->project, $creator, 'Creator key', null, 'never');
    $upload = $this->withToken($originToken)->withHeader('Idempotency-Key', 'creator-source')->post($this->base, ['file' => UploadedFile::fake()->createWithContent('creator.txt', 'Creator-owned key bytes')])->assertAccepted();
    $source = ChatAttachment::query()->findOrFail($upload->json('data.attachment_id'));
    [$readerKey] = WikiFixtures::secondKey($this->workspace);
    $body = resolveAttachmentBody($this, [$source->id], 'creator-input', 'Use creator source', $originKey->id);
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk();
    $manifest = $prepared->json('data.manifest.0');
    acceptMessageInput($prepared->json('data.input_id'));
    $creator->delete();

    $replay = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', [...$body, 'api_key_id' => $readerKey->id])->assertOk();
    expect($replay->json('data.api_key_id'))->toBe($originKey->id)
        ->and(DB::table('chat_message_inputs')->where('id', $prepared->json('data.input_id'))->value('api_key_id'))->toBe($originKey->id);
    $content = acceptedAttachmentContentBody($this, $prepared->json('data.input_id'), $manifest, $readerKey->id);
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $content)->assertOk()->assertJsonPath('data.data_base64', base64_encode('Creator-owned key bytes'));
    app(ApiKeyService::class)->revoke($readerKey->fresh());
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $content)->assertForbidden();
});

it('pins optional reasoning effort to plain and protected preparation and accepted replay', function (bool $anonymize): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $message = 'Read';
    $base = [...resolveAttachmentBody($this, [], 'reasoning-omitted', $message), 'model' => 'vendor/default', 'anonymize' => $anonymize];
    $old = $this->withToken('attachment-service')->postJson($url, $base)->assertOk()->assertJsonPath('data.reasoning_effort', null);
    $legacy = $anonymize
        ? ['hash_version' => 2, 'anonymize' => true, 'message' => $message, 'attachment_ids' => [], 'dictionary' => [], 'model' => 'vendor/default']
        : [$message, [], ['model' => 'vendor/default']];
    expect(DB::table('chat_message_inputs')->where('id', $old->json('data.input_id'))->value('payload_hash'))->toBe(hash('sha256', json_encode($legacy, JSON_THROW_ON_ERROR)));
    $this->postJson($url, [...$base, 'reasoning_effort' => 'default'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');

    $explicitBase = [...$base, 'idempotency_key' => 'reasoning-explicit'];
    $explicit = [...$explicitBase, 'reasoning_effort' => 'high'];
    $first = $this->postJson($url, $explicit)->assertOk()->assertJsonPath('data.reasoning_effort', 'high');
    $inputId = $first->json('data.input_id');
    $pinned = $anonymize ? [...$legacy, 'reasoning_effort' => 'high'] : [...$legacy, ['reasoning_effort' => 'high']];
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->value('payload_hash'))->toBe(hash('sha256', json_encode($pinned, JSON_THROW_ON_ERROR)));
    $this->postJson($url, $explicit)->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'))->assertJsonPath('data.reasoning_effort', 'high');
    $this->postJson($url, $explicitBase)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $this->postJson($url, [...$explicit, 'reasoning_effort' => 'low'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    acceptMessageInput($inputId);
    $this->postJson($url, $explicit)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.turn_id', $first->json('data.turn_id'))->assertJsonPath('data.reasoning_effort', 'high');
    $this->postJson($url, $explicitBase)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $this->postJson($url, [...$explicit, 'reasoning_effort' => 'none'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(DB::table('chat_message_inputs')->count())->toBe(2);
})->with([false, true]);

it('rejects invalid reasoning efforts before preparing a message', function (mixed $effort): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = [...resolveAttachmentBody($this, [], 'invalid-effort'), 'model' => 'vendor/default', 'reasoning_effort' => $effort];
    $this->withToken('attachment-service')->postJson($url, $body)->assertUnprocessable();
    try {
        app(MessagePreparation::class)->prepare($body);
        $this->fail('invalid effort was accepted');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe('invalid_reasoning_effort');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
})->with([null, '', 'off', 'HIGH', ' high ', 1, true, [['high']]]);

it('requires a model for explicit reasoning and rejects the field on all content endpoints', function (): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = [...resolveAttachmentBody($this, [], 'no-model'), 'reasoning_effort' => 'default'];
    $this->withToken('attachment-service')->postJson($url, $body)->assertUnprocessable();
    try {
        app(MessagePreparation::class)->prepare($body);
        $this->fail('effort without a model was accepted');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe('invalid_reasoning_effort');
    }
    $content = ['input_id' => 'input', 'attachment_id' => 'attachment', 'revision' => 1, 'sha256' => str_repeat('a', 64), 'bytes' => 10];
    $contentBody = array_intersect_key($body, array_flip(['project_id', 'api_key_id', 'workspace_id', 'chat_id']));
    foreach (['high', null] as $value) {
        $this->postJson($url, [...$contentBody, 'content' => $content, 'reasoning_effort' => $value])
            ->assertUnprocessable()->assertJsonValidationErrors('reasoning_effort', 'error.details');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('prepares every explicit reasoning policy without treating default as omission', function (string $effort): void {
    $body = [...resolveAttachmentBody($this, [], 'explicit-level'), 'model' => 'vendor/default', 'reasoning_effort' => $effort];
    $response = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)
        ->assertOk()->assertJsonPath('data.reasoning_effort', $effort);
    expect(DB::table('chat_message_inputs')->where('id', $response->json('data.input_id'))->value('payload_hash'))->toBe(hash('sha256', json_encode([$body['message'], [], ['model' => $body['model']], ['reasoning_effort' => $effort]], JSON_THROW_ON_ERROR)));
})->with(['default', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max']);

it('probes accepted reasoning replay without creating or changing any preparation', function (bool $anonymize): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = [...resolveAttachmentBody($this, [], 'reasoning-probe'), 'model' => 'vendor/default', 'reasoning_effort' => 'high', 'anonymize' => $anonymize];
    $probe = [...$body, 'replay_only' => true];
    $this->withToken('attachment-service')->postJson($url, $probe)->assertNotFound()->assertJsonPath('error.code', 'reasoning_replay_not_accepted');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);

    $prepared = $this->postJson($url, $body)->assertOk();
    $inputId = $prepared->json('data.input_id');
    $before = DB::table('chat_message_inputs')->where('id', $inputId)->first();
    $this->postJson($url, $probe)->assertNotFound()->assertJsonPath('error.code', 'reasoning_replay_not_accepted');
    $this->postJson($url, [...$probe, 'reasoning_effort' => 'low'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->first())->toEqual($before);

    acceptMessageInput($inputId);
    $before = DB::table('chat_message_inputs')->where('id', $inputId)->first();
    $this->postJson($url, $probe)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.input_id', $inputId)
        ->assertJsonPath('data.turn_id', $prepared->json('data.turn_id'))->assertJsonPath('data.reasoning_effort', 'high');
    $this->postJson($url, [...$probe, 'reasoning_effort' => 'low'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->first())->toEqual($before);

    DB::table('chat_message_inputs')->where('id', $inputId)->update(['snapshot_state' => 'pending']);
    $before = DB::table('chat_message_inputs')->where('id', $inputId)->first();
    $this->postJson($url, $probe)->assertStatus(503)->assertJsonPath('error.code', 'attachment_input_preparation_pending');
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->first())->toEqual($before);
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['snapshot_state' => 'ready', 'accepted_at' => now()->subDays(400)]);
    $before = DB::table('chat_message_inputs')->where('id', $inputId)->first();
    $this->postJson($url, $probe)->assertStatus(503)->assertJsonPath('error.code', 'attachment_input_preparation_pending');
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->first())->toEqual($before)
        ->and(DB::table('chat_message_inputs')->count())->toBe(1);
})->with([false, true]);

it('only accepts a strict internal preparation replay flag', function (): void {
    $url = '/api/v1/internal/chat-attachments/resolve';
    $body = [...resolveAttachmentBody($this, [], 'replay-flag'), 'model' => 'vendor/default', 'reasoning_effort' => 'high'];
    foreach ([null, 'true', 1, []] as $value) {
        $this->withToken('attachment-service')->postJson($url, [...$body, 'replay_only' => $value])->assertUnprocessable()
            ->assertJsonValidationErrors('replay_only', 'error.details');
    }
    $content = ['input_id' => 'input', 'attachment_id' => 'attachment', 'revision' => 1, 'sha256' => str_repeat('a', 64), 'bytes' => 10];
    $contentBody = array_intersect_key($body, array_flip(['project_id', 'api_key_id', 'workspace_id', 'chat_id']));
    foreach ([true, false, null] as $value) {
        $this->postJson($url, [...$contentBody, 'content' => $content, 'replay_only' => $value])->assertUnprocessable()
            ->assertJsonValidationErrors('replay_only', 'error.details');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $this->postJson($url, [...$body, 'replay_only' => false])->assertOk()->assertJsonPath('data.accepted', false);
});

it('forces read-only replay on the dedicated endpoint without allowing content or false', function (): void {
    $url = '/api/v1/internal/chat-attachments/replay';
    $resolve = '/api/v1/internal/chat-attachments/resolve';
    $body = [...resolveAttachmentBody($this, [], 'dedicated-replay'), 'model' => 'vendor/default', 'reasoning_effort' => 'high'];
    $this->withToken('wrong')->postJson($url, $body)->assertForbidden();
    $this->withToken('attachment-service')->postJson($url, $body)->assertNotFound()->assertJsonPath('error.code', 'reasoning_replay_not_accepted');
    $this->postJson($url, [...$body, 'replay_only' => false])->assertUnprocessable()->assertJsonValidationErrors('replay_only', 'error.details');
    $this->postJson($url, [...$body, 'content' => null])->assertUnprocessable()->assertJsonValidationErrors('content', 'error.details');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $prepared = $this->postJson($resolve, $body)->assertOk();
    $inputId = $prepared->json('data.input_id');
    $this->postJson($url, $body)->assertNotFound()->assertJsonPath('error.code', 'reasoning_replay_not_accepted');
    acceptMessageInput($inputId);
    $before = DB::table('chat_message_inputs')->where('id', $inputId)->first();
    $this->postJson($url, $body)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.input_id', $inputId);
    $this->postJson($url, [...$body, 'replay_only' => true])->assertOk()->assertJsonPath('data.accepted', true);
    $this->postJson($url, [...$body, 'reasoning_effort' => 'low'])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(DB::table('chat_message_inputs')->where('id', $inputId)->first())->toEqual($before)
        ->and(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('replays a retained native attachment without repairing storage or reading the withdrawn source', function (): void {
    $source = uploadChatAttachment($this, 'replay-native', 'Immutable original bytes');
    $body = [...resolveAttachmentBody($this, [$source->id], 'replay-native'), 'model' => 'vendor/default', 'reasoning_effort' => 'high'];
    $resolve = '/api/v1/internal/chat-attachments/resolve';
    $replay = '/api/v1/internal/chat-attachments/replay';
    $prepared = $this->withToken('attachment-service')->postJson($resolve, $body)->assertOk();
    $inputId = $prepared->json('data.input_id');
    acceptMessageInput($inputId);
    $source->update(['withdrawn_at' => now()]);
    Storage::disk('attachment-test')->delete($source->storage_key);
    $disk = Storage::disk('attachment-test');
    $filesBefore = collect($disk->allFiles())->mapWithKeys(fn (string $path): array => [$path => hash('sha256', $disk->get($path))])->all();
    expect($filesBefore)->not->toBeEmpty();
    $rowBefore = DB::table('chat_message_inputs')->where('id', $inputId)->first();
    $this->postJson($replay, $body)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.input_id', $inputId)
        ->assertJsonPath('data.manifest', $prepared->json('data.manifest'));
    $filesAfter = collect($disk->allFiles())->mapWithKeys(fn (string $path): array => [$path => hash('sha256', $disk->get($path))])->all();
    expect($filesAfter)->toBe($filesBefore)
        ->and(DB::table('chat_message_inputs')->where('id', $inputId)->first())->toEqual($rowBefore);
    $this->postJson($resolve, acceptedAttachmentContentBody($this, $inputId, $prepared->json('data.manifest.0')))
        ->assertOk()->assertJsonPath('data.data_base64', base64_encode('Immutable original bytes'));
});

it('retains the legacy sealed result invocation and checks retention before decrypting', function (): void {
    $body = [...resolveAttachmentBody($this, [], 'legacy-result'), 'anonymize' => true];
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk();
    $inputId = $prepared->json('data.input_id');
    $method = new ReflectionMethod(MessagePreparation::class, 'result');
    $row = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
    expect($method->invoke(app(MessagePreparation::class), $row, $row->payload_hash, false, false, null, true)['reasoning_effort'])->toBeNull();
    DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now()->subDays(400), 'protected_payload' => 'tampered']);
    $expired = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
    try {
        $method->invoke(app(MessagePreparation::class), $expired, $expired->payload_hash, false, false, null, true);
        $this->fail('Expired sealed input was returned');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe('attachment_input_preparation_pending')->and($exception->status)->toBe(503);
    }
});

it('pins optional context digest and output cap to both plain and protected input policy', function (bool $anonymize): void {
    $resolve = '/api/v1/internal/chat-attachments/resolve';
    $replay = '/api/v1/internal/chat-attachments/replay';
    $message = 'Pinned import';
    $digest = str_repeat('a', 64);
    $base = [...resolveAttachmentBody($this, [], 'import-policy', $message), 'model' => 'vendor/default', 'anonymize' => $anonymize, 'reasoning_effort' => 'high'];
    $body = [...$base, 'context_digest' => $digest, 'max_output_tokens' => 512];
    $this->withToken('attachment-service')->postJson($replay, $body)->assertNotFound()->assertJsonPath('error.code', 'reasoning_replay_not_accepted');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $first = $this->postJson($resolve, $body)->assertOk()->assertJsonPath('data.context_digest', $digest)->assertJsonPath('data.max_output_tokens', 512);
    $id = $first->json('data.input_id');
    $hashPayload = $anonymize
        ? ['hash_version' => 2, 'anonymize' => true, 'message' => $message, 'attachment_ids' => [], 'dictionary' => [], 'model' => 'vendor/default', 'reasoning_effort' => 'high', 'context_digest' => $digest, 'max_output_tokens' => 512]
        : [$message, [], ['model' => 'vendor/default'], ['reasoning_effort' => 'high'], ['context_digest' => $digest], ['max_output_tokens' => 512]];
    expect(DB::table('chat_message_inputs')->where('id', $id)->value('payload_hash'))->toBe(hash('sha256', json_encode($hashPayload, JSON_THROW_ON_ERROR)));
    $this->postJson($resolve, $body)->assertOk()->assertJsonPath('data.input_id', $id)->assertJsonPath('data.max_output_tokens', 512);
    $this->postJson($replay, $body)->assertNotFound()->assertJsonPath('error.code', 'reasoning_replay_not_accepted');
    foreach ([$resolve, $replay] as $url) {
        foreach ([['context_digest' => str_repeat('b', 64)], ['max_output_tokens' => 513]] as $change) {
            $this->postJson($url, [...$body, ...$change])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
        }
        foreach (['context_digest', 'max_output_tokens'] as $field) {
            $missing = $body;
            unset($missing[$field]);
            $this->postJson($url, $missing)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
        }
    }
    acceptMessageInput($id);
    $before = DB::table('chat_message_inputs')->where('id', $id)->first();
    $this->postJson($replay, $body)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.context_digest', $digest)->assertJsonPath('data.max_output_tokens', 512);
    $this->postJson($replay, [...$body, 'max_output_tokens' => 513])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(DB::table('chat_message_inputs')->where('id', $id)->first())->toEqual($before);

    $legacy = [...$base, 'idempotency_key' => 'legacy-import-policy'];
    $old = $this->postJson($resolve, $legacy)->assertOk()->assertJsonMissingPath('data.context_digest')->assertJsonMissingPath('data.max_output_tokens');
    $oldHashPayload = $hashPayload;
    if ($anonymize) {
        unset($oldHashPayload['context_digest'], $oldHashPayload['max_output_tokens']);
    } else {
        $oldHashPayload = array_slice($oldHashPayload, 0, -2);
    }
    expect(DB::table('chat_message_inputs')->where('id', $old->json('data.input_id'))->value('payload_hash'))->toBe(hash('sha256', json_encode($oldHashPayload, JSON_THROW_ON_ERROR)));
    $this->postJson($resolve, [...$legacy, 'max_output_tokens' => 512])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(DB::table('chat_message_inputs')->count())->toBe(2);
})->with([false, true]);

it('accepts each optional import policy independently with an explicit model', function (string $field, mixed $value): void {
    $body = [...resolveAttachmentBody($this, [], 'independent-policy'), 'model' => 'vendor/default', $field => $value];
    $other = $field === 'context_digest' ? 'max_output_tokens' : 'context_digest';
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk()
        ->assertJsonPath('data.'.$field, $value)->assertJsonMissingPath('data.'.$other);
})->with([['context_digest', str_repeat('a', 64)], ['max_output_tokens', 1]]);

it('rejects malformed or coerced context import policy at the preparation and replay boundaries', function (string $field, mixed $value): void {
    $body = [...resolveAttachmentBody($this, [], 'invalid-import'), 'model' => 'vendor/default', $field => $value];
    foreach (['/api/v1/internal/chat-attachments/resolve', '/api/v1/internal/chat-attachments/replay'] as $url) {
        $this->withToken('attachment-service')->postJson($url, $body)->assertUnprocessable()->assertJsonValidationErrors($field, 'error.details');
    }
    $expected = $field === 'context_digest' ? 'invalid_context_digest' : 'invalid_max_output_tokens';
    try {
        app(MessagePreparation::class)->prepare($body);
        $this->fail('Invalid import policy was accepted');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe($expected);
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
})->with([
    ['context_digest', null], ['context_digest', ''], ['context_digest', str_repeat('a', 63)], ['context_digest', str_repeat('A', 64)], ['context_digest', ' '.str_repeat('a', 64)], ['context_digest', str_repeat('a', 64)."\n"], ['context_digest', 1], ['context_digest', []],
    ['max_output_tokens', null], ['max_output_tokens', 0], ['max_output_tokens', -1], ['max_output_tokens', '512'], ['max_output_tokens', 1.5], ['max_output_tokens', true], ['max_output_tokens', []],
]);

it('requires an explicit model with either import policy and rejects both on every content request', function (string $field, mixed $value): void {
    $base = [...resolveAttachmentBody($this, [], 'missing-import-model'), $field => $value];
    foreach (['/api/v1/internal/chat-attachments/resolve', '/api/v1/internal/chat-attachments/replay'] as $url) {
        $this->withToken('attachment-service')->postJson($url, $base)->assertUnprocessable()->assertJsonValidationErrors('model', 'error.details');
    }
    $scope = array_intersect_key($base, array_flip(['project_id', 'api_key_id', 'workspace_id', 'chat_id']));
    $content = ['input_id' => 'input', 'attachment_id' => 'attachment', 'revision' => 1, 'sha256' => str_repeat('a', 64), 'bytes' => 10];
    foreach ([[], ['purpose' => 'ocr_text', 'turn_id' => 'turn', 'claim_token' => 'claim', 'fence' => 1], ['purpose' => 'protected_text', 'turn_id' => 'turn', 'claim_token' => 'claim', 'fence' => 1], ['purpose' => 'direct_text', 'turn_id' => 'turn', 'claim_token' => 'claim', 'fence' => 1]] as $purpose) {
        $this->postJson('/api/v1/internal/chat-attachments/resolve', [...$scope, 'content' => [...$content, ...$purpose], $field => $value])
            ->assertUnprocessable()->assertJsonValidationErrors($field, 'error.details');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
})->with([['context_digest', str_repeat('a', 64)], ['max_output_tokens', 512]]);

it('pins an explicit context summary to the immutable plain preparation and accepted replay', function (): void {
    $resolve = '/api/v1/internal/chat-attachments/resolve';
    $replay = '/api/v1/internal/chat-attachments/replay';
    $message = 'Summarize this context';
    $base = [...resolveAttachmentBody($this, [], 'summary-policy', $message), 'model' => 'vendor/default', 'max_output_tokens' => 512];
    $summary = [...$base, 'context_summary' => true];
    $this->withToken('attachment-service')->postJson($replay, $summary)->assertNotFound()->assertJsonPath('error.code', 'reasoning_replay_not_accepted');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $prepared = $this->postJson($resolve, $summary)->assertOk()->assertJsonPath('data.context_summary', true)->assertJsonMissingPath('data.context_digest');
    $id = $prepared->json('data.input_id');
    $hashPayload = [$message, [], ['model' => 'vendor/default'], ['max_output_tokens' => 512], ['context_summary' => true]];
    expect(DB::table('chat_message_inputs')->where('id', $id)->value('payload_hash'))->toBe(hash('sha256', json_encode($hashPayload, JSON_THROW_ON_ERROR)));
    $this->postJson($resolve, $summary)->assertOk()->assertJsonPath('data.input_id', $id)->assertJsonPath('data.context_summary', true);
    $this->postJson($replay, $summary)->assertNotFound()->assertJsonPath('error.code', 'reasoning_replay_not_accepted');
    foreach ([$resolve, $replay] as $url) {
        $this->postJson($url, $base)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    }
    acceptMessageInput($id);
    $before = DB::table('chat_message_inputs')->where('id', $id)->first();
    $this->postJson($replay, $summary)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.context_summary', true);
    $this->postJson($replay, $base)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(DB::table('chat_message_inputs')->where('id', $id)->first())->toEqual($before);

    $legacy = [...$base, 'idempotency_key' => 'legacy-summary-policy'];
    $old = $this->postJson($resolve, $legacy)->assertOk()->assertJsonMissingPath('data.context_summary');
    expect(DB::table('chat_message_inputs')->where('id', $old->json('data.input_id'))->value('payload_hash'))->toBe(hash('sha256', json_encode(array_slice($hashPayload, 0, -1), JSON_THROW_ON_ERROR)));
    $this->postJson($resolve, [...$legacy, 'context_summary' => true])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    expect(DB::table('chat_message_inputs')->count())->toBe(2);
});

it('rejects every non-true context summary marker without preparing input', function (mixed $summary): void {
    $body = [...resolveAttachmentBody($this, [], 'invalid-summary'), 'model' => 'vendor/default', 'context_summary' => $summary];
    foreach (['/api/v1/internal/chat-attachments/resolve', '/api/v1/internal/chat-attachments/replay'] as $url) {
        $this->withToken('attachment-service')->postJson($url, $body)->assertUnprocessable()->assertJsonValidationErrors('context_summary', 'error.details');
    }
    try {
        app(MessagePreparation::class)->prepare($body);
        $this->fail('Invalid summary marker was accepted');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe('invalid_context_summary');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
})->with([[false], [null], ['true'], ['1'], [1], [[]], ['']]);

it('rejects a context summary with non-standalone preparation fields', function (array $additional): void {
    $body = [...resolveAttachmentBody($this, [], 'invalid-summary-fields'), 'context_summary' => true, ...$additional];
    foreach (['/api/v1/internal/chat-attachments/resolve', '/api/v1/internal/chat-attachments/replay'] as $url) {
        $this->withToken('attachment-service')->postJson($url, $body)->assertUnprocessable()->assertJsonValidationErrors('context_summary', 'error.details');
    }
    expect(fn () => app(MessagePreparation::class)->prepare($body))->toThrow(WikiException::class);
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
})->with([
    [[]],
    [['model' => 'vendor/default', 'context_digest' => str_repeat('a', 64)]],
    [['model' => 'vendor/default', 'attachment_ids' => ['attachment']]],
    [['model' => 'vendor/default', 'anonymize' => true]],
    [['model' => 'vendor/default', 'dictionary' => ['placeholder' => 'synthetic']]],
]);

it('rejects the context summary marker on attachment and protected OCR content requests', function (): void {
    $base = resolveAttachmentBody($this, []);
    $scope = array_intersect_key($base, array_flip(['project_id', 'api_key_id', 'workspace_id', 'chat_id']));
    $content = ['input_id' => 'input', 'attachment_id' => 'attachment', 'revision' => 1, 'sha256' => str_repeat('a', 64), 'bytes' => 10];
    foreach ([[], ['purpose' => 'ocr_text', 'turn_id' => 'turn', 'claim_token' => 'claim', 'fence' => 1], ['purpose' => 'protected_text', 'turn_id' => 'turn', 'claim_token' => 'claim', 'fence' => 1], ['purpose' => 'direct_text', 'turn_id' => 'turn', 'claim_token' => 'claim', 'fence' => 1]] as $purpose) {
        $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', [...$scope, 'content' => [...$content, ...$purpose], 'context_summary' => true])
            ->assertUnprocessable()->assertJsonValidationErrors('context_summary', 'error.details');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('bounds context summary input by raw bytes before trimming', function (): void {
    $base = [...resolveAttachmentBody($this, [], 'summary-size'), 'model' => 'vendor/default', 'context_summary' => true];
    $limit = 8 * 1024 * 1024;
    $oversized = [...$base, 'message' => str_repeat(' ', $limit).'x'];
    $response = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $oversized);
    // CI's CLI PHP may reject the complete encoded HTTP body at its lower
    // post_max_size before the application-level byte limit is reached.
    expect($response->status())->toBeIn([413, 422]);
    if ($response->status() === 422) {
        $response->assertJsonValidationErrors('message', 'error.details');
    }
    try {
        app(MessagePreparation::class)->prepare($oversized);
        $this->fail('Oversized summary was accepted');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe('invalid_context_summary');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $accepted = app(MessagePreparation::class)->prepare([...$base, 'message' => str_repeat('x', $limit)]);
    expect(strlen($accepted['prepared_input']))->toBe($limit)->and($accepted['context_summary'])->toBeTrue();
});

it('keeps the existing context size cap for all requests without the summary marker', function (): void {
    config(['chat_attachments.max_context_bytes' => 16]);
    $body = [...resolveAttachmentBody($this, [], 'ordinary-context-limit', str_repeat('x', 17)), 'model' => 'vendor/default'];
    $url = '/api/v1/internal/chat-attachments/resolve';
    $this->withToken('attachment-service')->postJson($url, $body)->assertUnprocessable()->assertJsonPath('error.code', 'attachment_context_limit_exceeded');
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
    $this->postJson($url, [...$body, 'context_summary' => true])->assertOk()->assertJsonPath('data.prepared_input', $body['message']);
});

it('binds a protected context digest to durable admission idempotency', function () {
    $body = [...resolveAttachmentBody($this, [], 'protected-context-digest'), 'anonymize' => true, 'protected_context_digest' => str_repeat('a', 64)];
    $url = '/api/v1/internal/chat-attachments/resolve';
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.protected_context_digest', str_repeat('a', 64));
    $this->postJson($url, $body)->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'));
    $this->postJson($url, [...$body, 'protected_context_digest' => str_repeat('b', 64)])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $omitted = $body;
    unset($omitted['protected_context_digest']);
    $this->postJson($url, $omitted)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    $this->postJson($url, [...$body, 'anonymize' => false])->assertUnprocessable();
});

it('binds client turn context digest into plain preparation and accepted replay', function (): void {
    $resolve = '/api/v1/internal/chat-attachments/resolve';
    $replay = '/api/v1/internal/chat-attachments/replay';
    $body = [...resolveAttachmentBody($this, [], 'client-turn-context'), 'model' => 'vendor/default', 'client_turn_context_digest' => str_repeat('a', 64)];
    $first = $this->withToken('attachment-service')->postJson($resolve, $body)->assertOk()->assertJsonPath('data.client_turn_context_digest', str_repeat('a', 64));
    $id = $first->json('data.input_id');
    $hashPayload = [$body['message'], [], ['model' => 'vendor/default'], ['client_turn_context_digest' => str_repeat('a', 64)]];
    expect(DB::table('chat_message_inputs')->where('id', $id)->value('payload_hash'))->toBe(hash('sha256', json_encode($hashPayload, JSON_THROW_ON_ERROR)));
    $this->postJson($resolve, $body)->assertOk()->assertJsonPath('data.input_id', $id);
    $this->postJson($replay, $body)->assertNotFound();
    acceptMessageInput($id);
    $this->postJson($replay, $body)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.client_turn_context_digest', str_repeat('a', 64));
    $changed = [...$body, 'client_turn_context_digest' => str_repeat('b', 64)];
    $absent = $body;
    unset($absent['client_turn_context_digest']);
    foreach ([$resolve, $replay] as $url) {
        $this->postJson($url, $changed)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
        $this->postJson($url, $absent)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('rejects invalid client turn context preparation policies', function (array $additional): void {
    $body = [...resolveAttachmentBody($this, [], 'invalid-client-turn-context'), 'model' => 'vendor/default', 'client_turn_context_digest' => str_repeat('a', 64), ...$additional];
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertUnprocessable();
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
})->with([[['native_tasks' => true]], [['anonymize' => true]], [['client_turn_context_digest' => 'bad']]]);

it('preserves exact client turn message bytes and rejects changed whitespace on replay', function (bool $summary): void {
    $resolve = '/api/v1/internal/chat-attachments/resolve';
    $replay = '/api/v1/internal/chat-attachments/replay';
    $message = " \t\nTest client message.\r\n ";
    $body = [...resolveAttachmentBody($this, [], 'client-exact-message', $message), 'model' => 'vendor/default', 'client_turn_context_digest' => str_repeat('a', 64)];
    if ($summary) {
        $body['context_summary'] = true;
    }
    $first = $this->withToken('attachment-service')->postJson($resolve, $body)->assertOk()
        ->assertJsonPath('data.message', $message)
        ->assertJsonPath('data.prepared_input', $message)
        ->assertJsonPath('data.client_turn_context_digest', str_repeat('a', 64));
    $id = $first->json('data.input_id');
    $hashPayload = [$message, [], ['model' => 'vendor/default'], ...($summary ? [['context_summary' => true]] : []), ['client_turn_context_digest' => str_repeat('a', 64)]];
    $row = DB::table('chat_message_inputs')->where('id', $id)->first();
    expect($row->message)->toBe($message)
        ->and($row->prepared_input)->toBe($message)
        ->and($row->payload_hash)->toBe(hash('sha256', json_encode($hashPayload, JSON_THROW_ON_ERROR)));
    $this->postJson($resolve, $body)->assertOk()->assertJsonPath('data.input_id', $id)->assertJsonPath('data.prepared_input', $message);
    $this->postJson($replay, $body)->assertNotFound();
    foreach ([trim($message), $message.' ', substr($message, 1)] as $changed) {
        $this->postJson($resolve, [...$body, 'message' => $changed])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    }
    acceptMessageInput($id);
    $this->postJson($replay, $body)->assertOk()->assertJsonPath('data.accepted', true)->assertJsonPath('data.message', $message)->assertJsonPath('data.prepared_input', $message);
    foreach ([$resolve, $replay] as $url) {
        foreach ([trim($message), $message.' ', substr($message, 1)] as $changed) {
            $this->postJson($url, [...$body, 'message' => $changed])->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
        }
        $downgrade = $body;
        unset($downgrade['client_turn_context_digest']);
        $this->postJson($url, $downgrade)->assertConflict()->assertJsonPath('error.code', 'idempotency_conflict');
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
})->with([false, true]);

it('rejects whitespace-only client turn message without creating a draft', function (): void {
    $body = [...resolveAttachmentBody($this, [], 'client-empty-message', " \t\r\n "), 'model' => 'vendor/default', 'client_turn_context_digest' => str_repeat('a', 64)];
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertUnprocessable();
    try {
        app(MessagePreparation::class)->prepare($body);
        $this->fail('Whitespace-only client message was accepted');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe('invalid_message')->and($exception->status)->toBe(422);
    }
    expect(DB::table('chat_message_inputs')->count())->toBe(0);
});

it('prepares and echoes a large exact client-owned summary above one MiB response size', function (): void {
    $message = str_repeat("Client summary line with newline\n", 20_000).' ';
    $body = [...resolveAttachmentBody($this, [], 'large-client-summary', $message), 'model' => 'vendor/default', 'context_summary' => true, 'client_turn_context_digest' => str_repeat('a', 64)];
    $first = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk()
        ->assertJsonPath('data.message', $message)
        ->assertJsonPath('data.prepared_input', $message);
    expect(strlen($first->getContent()))->toBeGreaterThan(1024 * 1024);
    acceptMessageInput($first->json('data.input_id'));
    $this->postJson('/api/v1/internal/chat-attachments/replay', $body)->assertOk()
        ->assertJsonPath('data.accepted', true)
        ->assertJsonPath('data.message', $message)
        ->assertJsonPath('data.prepared_input', $message);
});
