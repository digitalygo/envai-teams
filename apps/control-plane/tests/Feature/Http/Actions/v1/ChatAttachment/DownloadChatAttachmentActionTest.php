<?php

declare(strict_types=1);

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('downloads originals and only legacy derivatives', function (): void {
    $source = uploadChatAttachment($this);
    $this->get($this->base.'/'.$source->id.'/download?kind=original')->assertOk()->assertStreamedContent('Complete source text')->assertHeader('X-Content-Type-Options', 'nosniff');
    $this->getJson($this->base.'/'.$source->id.'/download?kind=derived')->assertConflict();
    $legacy = legacyChatAttachment($this);
    convertChatAttachment($legacy);
    $this->get($this->base.'/'.$legacy->id.'/download?kind=derived')->assertOk()->assertStreamedContent('Complete source text');
    $this->getJson($this->base.'/'.$source->id.'/download?kind=invalid')->assertUnprocessable();
    $source->refresh()->update(['withdrawn_at' => now()]);
    $this->getJson($this->base.'/'.$source->id.'/download?kind=original')->assertNotFound();
});
