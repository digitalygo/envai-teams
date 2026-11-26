<?php

declare(strict_types=1);

use App\Services\ChatAttachments\AcceptedInputStore;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\Wiki\RawObjectStore;
use App\Services\Wiki\WikiException;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

function prepareAcceptedInputSnapshotMessage($test, string $key, array $ids, string $message = 'Read the attachment'): array
{
    return app(MessagePreparation::class)->prepare([
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'message' => $message,
        'attachment_ids' => $ids,
        'idempotency_key' => $key,
    ]);
}

function acceptedInputContentRequest($test, array $prepared, array $manifest): array
{
    return [
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'content' => [
            'input_id' => $prepared['input_id'],
            'attachment_id' => $manifest['attachment_id'],
            'revision' => $manifest['revision'],
            'sha256' => $manifest['sha256'],
            'bytes' => $manifest['bytes'],
        ],
    ];
}

it('commits the complete snapshot intent before copying outside the transaction', function (): void {
    $source = uploadChatAttachment($this, 'intent-source', 'First original bytes');
    $secondSource = uploadChatAttachment($this, 'intent-second-source', 'Second original bytes');
    $sourceKeys = [$source->storage_key, $secondSource->storage_key];
    $transactionLevel = DB::transactionLevel();
    $realStore = app(RawObjectStore::class);
    $store = Mockery::mock(RawObjectStore::class)->makePartial();
    $store->shouldReceive('copy')->twice()->andReturnUsing(function (string $disk, string $sourceKey, ?string $sourceVersion, string $targetKey, string $sha256, int $bytes, string $mime) use ($realStore, $transactionLevel, $sourceKeys): array {
        $row = DB::table('chat_message_inputs')->where('idempotency_key', 'intent-before-copy')->first();
        expect(DB::transactionLevel())->toBe($transactionLevel);
        expect($row)->not->toBeNull()->and($row->snapshot_state)->toBe('pending')->and($row->private_files)->toBe('[]');
        $plan = json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR);
        expect($plan)->toHaveCount(2)->and(array_column($plan, 'storage_key'))->toContain($targetKey)->and(array_column($plan, 'source_storage_key'))->toBe($sourceKeys);
        expect($sourceKeys)->toContain($sourceKey);

        return $realStore->copy($disk, $sourceKey, $sourceVersion, $targetKey, $sha256, $bytes, $mime);
    });
    app()->instance(RawObjectStore::class, $store);

    $prepared = prepareAcceptedInputSnapshotMessage($this, 'intent-before-copy', [$source->id, $secondSource->id]);
    $row = DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->first();

    expect($row->snapshot_state)->toBe('ready')->and($prepared['accepted'])->toBeFalse();
    expect(json_decode((string) $row->private_files, true, 64, JSON_THROW_ON_ERROR))->toHaveCount(2);
});

it('tracks a copied key after verification failure and resumes idempotently without accepting unfinished bytes', function (): void {
    $source = uploadChatAttachment($this, 'verify-source', 'Verified original');
    $realStore = app(RawObjectStore::class);
    $store = Mockery::mock(RawObjectStore::class)->makePartial();
    $store->shouldReceive('copy')->once()->andReturnUsing(function (string $disk, string $sourceKey, ?string $sourceVersion, string $targetKey, string $sha256, int $bytes, string $mime) use ($realStore): array {
        $realStore->copy($disk, $sourceKey, $sourceVersion, $targetKey, $sha256, $bytes, $mime);
        throw new WikiException('simulated_post_put_verification_failure', 503);
    });
    app()->instance(RawObjectStore::class, $store);
    $body = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read the attachment', 'attachment_ids' => [$source->id], 'idempotency_key' => 'verify-replay'];

    try {
        app(MessagePreparation::class)->prepare($body);
        test()->fail('The interrupted copy was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_input_preparation_pending')->and($error->status)->toBe(503);
    }
    $row = DB::table('chat_message_inputs')->where('idempotency_key', 'verify-replay')->first();
    $immutable = [$row->payload_hash, $row->turn_id, $row->message, $row->prepared_input, $row->manifest];
    $plan = json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR);
    expect($row->snapshot_state)->toBe('pending')->and($row->private_files)->toBe('[]');
    Storage::disk('attachment-test')->assertExists($plan[0]['storage_key']);
    DB::table('chat_message_inputs')->where('id', $row->id)->update(['accepted_at' => now()]);
    $manifest = json_decode((string) $row->manifest, true, 64, JSON_THROW_ON_ERROR)[0];
    $this->withToken('attachment-service')->postJson('/api/v1/internal/chat-attachments/resolve', acceptedInputContentRequest($this, ['input_id' => $row->id], $manifest))->assertNotFound()->assertJsonPath('error.code', 'attachment_input_unavailable');
    DB::table('chat_message_inputs')->where('id', $row->id)->update(['accepted_at' => null]);
    app()->instance(RawObjectStore::class, $realStore);

    $prepared = prepareAcceptedInputSnapshotMessage($this, 'verify-replay', [$source->id]);
    $row = DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->first();
    expect([$row->payload_hash, $row->turn_id, $row->message, $row->prepared_input, $row->manifest])->toBe($immutable);
    expect($row->snapshot_state)->toBe('ready')->and($prepared['input_id'])->toBe($row->id);
    expect(Storage::disk('attachment-test')->allFiles(dirname($plan[0]['storage_key'])))->toBe([$plan[0]['storage_key']]);
});

