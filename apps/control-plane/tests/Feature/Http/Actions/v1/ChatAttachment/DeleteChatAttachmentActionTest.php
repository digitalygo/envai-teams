<?php

declare(strict_types=1);
use App\Models\Chat;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Services\ChatAttachments\AttachmentService;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\WikiException;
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
    $input = $service->prepare(['project_id' => $this->workspace->project_id, 'api_key_id' => $this->tenant['key']->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read', 'attachment_ids' => [$ready->id], 'idempotency_key' => 'old-message']);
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

it('returns accepted for recognized cleanup failures and recovers physical deletion', function (string $failure): void {
    $source = uploadChatAttachment($this);
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    $key = 'synthetic-spool';
    if ($failure === 'spool') {
        FileConversionAttempt::query()->create(['conversion_job_id' => $job->id, 'provider' => 'mistral', 'provider_account' => 'synthetic', 'raw_result_mutation_id' => 'wmut_synthetic', 'status' => 'failed', 'callback_storage_key' => $key]);
        Storage::disk('attachment-test')->put($key, 'synthetic');
    } else {
        $key = $source->storage_key;
    }
    $manager = Storage::getFacadeRoot();
    $disk = Mockery::mock(Storage::disk('attachment-test'))->makePartial();
    if ($failure === 'unexpected_wiki') {
        $disk->shouldReceive('delete')->with($key)->andThrow(new WikiException('unexpected_cleanup_failure', 503));
    } elseif ($failure === 'unexpected_conversion') {
        $disk->shouldReceive('delete')->with($key)->andThrow(new ConversionException('unexpected_cleanup_failure'));
    } else {
        $disk->shouldReceive('delete')->with($key)->andReturn(false);
    }
    Storage::shouldReceive('disk')->with('attachment-test')->andReturn($disk);
    try {
        $response = $this->deleteJson($this->base.'/'.$source->id);
        if ($failure === 'unexpected_wiki') {
            $response->assertStatus(503);
        } elseif ($failure === 'unexpected_conversion') {
            $response->assertStatus(500);
        } else {
            $response->assertAccepted()->assertJsonPath('data.lifecycle', 'deleting');
        }
        $this->getJson($this->base.'/'.$source->id.'/download?kind=original')->assertNotFound();
        expect($source->fresh()->withdrawn_at)->not->toBeNull();
    } finally {
        Storage::swap($manager);
    }
    $this->artisan('chat-attachments:cleanup')->assertSuccessful();
    expect($source->fresh()->lifecycle)->toBe('deleted');
    Storage::disk('attachment-test')->assertMissing($source->storage_key);
    Storage::disk('attachment-test')->assertMissing($key);
})->with(['original', 'spool', 'unexpected_wiki', 'unexpected_conversion']);

it('uses database time to retain active conversion inputs despite application clock skew', function (): void {
    $source = uploadChatAttachment($this);
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    $databaseNow = app(ConversionClaims::class)->databaseNow();
    $job->update(['claim_token' => 'worker', 'lease_expires_at' => $databaseNow->addMinutes(10)]);
    $this->travelTo($databaseNow->addHour());
    $this->deleteJson($this->base.'/'.$source->id)->assertAccepted()->assertJsonPath('data.lifecycle', 'deleting');
    Storage::disk('attachment-test')->assertExists($source->storage_key);
    $job->update(['lease_expires_at' => $databaseNow->subMinute()]);
    $this->travelTo($databaseNow->subHour());
    $this->deleteJson($this->base.'/'.$source->id)->assertAccepted()->assertJsonPath('data.lifecycle', 'deleted');
    Storage::disk('attachment-test')->assertMissing($source->storage_key);
    $this->travelBack();
});

it('provides a parent deletion purge that removes content after the chat is gone', function (): void {
    $source = uploadChatAttachment($this);
    convertChatAttachment($source);
    $source->refresh();
    $key = $source->metadata['derived']['key'];
    Chat::query()->whereKey($this->chat->id)->delete();

    app(AttachmentService::class)->purge($source);

    expect($source->fresh()->lifecycle)->toBe('deleted');
    Storage::disk('attachment-test')->assertMissing($source->storage_key);
    Storage::disk('attachment-test')->assertMissing($key);
});
