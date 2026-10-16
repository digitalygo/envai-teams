<?php

declare(strict_types=1);
use App\Models\Chat;
use App\Models\User;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('isolates attachment IDs between chats and owners and hides disabled features', function (): void {
    $source = uploadChatAttachment($this);
    $other = Chat::factory()->create(['workspace_id' => $this->workspace->id, 'user_id' => $this->workspace->user_id]);
    $this->getJson(str_replace($this->chat->id, $other->id, $this->base).'/'.$source->id)->assertNotFound();
    $this->actingAs(User::factory()->create())->getJson($this->base.'/'.$source->id)->assertNotFound();
    $this->actingAs($this->workspace->owner);
    config(['chat_attachments.enabled' => false]);
    $this->getJson($this->base.'/'.$source->id)->assertNotFound();
});
