<?php

declare(strict_types=1);
use App\Models\Chat;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('lists only attachments from the selected chat', function (): void {
    $source = uploadChatAttachment($this);
    $other = Chat::factory()->create(['workspace_id' => $this->workspace->id, 'project_id' => $this->workspace->project_id, 'created_by_user_id' => null]);
    $path = str_replace($this->chat->id, $other->id, $this->base);
    $this->getJson($path)->assertOk()->assertJsonCount(0, 'data.attachments');
    $this->getJson($this->base)->assertOk()->assertJsonPath('data.attachments.0.attachment_id', $source->id);
});
