<?php

declare(strict_types=1);

use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

require_once __DIR__.'/../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
    config(['chat_attachments.protected_text_enabled' => true]);
});

function protectedTextMigration(): object
{
    return require database_path('migrations/2026_11_07_000001_add_protected_text_attachment_mode.php');
}

it('refuses to roll back while sealed inputs exist', function (): void {
    $source = uploadProtectedChatAttachment($this, 'migration-sealed');
    $body = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Migration sealed text', 'attachment_ids' => [$source->id], 'idempotency_key' => 'migration-sealed-message', 'anonymize' => true];
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk();
    expect(Schema::hasColumn('chat_message_inputs', 'protected_payload'))->toBeTrue()->and(Schema::hasColumn('chat_message_inputs', 'protected_payload_version'))->toBeTrue()->and(Schema::hasColumn('chat_attachments', 'mode'))->toBeTrue();
    expect(fn () => protectedTextMigration()->down())->toThrow(RuntimeException::class);
    expect(Schema::hasColumn('chat_message_inputs', 'protected_payload'))->toBeTrue()->and(Schema::hasColumn('chat_message_inputs', 'protected_payload_version'))->toBeTrue()->and(Schema::hasColumn('chat_attachments', 'mode'))->toBeTrue();
});

it('refuses to roll back while protected attachments exist', function (): void {
    uploadProtectedChatAttachment($this, 'migration-protected-only');
    expect(fn () => protectedTextMigration()->down())->toThrow(RuntimeException::class);
    expect(Schema::hasColumn('chat_message_inputs', 'protected_payload'))->toBeTrue()->and(Schema::hasColumn('chat_message_inputs', 'protected_payload_version'))->toBeTrue()->and(Schema::hasColumn('chat_attachments', 'mode'))->toBeTrue();
});

it('refuses to roll back while orphan protected payload exists', function (): void {
    $body = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Migration orphan text', 'attachment_ids' => [], 'idempotency_key' => 'migration-orphan-message', 'anonymize' => true];
    $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', $body)->assertOk();
    DB::table('chat_message_inputs')->where('id', $prepared->json('data.input_id'))->update(['protected_payload_version' => null]);
    expect(DB::table('chat_message_inputs')->where('id', $prepared->json('data.input_id'))->value('protected_payload'))->not->toBeNull();
    expect(fn () => protectedTextMigration()->down())->toThrow(RuntimeException::class);
    expect(Schema::hasColumn('chat_message_inputs', 'protected_payload'))->toBeTrue()->and(Schema::hasColumn('chat_message_inputs', 'protected_payload_version'))->toBeTrue()->and(Schema::hasColumn('chat_attachments', 'mode'))->toBeTrue();
});

it('allows roll back when only native inputs exist', function (): void {
    uploadChatAttachment($this, 'migration-native');
    DB::transaction(function (): void {
        $migration = protectedTextMigration();
        $migration->down();
        expect(Schema::hasColumn('chat_message_inputs', 'protected_payload'))->toBeFalse()->and(Schema::hasColumn('chat_message_inputs', 'protected_payload_version'))->toBeFalse()->and(Schema::hasColumn('chat_attachments', 'mode'))->toBeFalse();
        $migration->up();
        expect(Schema::hasColumn('chat_message_inputs', 'protected_payload'))->toBeTrue()->and(Schema::hasColumn('chat_message_inputs', 'protected_payload_version'))->toBeTrue()->and(Schema::hasColumn('chat_attachments', 'mode'))->toBeTrue();
    });
});
