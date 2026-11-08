<?php

declare(strict_types=1);
use App\Models\Chat;
use Tests\Support\WikiFixtures;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('isolates attachment IDs between chats and owners and hides disabled features', function (): void {
    $source = uploadChatAttachment($this);
    $other = Chat::factory()->create(['workspace_id' => $this->workspace->id, 'project_id' => $this->workspace->project_id, 'created_by_user_id' => null]);
    $this->getJson(str_replace($this->chat->id, $other->id, $this->base).'/'.$source->id)->assertNotFound();
    $this->app['auth']->forgetGuards();
    $this->flushHeaders()->withToken(WikiFixtures::tenant()['token'])->withHeader('X-Envai-Contract-Version', '3');
    $this->getJson($this->base.'/'.$source->id)->assertNotFound();
    $this->withToken($this->token);
    config(['chat_attachments.enabled' => false]);
    $this->getJson($this->base.'/'.$source->id)->assertNotFound();
});