it('allows only one active copy claim across concurrent idempotent replays', function (): void {
    $source = uploadChatAttachment($this, 'claim-source', 'One private copy');
    $realStore = app(RawObjectStore::class);
    $store = Mockery::mock(RawObjectStore::class)->makePartial();
    $body = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read the attachment', 'attachment_ids' => [$source->id], 'idempotency_key' => 'single-claim'];
    $replayError = null;
    $store->shouldReceive('copy')->once()->andReturnUsing(function (string $disk, string $sourceKey, ?string $sourceVersion, string $targetKey, string $sha256, int $bytes, string $mime) use ($realStore, $body, &$replayError): array {
        try {
            app(MessagePreparation::class)->prepare($body);
        } catch (WikiException $error) {
            $replayError = $error;
        }

        return $realStore->copy($disk, $sourceKey, $sourceVersion, $targetKey, $sha256, $bytes, $mime);
    });
    app()->instance(RawObjectStore::class, $store);

    $first = app(MessagePreparation::class)->prepare($body);
    $replay = app(MessagePreparation::class)->prepare($body);
    $row = DB::table('chat_message_inputs')->where('id', $first['input_id'])->first();
    $plan = json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR);

    expect($replayError)->toBeInstanceOf(WikiException::class)->and($replayError->errorCode)->toBe('attachment_input_preparation_pending')->and($replayError->status)->toBe(503);
    expect($replay['input_id'])->toBe($first['input_id'])->and($row->snapshot_state)->toBe('ready');
    expect(Storage::disk('attachment-test')->allFiles(dirname($plan[0]['storage_key'])))->toBe([$plan[0]['storage_key']]);
});

it('keeps copied bytes tracked when database finalization rolls back', function (): void {
    $source = uploadChatAttachment($this, 'rollback-source', 'Commit recovery bytes');
    $shouldFail = true;
    DB::listen(function (QueryExecuted $query) use (&$shouldFail): void {
        $sql = strtolower($query->sql);
        if ($shouldFail && str_contains($sql, 'update "chat_message_inputs"') && str_contains($sql, '"private_files"') && str_contains($sql, '"snapshot_state"')) {
            $shouldFail = false;
            throw new RuntimeException('Simulated database finalization failure');
        }
    });
    $body = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read the attachment', 'attachment_ids' => [$source->id], 'idempotency_key' => 'rollback-finalization'];

    try {
        app(MessagePreparation::class)->prepare($body);
        test()->fail('The failed finalization was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_input_preparation_pending')->and($error->status)->toBe(503);
    }
    $row = DB::table('chat_message_inputs')->where('idempotency_key', 'rollback-finalization')->first();
    $plan = json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR);
    expect($row->snapshot_state)->toBe('pending')->and($row->private_files)->toBe('[]');
    Storage::disk('attachment-test')->assertExists($plan[0]['storage_key']);

    $prepared = app(MessagePreparation::class)->prepare($body);
    expect($prepared['input_id'])->toBe($row->id)->and(DB::table('chat_message_inputs')->where('id', $row->id)->value('snapshot_state'))->toBe('ready');
});

