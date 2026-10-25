<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Completion;
use App\Models\ContentCleanupIntent;
use App\Services\Cleanup\ContentCleanupService;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Delete Chat endpoint', function (): void {
    it('cuts the chat, removes its content, keeps accounting and completes cleanup', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $this->seedChatContent($project, $workspace, $chat, $key);
        $attachment = $this->seedAttachment($project, $workspace, $chat, $key);
        $completion = $this->seedCompletion($project, $workspace, $chat, $key);

        $response = $this->withToken($token)->deleteJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey());

        $response->assertOk()
            ->assertJsonPath('data.resource_type', 'chat')
            ->assertJsonPath('data.cleanup.0.status', ContentCleanupIntent::STATUS_COMPLETED);

        expect(Chat::query()->whereKey($chat->getKey())->exists())->toBeFalse()
            ->and(Chat::withTrashed()->findOrFail($chat->getKey())->title)->toBeNull()
            ->and(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(DB::table('chat_events')->where('chat_id', $chat->getKey())->whereRaw("data::text LIKE '%sentinel-content%'")->exists())->toBeFalse()
            ->and(DB::table('chat_message_inputs')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(DB::table('execution_turn_journal')->where('chat_id', $chat->getKey())->whereRaw("terminal_payload::text LIKE '%sentinel-content%'")->exists())->toBeFalse()
            ->and(ChatAttachment::query()->whereKey($attachment->getKey())->exists())->toBeFalse()
            ->and(Completion::query()->whereKey($completion->getKey())->exists())->toBeTrue();
    });

    it('rejects a cross project chat and hides a chat under another workspace', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $other = $this->createProject($company);
        [, $token] = $this->projectKey($project);
        [, $otherToken] = $this->projectKey($other);
        [$workspace, , $chat] = $this->conversation($project);
        [$otherWorkspace] = $this->conversation($other);

        $this->withToken($otherToken)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey())
            ->assertNotFound();

        $this->withToken($token)
            ->deleteJson('/api/v1/workspaces/'.$otherWorkspace->getKey().'/chats/'.$chat->getKey())
            ->assertNotFound();

        expect(Chat::query()->whereKey($chat->getKey())->exists())->toBeTrue();
    });

    it('refuses to delete a chat with a platform key when the workspace is archived', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $workspace->delete();

        $this->withToken($token)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey())
            ->assertNotFound();

        expect($chat->fresh()->deleted_at)->toBeNull();
    });

    it('physically cleans accepted native snapshots while retaining completion metadata', function (): void {
        setupChatAttachments($this);
        $source = uploadChatAttachment($this, 'delete-snapshot-upload', 'Private accepted snapshot');
        $prepared = $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', [
            'project_id' => $this->project->id,
            'api_key_id' => $this->key->id,
            'workspace_id' => $this->workspace->id,
            'chat_id' => $this->chat->id,
            'message' => 'Read the original',
            'attachment_ids' => [$source->id],
            'idempotency_key' => 'delete-snapshot-input',
        ])->assertOk();
        $inputId = $prepared->json('data.input_id');
        DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now()]);
        $privateFiles = json_decode((string) DB::table('chat_message_inputs')->where('id', $inputId)->value('private_files'), true, 64, JSON_THROW_ON_ERROR);
        Storage::disk('attachment-test')->assertExists($privateFiles[0]['storage_key']);
        $completion = $this->seedCompletion($this->project, $this->workspace, $this->chat, $this->key);

        $response = $this->withToken($this->token)
            ->deleteJson('/api/v1/workspaces/'.$this->workspace->id.'/chats/'.$this->chat->id)
            ->assertOk()
            ->assertJsonPath('data.cleanup.0.status', ContentCleanupIntent::STATUS_PENDING);
        $cleanupIntentId = $response->json('data.cleanup.0.id');

        expect(app(ContentCleanupService::class)->processDue())->toBe(1)
            ->and(ContentCleanupIntent::query()->whereKey($cleanupIntentId)->value('status'))->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and(DB::table('chat_message_inputs')->where('id', $inputId)->exists())->toBeFalse()
            ->and(Completion::query()->whereKey($completion->getKey())->exists())->toBeTrue();
        Storage::disk('attachment-test')->assertMissing($privateFiles[0]['storage_key']);
    });
});
