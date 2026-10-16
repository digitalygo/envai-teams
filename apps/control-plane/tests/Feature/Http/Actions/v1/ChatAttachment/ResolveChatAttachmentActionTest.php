<?php

declare(strict_types=1);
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
