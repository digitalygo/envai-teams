<?php

declare(strict_types=1);
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('prepares complete immutable input and rejects changed idempotent replay', function (): void {
    $source = uploadChatAttachment($this);
    convertChatAttachment($source);
    $body = ['user_id' => $this->chat->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read the attachment', 'attachment_ids' => [$source->id], 'idempotency_key' => 'message-one'];
    $url = '/api/v1/internal/chat-attachments/resolve';
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk()->assertJsonPath('data.accepted', false);
    expect($first->json('data.prepared_input'))->toContain('Complete source text', $source->id);
    $this->postJson($url, $body)->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'));
    $this->postJson($url, [...$body, 'message' => 'changed'])->assertConflict();
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('blocks failed pending foreign and oversized attachments before accepting a message', function (): void {
    $source = uploadChatAttachment($this);
    $body = ['user_id' => $this->chat->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read', 'attachment_ids' => [$source->id], 'idempotency_key' => 'message-one'];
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

it('prepares idempotent text while attachments are disabled and keeps files disabled', function (): void {
    config(['chat_attachments.enabled' => false]);
    $body = ['user_id' => $this->chat->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Text only', 'attachment_ids' => [], 'idempotency_key' => 'text-message'];
    $url = '/api/v1/internal/chat-attachments/resolve';
    $first = $this->withToken('attachment-service')->postJson($url, $body)->assertOk();
    $this->postJson($url, $body)->assertOk()->assertJsonPath('data.turn_id', $first->json('data.turn_id'))->assertJsonPath('data.prepared_input', 'Text only');
    $this->postJson($url, [...$body, 'message' => 'Changed'])->assertConflict();
    $this->postJson($url, [...$body, 'attachment_ids' => ['catt_disabled']])->assertStatus(426);
    $this->withToken('wrong')->postJson($url, $body)->assertForbidden();
    expect(DB::table('chat_message_inputs')->count())->toBe(1);
});

it('never persists input after an image projection regex failure', function (): void {
    $source = uploadChatAttachment($this, content: '![alt](data:image/png;base64,AA==)');
    convertChatAttachment($source);
    $body = ['user_id' => $this->chat->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read', 'attachment_ids' => [$source->id], 'idempotency_key' => 'projection'];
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