it('does not accept pending input when its original expires or is withdrawn', function (string $action): void {
    $source = uploadChatAttachment($this, 'source-'.$action, 'Original source must remain authoritative');
    $realStore = app(RawObjectStore::class);
    $store = Mockery::mock(RawObjectStore::class)->makePartial();
    $store->shouldReceive('copy')->once()->andReturnUsing(function (string $disk, string $sourceKey, ?string $sourceVersion, string $targetKey, string $sha256, int $bytes, string $mime) use ($realStore): array {
        $realStore->copy($disk, $sourceKey, $sourceVersion, $targetKey, $sha256, $bytes, $mime);
        throw new RuntimeException('Simulated process interruption after object write');
    });
    app()->instance(RawObjectStore::class, $store);
    $body = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'chat_id' => $this->chat->id, 'message' => 'Read the attachment', 'attachment_ids' => [$source->id], 'idempotency_key' => 'source-'.$action];
    try {
        app(MessagePreparation::class)->prepare($body);
        test()->fail('The pending snapshot was accepted');
    } catch (WikiException $error) {
        expect($error->status)->toBe(503);
    }
    $row = DB::table('chat_message_inputs')->where('idempotency_key', $body['idempotency_key'])->first();
    $plan = json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR);
    app()->instance(RawObjectStore::class, $realStore);
    if ($action === 'expired') {
        $source->update(['expires_at' => now()->subSecond()]);
    } else {
        $this->deleteJson($this->base.'/'.$source->id)->assertAccepted();
    }

    try {
        app(MessagePreparation::class)->prepare($body);
        test()->fail('A pending snapshot used an unavailable original');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_input_preparation_pending')->and($error->status)->toBe(503);
    }
    $row = DB::table('chat_message_inputs')->where('id', $row->id)->first();
    expect($row->snapshot_state)->toBe('pending')->and($row->accepted_at)->toBeNull()->and($row->private_files)->toBe('[]');
    expect(json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR)[0]['source_storage_key'])->toBe($source->storage_key);
    Storage::disk('attachment-test')->assertExists($plan[0]['storage_key']);
})->with(['expired', 'withdrawn']);

it('cleans the planned target after a process interruption before finalization', function (): void {
    config(['chat_attachments.draft_retention_hours' => 1]);
    $source = uploadChatAttachment($this, 'crash-source', 'Interrupted private copy');
    $realStore = app(RawObjectStore::class);
    $store = Mockery::mock(RawObjectStore::class)->makePartial();
    $store->shouldReceive('copy')->once()->andReturnUsing(function (string $disk, string $sourceKey, ?string $sourceVersion, string $targetKey, string $sha256, int $bytes, string $mime) use ($realStore): array {
        $realStore->copy($disk, $sourceKey, $sourceVersion, $targetKey, $sha256, $bytes, $mime);
        throw new RuntimeException('Simulated process interruption after object write');
    });
    app()->instance(RawObjectStore::class, $store);
    try {
        prepareAcceptedInputSnapshotMessage($this, 'crash-pending-input', [$source->id]);
        test()->fail('The interrupted copy was accepted');
    } catch (WikiException $error) {
        expect($error->status)->toBe(503);
    }
    $row = DB::table('chat_message_inputs')->where('idempotency_key', 'crash-pending-input')->first();
    $plan = json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR);
    Storage::disk('attachment-test')->assertExists($plan[0]['storage_key']);
    DB::table('chat_message_inputs')->where('id', $row->id)->update(['created_at' => DB::raw("clock_timestamp() - INTERVAL '2 hours'"), 'updated_at' => DB::raw("clock_timestamp() + INTERVAL '2 days'")]);
    app()->instance(RawObjectStore::class, $realStore);

    $this->artisan('chat-attachments:cleanup')->assertSuccessful();

    expect(DB::table('chat_message_inputs')->where('id', $row->id)->exists())->toBeFalse();
    Storage::disk('attachment-test')->assertMissing($plan[0]['storage_key']);
});

