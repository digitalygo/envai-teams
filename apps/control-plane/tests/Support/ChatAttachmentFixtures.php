<?php

declare(strict_types=1);

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiUsageScope;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\FileConversionJob;
use App\Services\Wiki\Conversion\ConversionRunner;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\WikiFixtures;

function setupChatAttachments($test): void
{
    config(['chat_attachments.enabled' => true, 'chat_attachments.disk' => 'attachment-test', 'chat_attachments.service_token' => 'attachment-service', 'queue.default' => 'database']);
    Storage::fake('attachment-test');
    Queue::fake();
    $tenant = WikiFixtures::tenant();
    $test->tenant = $tenant;
    $test->project = $tenant['project'];
    $test->workspace = $tenant['workspace'];
    $test->key = $tenant['key'];
    $test->token = $tenant['token'];
    $test->chat = Chat::factory()->create(['workspace_id' => $test->workspace->id, 'project_id' => $test->project->id, 'created_by_user_id' => null]);
    $test->withToken($test->token)->withHeader('X-Envai-Contract-Version', '3');
    $test->base = '/api/v1/workspaces/'.$test->workspace->id.'/chats/'.$test->chat->id.'/attachments';
}

function uploadChatAttachment($test, string $key = 'upload-one', string $content = 'Complete source text'): ChatAttachment
{
    $response = $test->withToken($test->token)->withHeader('Idempotency-Key', $key)->post($test->base, ['file' => UploadedFile::fake()->createWithContent('notes.txt', $content)])->assertAccepted();

    return ChatAttachment::query()->findOrFail($response->json('data.attachment_id'));
}

function legacyChatAttachment($test, string $key = 'legacy-one', string $content = 'Complete source text'): ChatAttachment
{
    $id = 'catt_'.Str::ulid();
    $projectId = $test->project->id;
    $apiKeyId = $test->key->id;
    $storageKey = 'chat-attachments/'.$projectId.'/'.$test->chat->workspace_id.'/'.$test->chat->id.'/'.$id.'/original';
    Storage::disk('attachment-test')->put($storageKey, $content);
    $source = ChatAttachment::query()->create([
        'id' => $id,
        'project_id' => $projectId,
        'api_key_id' => $apiKeyId,
        'created_by_user_id' => null,
        'workspace_id' => $test->chat->workspace_id,
        'chat_id' => $test->chat->id,
        'idempotency_key' => $key,
        'payload_hash' => hash('sha256', $key),
        'original_name' => 'notes.txt',
        'mime_type' => 'text/plain',
        'byte_size' => strlen($content),
        'original_sha256' => hash('sha256', $content),
        'storage_disk' => 'attachment-test',
        'storage_key' => $storageKey,
        'lifecycle' => 'uploaded',
        'conversion_status' => 'queued',
        'expires_at' => now()->addDay(),
        'metadata' => ['format' => 'txt', 'converter' => 'native_text', 'converter_version' => '1'],
    ]);
    $job = FileConversionJob::query()->create(['chat_attachment_id' => $source->id, 'converter' => 'native_text', 'converter_version' => '1', 'mutation_id' => 'wmut_'.Str::ulid()]);
    AiUsageScope::query()->create([
        'project_id' => $projectId,
        'api_key_id' => $apiKeyId,
        'actor_user_id' => null,
        'workspace_id' => $source->workspace_id,
        'chat_id' => $source->chat_id,
        'origin_type' => 'upload',
        'origin_id' => $source->id,
    ]);
    ConvertWikiSource::dispatchDurably($job->id);

    return $source;
}

function convertChatAttachment(ChatAttachment $source): void
{
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    app(ConversionRunner::class)->run($job->id);
}
