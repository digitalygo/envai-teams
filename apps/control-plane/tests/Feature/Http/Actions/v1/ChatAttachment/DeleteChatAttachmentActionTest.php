<?php

declare(strict_types=1);
use App\Models\FileConversionJob;
use App\Services\ChatAttachments\MessagePreparation;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('withdraws and cleans original and derivative objects idempotently', function (): void {
    $source = uploadChatAttachment($this);
    convertChatAttachment($source);
    $source->refresh();
    $key = $source->metadata['derived']['key'];
    $this->deleteJson($this->base.'/'.$source->id)->assertAccepted()->assertJsonPath('data.lifecycle', 'deleted');
    Storage::disk('attachment-test')->assertMissing($source->storage_key);
    Storage::disk('attachment-test')->assertMissing($key);
    $this->deleteJson($this->base.'/'.$source->id)->assertAccepted();
});

it('cleans expired drafts after live claims end and prunes expired input snapshots', function (): void {
    $source = uploadChatAttachment($this);
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    $job->update(['claim_token' => 'live-worker', 'lease_expires_at' => now()->addMinute()]);
    $source->update(['expires_at' => now()->subHour()]);
    $this->artisan('chat-attachments:cleanup')->assertSuccessful();
    expect($source->fresh()->lifecycle)->toBe('deleting');
    Storage::disk('attachment-test')->assertExists($source->storage_key);
    $job->refresh()->update(['lease_expires_at' => now()->subSecond()]);
    $this->artisan('chat-attachments:cleanup')->assertSuccessful();
    expect($source->fresh()->lifecycle)->toBe('deleted');
    Storage::disk('attachment-test')->assertMissing($source->storage_key);
    $ready = uploadChatAttachment($this, 'another-upload');
    convertChatAttachment($ready);
    $service = app(MessagePreparation::class);
    $input = $service->prepare(['user_id' => $this->workspace->user_id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read', 'attachment_ids' => [$ready->id], 'idempotency_key' => 'old-message']);
    DB::table('chat_message_inputs')->where('id', $input['input_id'])->update(['updated_at' => now()->subDays(2)]);
    $this->artisan('chat-attachments:cleanup')->assertSuccessful();
    expect(DB::table('chat_message_inputs')->where('id', $input['input_id'])->exists())->toBeFalse();
});

it('removes private derived objects left before a database acknowledgment', function (): void {
    $source = uploadChatAttachment($this);
    $prefix = dirname($source->storage_key);
    Storage::disk('attachment-test')->put($prefix.'/derived/orphan.md', 'synthetic orphan');
    Storage::disk('attachment-test')->put('conversion-prepared/'.$source->workspace_id.'/'.$source->id.'/orphan.pdf', 'synthetic prepared');
    $this->deleteJson($this->base.'/'.$source->id)->assertAccepted();
    expect(Storage::disk('attachment-test')->allFiles($prefix))->toBe([]);
    expect(Storage::disk('attachment-test')->allFiles('conversion-prepared/'.$source->workspace_id.'/'.$source->id))->toBe([]);
});