it('defers pending snapshot cleanup while its writer lease is live', function (): void {
    config(['chat_attachments.draft_retention_hours' => 1]);
    $source = uploadChatAttachment($this, 'leased-cleanup-source', 'Snapshot with a live writer');
    $realStore = app(RawObjectStore::class);
    $store = Mockery::mock(RawObjectStore::class)->makePartial();
    $store->shouldReceive('copy')->once()->andReturnUsing(function (string $disk, string $sourceKey, ?string $sourceVersion, string $targetKey, string $sha256, int $bytes, string $mime) use ($realStore): array {
        $realStore->copy($disk, $sourceKey, $sourceVersion, $targetKey, $sha256, $bytes, $mime);
        throw new RuntimeException('Simulated interruption while the lease is live');
    });
    app()->instance(RawObjectStore::class, $store);
    try {
        prepareAcceptedInputSnapshotMessage($this, 'leased-cleanup-input', [$source->id]);
        test()->fail('The interrupted copy was accepted');
    } catch (WikiException $error) {
        expect($error->status)->toBe(503);
    }
    $row = DB::table('chat_message_inputs')->where('idempotency_key', 'leased-cleanup-input')->first();
    $plan = json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR);
    DB::table('chat_message_inputs')->where('id', $row->id)->update(['created_at' => DB::raw("clock_timestamp() - INTERVAL '2 hours'"), 'snapshot_claim_token' => 'live-writer', 'snapshot_lease_expires_at' => DB::raw("clock_timestamp() + INTERVAL '1 minute'")]);
    app()->instance(RawObjectStore::class, $realStore);

    $this->artisan('chat-attachments:cleanup')->assertSuccessful();
    expect(DB::table('chat_message_inputs')->where('id', $row->id)->value('snapshot_state'))->toBe('pending');
    Storage::disk('attachment-test')->assertExists($plan[0]['storage_key']);

    DB::table('chat_message_inputs')->where('id', $row->id)->update(['snapshot_lease_expires_at' => DB::raw("clock_timestamp() - INTERVAL '1 second'")]);
    $this->artisan('chat-attachments:cleanup')->assertSuccessful();
    expect(DB::table('chat_message_inputs')->where('id', $row->id)->exists())->toBeFalse();
    Storage::disk('attachment-test')->assertMissing($plan[0]['storage_key']);
});

it('retains every cleanup obligation when one private object deletion fails', function (): void {
    $firstSource = uploadChatAttachment($this, 'cleanup-first', 'First private object');
    $secondSource = uploadChatAttachment($this, 'cleanup-second', 'Second private object');
    $prepared = prepareAcceptedInputSnapshotMessage($this, 'cleanup-failure-input', [$firstSource->id, $secondSource->id]);
    $row = DB::table('chat_message_inputs')->where('id', $prepared['input_id'])->first();
    $privateFiles = json_decode((string) $row->private_files, true, 64, JSON_THROW_ON_ERROR);
    $failedKey = $privateFiles[0]['storage_key'];
    $remainingKey = $privateFiles[1]['storage_key'];
    DB::table('chat_message_inputs')->where('id', $row->id)->update(['accepted_at' => DB::raw("clock_timestamp() - INTERVAL '2 days'"), 'retention_days' => 1]);
    $realStore = app(RawObjectStore::class);
    $store = Mockery::mock(RawObjectStore::class)->makePartial();
    $deletedKeys = [];
    $store->shouldReceive('deleteAllVersions')->twice()->andReturnUsing(function (string $disk, string $key) use ($realStore, $failedKey, &$deletedKeys): void {
        $deletedKeys[] = $key;
        if ($key === $failedKey) {
            throw new WikiException('original_delete_unconfirmed', 503);
        }
        $realStore->deleteAllVersions($disk, $key);
    });
    app()->instance(RawObjectStore::class, $store);

    $this->artisan('chat-attachments:cleanup')->assertSuccessful();

    $row = DB::table('chat_message_inputs')->where('id', $row->id)->first();
    expect($deletedKeys)->toHaveCount(2)->and($row->snapshot_state)->toBe('deleting');
    expect(json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR))->toHaveCount(2);
    Storage::disk('attachment-test')->assertExists($failedKey);
    Storage::disk('attachment-test')->assertMissing($remainingKey);
    app()->instance(RawObjectStore::class, $realStore);

    $this->artisan('chat-attachments:cleanup')->assertSuccessful();

    expect(DB::table('chat_message_inputs')->where('id', $row->id)->exists())->toBeFalse();
    Storage::disk('attachment-test')->assertMissing($failedKey);
});

