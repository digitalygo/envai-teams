<?php

declare(strict_types=1);
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\FileConversionJob;
use App\Models\Workspace;
use App\Services\Wiki\Conversion\ConversionRunner;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

function setupChatAttachments($test): void
{
    config(['chat_attachments.enabled' => true, 'chat_attachments.disk' => 'attachment-test', 'chat_attachments.service_token' => 'attachment-service', 'queue.default' => 'database']);
    Storage::fake('attachment-test');
    Queue::fake();
    $test->workspace = Workspace::factory()->create();
    $test->chat = Chat::factory()->create(['workspace_id' => $test->workspace->id, 'user_id' => $test->workspace->user_id]);
    $test->actingAs($test->workspace->owner)->withHeader('X-Envai-Contract-Version', '3');
    $test->base = '/api/v1/workspaces/'.$test->workspace->id.'/chats/'.$test->chat->id.'/attachments';
}

function uploadChatAttachment($test, string $key = 'upload-one', string $content = 'Complete source text'): ChatAttachment
{
    $response = $test->withHeader('Idempotency-Key', $key)->post($test->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', $content)])->assertAccepted();

    return ChatAttachment::query()->findOrFail($response->json('data.attachment_id'));
}

function convertChatAttachment(ChatAttachment $source): void
{
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    app(ConversionRunner::class)->run($job->id);
}
