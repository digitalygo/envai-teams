<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Completion;
use App\Models\ContentCleanupIntent;
use Illuminate\Support\Facades\DB;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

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
});