it('prunes by captured per-row retention and ignores mutable updated timestamps', function (): void {
    $firstSource = uploadChatAttachment($this, 'prune-first', 'First prune source');
    config(['chat_attachments.retention_days' => 1]);
    $first = prepareAcceptedInputSnapshotMessage($this, 'prune-first-message', [$firstSource->id]);
    $secondSource = uploadChatAttachment($this, 'prune-second', 'Second prune source');
    config(['chat_attachments.retention_days' => 4]);
    $second = prepareAcceptedInputSnapshotMessage($this, 'prune-second-message', [$secondSource->id]);
    $firstRow = DB::table('chat_message_inputs')->where('id', $first['input_id'])->first();
    $secondRow = DB::table('chat_message_inputs')->where('id', $second['input_id'])->first();
    $firstFile = json_decode((string) $firstRow->private_files, true, 64, JSON_THROW_ON_ERROR)[0];
    $secondFile = json_decode((string) $secondRow->private_files, true, 64, JSON_THROW_ON_ERROR)[0];
    DB::table('chat_message_inputs')->whereIn('id', [$first['input_id'], $second['input_id']])->update(['accepted_at' => DB::raw("clock_timestamp() - INTERVAL '2 days'"), 'updated_at' => DB::raw("clock_timestamp() + INTERVAL '7 days'")]);
    config(['chat_attachments.retention_days' => 1]);

    $this->artisan('chat-attachments:cleanup')->assertSuccessful();

    expect(DB::table('chat_message_inputs')->where('id', $first['input_id'])->exists())->toBeFalse();
    expect(DB::table('chat_message_inputs')->where('id', $second['input_id'])->value('snapshot_state'))->toBe('ready');
    Storage::disk('attachment-test')->assertMissing($firstFile['storage_key']);
    Storage::disk('attachment-test')->assertExists($secondFile['storage_key']);
});

it('enforces exact accepted expiry using each input captured retention', function (): void {
    $acceptance = DB::scalar("SELECT clock_timestamp() - INTERVAL '2 days'");
    $firstSource = uploadChatAttachment($this, 'retention-first', 'First retained original');
    config(['chat_attachments.retention_days' => 2]);
    $first = prepareAcceptedInputSnapshotMessage($this, 'retention-first-message', [$firstSource->id]);
    $secondSource = uploadChatAttachment($this, 'retention-second', 'Second retained original');
    config(['chat_attachments.retention_days' => 4]);
    $second = prepareAcceptedInputSnapshotMessage($this, 'retention-second-message', [$secondSource->id]);
    expect((int) DB::table('chat_message_inputs')->where('id', $first['input_id'])->value('retention_days'))->toBe(2);
    expect((int) DB::table('chat_message_inputs')->where('id', $second['input_id'])->value('retention_days'))->toBe(4);
    DB::table('chat_message_inputs')->where('id', $first['input_id'])->update(['accepted_at' => $acceptance]);
    DB::table('chat_message_inputs')->where('id', $second['input_id'])->update(['accepted_at' => $acceptance]);
    $firstManifest = $first['manifest'][0];
    $secondManifest = $second['manifest'][0];
    $firstContent = ['input_id' => $first['input_id'], 'attachment_id' => $firstManifest['attachment_id'], 'revision' => $firstManifest['revision'], 'sha256' => $firstManifest['sha256'], 'bytes' => $firstManifest['bytes']];
    $secondContent = ['input_id' => $second['input_id'], 'attachment_id' => $secondManifest['attachment_id'], 'revision' => $secondManifest['revision'], 'sha256' => $secondManifest['sha256'], 'bytes' => $secondManifest['bytes']];
    $scope = ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'chat_id' => $this->chat->id, 'workspace_id' => $this->workspace->id];
    try {
        app(AcceptedInputStore::class)->read($scope, $firstContent);
        test()->fail('Input remained readable at its exact expiry');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('attachment_input_unavailable');
    }
    expect(app(AcceptedInputStore::class)->read($scope, $secondContent)['data_base64'])->toBe(base64_encode('Second retained original'));
});
