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

function protectedPdfContents(array $pages): string
{
    $objects = [1 => '<< /Type /Catalog /Pages 2 0 R >>'];
    $kids = [];
    foreach ($pages as $index => $page) {
        $kids[] = (3 + $index * 2).' 0 R';
    }
    $objects[2] = '<< /Type /Pages /Kids ['.implode(' ', $kids).'] /Count '.count($pages).' >>';
    $next = 3;
    foreach ($pages as $page) {
        $content = '';
        if (! empty($page['text'])) {
            $content .= 'BT /F1 12 Tf 20 100 Td ('.$page['text'].') Tj ET';
        }
        if (! empty($page['image'])) {
            $content .= ' q 10 0 0 10 0 0 cm /Im1 Do Q';
        }
        $pageObject = $next;
        $contentObject = $next + 1;
        $resources = '<< /Font << /F1 '.(3 + count($pages) * 2).' 0 R >>';
        if (! empty($page['image'])) {
            $resources .= ' /XObject << /Im1 '.(3 + count($pages) * 2 + 1).' 0 R >>';
        }
        $resources .= ' >>';
        $objects[$pageObject] = '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents '.$contentObject.' 0 R /Resources '.$resources.' >>';
        $objects[$contentObject] = ['stream', $content];
        $next += 2;
    }
    $objects[3 + count($pages) * 2] = '<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>';
    $hasImage = false;
    foreach ($pages as $page) {
        if (! empty($page['image'])) {
            $hasImage = true;
        }
    }
    if ($hasImage) {
        $objects[3 + count($pages) * 2 + 1] = ['imgstream', "\xFF\x00\x00"];
    }
    ksort($objects);
    $body = "%PDF-1.4\n";
    $offsets = [];
    foreach ($objects as $id => $object) {
        $offsets[$id] = strlen($body);
        if (is_array($object) && $object[0] === 'stream') {
            $body .= $id." 0 obj\n<< /Length ".strlen($object[1])." >>\nstream\n".$object[1]."\nendstream\nendobj\n";
        } elseif (is_array($object) && $object[0] === 'imgstream') {
            $body .= $id." 0 obj\n<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length ".strlen($object[1])." >>\nstream\n".$object[1]."\nendstream\nendobj\n";
        } else {
            $body .= $id." 0 obj\n".$object."\nendobj\n";
        }
    }
    $maxId = max(array_keys($objects));
    $xref = strlen($body);
    $body .= "xref\n0 ".($maxId + 1)."\n0000000000 65535 f \n";
    for ($index = 1; $index <= $maxId; $index++) {
        $body .= sprintf("%010d 00000 n \n", $offsets[$index] ?? $xref);
    }

    return $body."trailer\n<< /Size ".($maxId + 1)." /Root 1 0 R >>\nstartxref\n".$xref."\n%%EOF\n";
}

function uploadProtectedChatAttachment($test, string $key = 'protected-one', ?string $contents = null): ChatAttachment
{
    $contents ??= protectedPdfContents([['text' => 'Protected source text']]);
    $response = $test->withToken($test->token)->withHeader('Idempotency-Key', $key)->post($test->base, ['file' => UploadedFile::fake()->createWithContent('protected.pdf', $contents), 'mode' => 'protected_text'])->assertAccepted();

    return ChatAttachment::query()->findOrFail($response->json('data.attachment_id'));
}

function convertChatAttachment(ChatAttachment $source): void
{
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    app(ConversionRunner::class)->run($job->id);
}
