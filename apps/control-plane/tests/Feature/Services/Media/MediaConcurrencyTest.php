<?php

declare(strict_types=1);

use App\Actions\v1\Image\Generate;
use App\Actions\v1\Image\Upload;
use App\Exceptions\MediaPipelineException;
use App\Jobs\AI\ProcessProviderWebhookEvent;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\ContentCleanupIntent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Models\User;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use App\Services\AI\Lifecycle\ProviderWebhookProcessor;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaClock;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\MediaObjectReclaimer;
use App\Services\Tenancy\ProjectContext;
use Aws\CommandInterface;
use Aws\Exception\AwsException;
use Aws\MockHandler;
use Aws\Result;
use Aws\S3\Exception\S3Exception;
use GuzzleHttp\Psr7\Response;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Database\Events\TransactionCommitted;
use Illuminate\Database\QueryException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;
use League\Flysystem\UnableToWriteFile;
use Psr\Http\Message\RequestInterface;
use Tests\Support\ConcurrentDatabaseWorker;

beforeEach(function (): void {
    $base = config('database.connections.pgsql');

    config([
        'database.connections.pgsql_secondary' => $base,
        'database.connections.pgsql_tertiary' => $base,
    ]);

    DB::purge('pgsql_secondary');
    DB::purge('pgsql_tertiary');

    DB::setDefaultConnection('pgsql_secondary');

    $this->ownedRequestIds = [];
    $this->ownedUploadIds = [];
    $this->ownedAttemptIds = [];
    $this->ownedProviderEventIds = [];
    $this->ownedJournalIds = [];

    $company = Company::factory()->create(['created_by_user_id' => null]);
    $this->mediaProject = Project::factory()->create(['company_id' => $company->getKey()]);
    $this->mediaApiKey = ApiKey::factory()->for($this->mediaProject)->create();
    $this->mediaCompany = $company;
    $this->mediaContext = ProjectContext::forJob(
        (string) $this->mediaProject->getKey(),
        (string) $this->mediaApiKey->getKey(),
        null,
    );
    $this->secondary = DB::connection('pgsql_secondary');
    $this->tertiary = DB::connection('pgsql_tertiary');
});

afterEach(function (): void {
    if (isset($this->secondary)) {
        if (isset($this->syntheticProjectId)) {
            $this->ownedJournalIds = DB::table('pending_media_removals')->where('project_id', $this->syntheticProjectId)->pluck('media_storage_object_id')->all();
            DB::table('pending_media_removals')->where('project_id', $this->syntheticProjectId)->delete();
            DB::table('media_writer_epochs')->where('project_id', $this->syntheticProjectId)->delete();
            DB::table('content_cleanup_intents')->where('project_id', $this->syntheticProjectId)->delete();
            DB::table('image_generation_summaries')->where('project_id', $this->syntheticProjectId)->delete();
            DB::table('image_uploads')->where('project_id', $this->syntheticProjectId)->delete();
            DB::table('image_generation_requests')->where('project_id', $this->syntheticProjectId)->delete();
        }
        if (isset($this->ordinaryS3)) {
            DB::table('content_cleanup_intents')->where('project_id', $this->mediaProject->getKey())->delete();
            DB::table('image_generation_summaries')->where('project_id', $this->mediaProject->getKey())->delete();
            DB::table('image_uploads')->where('project_id', $this->mediaProject->getKey())->delete();
            $this->ownedJournalIds = DB::table('media_storage_objects')->where('disk', 'ordinary-s3')->pluck('id')->all();
        }
        foreach ([
            'media_storage_objects' => $this->ownedJournalIds,
            'image_generation_provider_events' => $this->ownedProviderEventIds,
            'image_generation_attempts' => $this->ownedAttemptIds,
            'image_generation_requests' => $this->ownedRequestIds,
            'image_uploads' => $this->ownedUploadIds,
        ] as $table => $ids) {
            if ($ids !== []) {
                $this->secondary->table($table)->whereIn('id', $ids)->delete();
            }
        }

        if (isset($this->mediaProject)) {
            $this->secondary->table('api_keys')->where('id', $this->mediaApiKey->getKey())->delete();
            $this->secondary->table('projects')->where('id', $this->mediaProject->getKey())->delete();
            $this->secondary->table('companies')->where('id', $this->mediaCompany->getKey())->delete();
        }
    }

    DB::setDefaultConnection('pgsql');
});

function concurrentId(string $prefix): string
{
    return $prefix.'conc'.strtolower(substr((string) Str::ulid(), 4));
}

function assignsTerminalSendState(string $sql, array $bindings): bool
{
    return str_starts_with($sql, 'update "media_storage_objects" set ')
        && str_contains(Str::before($sql, ' where '), '"send_state" = ?')
        && in_array(MediaObjectJournal::SEND_TERMINAL, $bindings, true);
}

function syntheticWriterEpoch(): string
{
    $projectId = test()->syntheticProjectId = test()->mediaProject->getKey();
    $disk = Storage::fake('local');
    config([
        'filesystems.default' => 'local',
        'envai.media.encryption_enabled' => false,
        'envai.media.synthetic_writer_epoch' => true,
        'envai.media.synthetic_single_put_disks' => ['local' => $disk],
    ]);
    DB::table('media_writer_epochs')->insert(['project_id' => $projectId, 'covered_from_birth' => true]);

    return $projectId;
}

function syntheticUpload(): UploadedFile
{
    return UploadedFile::fake()->createWithContent('upload.png', base64_decode(validPngBase64()));
}

function syntheticProjectCut(string $projectId): ContentCleanupIntent
{
    [$intent] = app(ContentCutService::class)->deleteProject(User::factory()->superAdmin()->make(), $projectId);
    $intent->update(['deadline_at' => now()->subMinute()]);
    expect(test()->mediaApiKey->fresh()->revoked_at)->not->toBeNull();

    return $intent;
}

function ordinaryMediaS3(?string $withoutMetadata = null): MockHandler
{
    test()->ordinaryS3 = true;
    $mock = new MockHandler;
    $config = [
        'driver' => 's3',
        'key' => 'test-key',
        'secret' => 'test-secret',
        'region' => 'eu-central-1',
        'bucket' => 'test-artifacts',
        'endpoint' => 'http://127.0.0.1:9',
        'use_path_style_endpoint' => true,
        'visibility' => 'private',
        'retain_visibility' => false,
        'throw' => true,
        'retries' => 3,
        'options' => config('filesystems.disks.s3.options'),
        'handler' => static function (CommandInterface $command, RequestInterface $request) use ($mock, &$withoutMetadata) {
            return $mock($command, $request)->then(static function (Result $result) use ($command, &$withoutMetadata): Result {
                if ($command->getName() === $withoutMetadata) {
                    $withoutMetadata = null;
                    unset($result['@metadata']);
                }

                return $result;
            });
        },
    ];
    config(['filesystems.default' => 'ordinary-s3', 'filesystems.disks.ordinary-s3' => $config, 'envai.media.encryption_enabled' => false]);

    return $mock;
}

it('keeps S3 outside nested upload and generated compensation and refuses duplicate uncertain sends', function (): void {
    $mock = ordinaryMediaS3();
    $mock->append(fn (CommandInterface $command) => new AwsException('timeout', $command, ['connection_error' => true]), new Result([]));
    $request = ImageGenerationRequestRecord::factory()->create(['project_id' => $this->mediaProject->getKey(), 'api_key_id' => $this->mediaApiKey->getKey()]);
    $this->ownedRequestIds[] = $request->getKey();
    $generate = fn () => app(ArtifactStorageService::class)->persistGeneratedImages($request, new ImageGenerationResponseData(
        model: 'test/model', provider: 'replicate', prompt: 'test',
        images: [new GeneratedImageData(providerAssetId: 'asset', mimeType: 'image/png', binaryPayload: base64_decode(validPngBase64()), sourceUrl: null, format: 'png')],
    ), null, $request->expires_at);
    DB::beginTransaction();
    try {
        expect(fn () => app(Upload::class)->handle(syntheticUpload(), $this->mediaContext))->toThrow(MediaPipelineException::class)
            ->and($generate)->toThrow(RuntimeException::class, 'Media write not qualified')
            ->and($mock->count())->toBe(2);
    } finally {
        DB::rollBack();
    }
    expect($generate)->toThrow(UnableToWriteFile::class);
    $journal = MediaStorageObject::query()->where('request_id', $request->getKey())->sole();
    expect($journal->send_state)->toBe(MediaObjectJournal::SEND_UNKNOWN)
        ->and($journal->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING)
        ->and(fn () => app(MediaObjectJournal::class)->put($journal, 'duplicate'))->toThrow(RetentionWindowClosedException::class)
        ->and($mock->count())->toBe(1);
});

it('commits ordinary send authority and drains only a successful single S3 PUT', function (bool $timeout, ?int $putStatus, ?int $deleteStatus): void {
    $mock = ordinaryMediaS3($putStatus === null ? 'PutObject' : ($deleteStatus === null ? 'DeleteObject' : null));
    $unknown = $timeout || $putStatus !== 200;
    $drains = ! $unknown && $deleteStatus === 204;
    $observed = [];
    $mock->append(function (CommandInterface $command, RequestInterface $request) use (&$observed, $timeout, $putStatus) {
        $row = $this->tertiary->table('media_storage_objects')->where('disk', 'ordinary-s3')->sole();
        $observed = [
            DB::transactionLevel(), $command->getName(), $command['@retries'], $command['@http']['allow_redirects'],
            $request->hasHeader('x-amz-acl'), $row->send_state, $row->object_key === $command['Key'],
            $this->tertiary->table('pending_media_removals')->where('media_storage_object_id', $row->id)->exists(),
        ];

        return $timeout ? new AwsException('timeout', $command, ['connection_error' => true]) : new Result(['@metadata' => ['statusCode' => $putStatus]]);
    }, new Result(['@metadata' => ['statusCode' => $deleteStatus]]), new Result(['@metadata' => ['statusCode' => 204]]));
    $upload = fn () => app(Upload::class)->handle(syntheticUpload(), $this->mediaContext);
    if ($unknown) {
        expect($upload)->toThrow(MediaPipelineException::class);
    } else {
        $record = $upload();
        expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
        $record->update(['expires_at' => now()->subMinute()]);
    }
    $row = MediaStorageObject::query()->where('disk', 'ordinary-s3')->sole();
    expect($observed)->toBe([0, 'PutObject', 0, false, false, MediaObjectJournal::SEND_UNKNOWN, true, false])
        ->and($mock->count())->toBe(2)
        ->and($row->send_state)->toBe($unknown ? MediaObjectJournal::SEND_UNKNOWN : MediaObjectJournal::SEND_TERMINAL)
        ->and($row->delete_state)->toBe($unknown ? MediaObjectJournal::STATE_DELETE_PENDING : MediaObjectJournal::STATE_WRITTEN)
        ->and(DB::table('media_writer_epochs')->count())->toBe(0);
    $intent = syntheticProjectCut($this->mediaProject->getKey());
    $cleanup = app(ContentCleanupService::class);
    $reclaimer = app(MediaObjectReclaimer::class);
    expect($cleanup->process($intent->getKey()))->toBeFalse()
        ->and($mock->count())->toBe(2)
        ->and($reclaimer->reclaim())->toBe($drains ? 1 : 0)
        ->and($mock->getLastCommand()->getName())->toBe('DeleteObject')
        ->and($mock->getLastCommand()['Key'])->toBe($row->object_key)
        ->and($mock->getLastCommand()['@retries'])->toBeNull()
        ->and($mock->getLastCommand()['@http']['allow_redirects'])->toBeFalse()
        ->and($mock->count())->toBe(1);
    if (! $drains) {
        expect($row->fresh()->delete_attempts)->toBe(1)->and($row->fresh()->next_attempt_at)->not->toBeNull();
    }
    if ($unknown) {
        $mock->append(fn (CommandInterface $command) => new S3Exception('missing', $command, ['response' => new Response(404)]));
        $row->refresh()->update(['next_attempt_at' => null]);
        expect($reclaimer->reclaim())->toBe(0)
            ->and($row->fresh()->delete_attempts)->toBe(2)
            ->and($row->fresh()->send_state)->toBe(MediaObjectJournal::SEND_UNKNOWN)
            ->and($mock->getLastCommand()->getName())->toBe('DeleteObject')
            ->and($mock->getLastCommand()['Key'])->toBe($row->object_key)
            ->and(Storage::disk('ordinary-s3')->fileExists($row->object_key))->toBeFalse()
            ->and($mock->getLastCommand()->getName())->toBe('HeadObject')
            ->and($row->fresh()->send_state)->toBe(MediaObjectJournal::SEND_UNKNOWN)
            ->and($mock->count())->toBe(0);
    } else {
        if (! $drains) {
            $row->refresh()->update(['next_attempt_at' => null]);
            expect($reclaimer->reclaim())->toBe(1)->and($mock->count())->toBe(0);
        }
        expect($row->fresh())->toBeNull();
    }
    expect($cleanup->process($intent->getKey()))->toBeFalse()
        ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
        ->and($intent->fresh()->finished_at)->toBeNull()
        ->and($intent->fresh()->last_error_code)->toBe('cleanup_media_unconfirmed');
})->with([
    'retryable timeout' => [true, 200, 204],
    'single success' => [false, 200, 204],
    'unexpected put' => [false, 202, 204],
    'missing put metadata' => [false, null, 204],
    'unexpected delete' => [false, 200, 200],
    'missing delete metadata' => [false, 200, null],
]);

it('commits attribution and send authority before upload and gates both purge orders across retries', function (bool $schedulerFirst): void {
    $projectId = syntheticWriterEpoch();
    $observed = false;
    $this->secondary->beforeExecuting(function (string $sql, array $bindings) use (&$observed, $projectId): void {
        if (! assignsTerminalSendState($sql, $bindings)) {
            return;
        }
        $row = $this->tertiary->table('media_storage_objects')->sole();
        $link = $this->tertiary->table('pending_media_removals')->sole();
        expect(DB::transactionLevel())->toBe(0)
            ->and($row->send_state)->toBe(MediaObjectJournal::SEND_UNKNOWN)
            ->and($link->media_storage_object_id)->toBe($row->id)
            ->and($link->project_id)->toBe($projectId);
        $observed = true;
    });
    $upload = app(Upload::class)->handle(syntheticUpload(), $this->mediaContext);
    $row = MediaStorageObject::query()->sole();
    expect($observed)->toBeTrue()->and($row->send_state)->toBe(MediaObjectJournal::SEND_TERMINAL)
        ->and(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    DB::table('image_uploads')->where('id', $upload->getKey())->update(['expires_at' => now()->subSecond()]);
    if ($schedulerFirst) {
        expect(app(GenerationPurgeService::class)->purgeExpiredUploads())->toBe(1)
            ->and(ContentCleanupIntent::query()->count())->toBe(0);
    }
    $intent = syntheticProjectCut($projectId);
    $cleanup = app(ContentCleanupService::class);
    expect($cleanup->process($intent->getKey()))->toBeFalse()
        ->and($upload->fresh())->toBeNull()->and($intent->fresh()->last_error_code)->toBe('cleanup_media_unconfirmed');
    $disk = Storage::disk('local');
    $disk->assertExists($row->object_key);
    config(['envai.media.synthetic_single_put_disks' => []]);
    $reclaimer = app(MediaObjectReclaimer::class);
    expect($reclaimer->reclaim())->toBe(0)->and($row->fresh()->delete_attempts)->toBe(1)
        ->and($row->fresh()->next_attempt_at)->not->toBeNull()->and($cleanup->process($intent->getKey()))->toBeFalse();
    config(['envai.media.synthetic_single_put_disks' => ['local' => $disk]]);
    expect($reclaimer->reclaim())->toBe(0);
    $disk->delete($row->object_key);
    $disk->makeDirectory($row->object_key);
    $row->refresh()->update(['next_attempt_at' => null]);
    expect($reclaimer->reclaim())->toBe(0)->and($row->fresh()->delete_attempts)->toBe(2)
        ->and($cleanup->process($intent->getKey()))->toBeFalse();
    $disk->deleteDirectory($row->object_key);
    $disk->put($row->object_key, 'synthetic');
    $row->refresh()->update(['next_attempt_at' => null]);
    $abort = true;
    DB::listen(function ($query) use (&$abort): void {
        if ($abort && str_starts_with($query->sql, 'delete from "pending_media_removals"')) {
            $abort = false;
            throw new RuntimeException('synthetic rollback');
        }
    });
    expect($reclaimer->reclaim())->toBe(0)->and($abort)->toBeFalse()
        ->and($this->tertiary->table('pending_media_removals')->sole()->media_storage_object_id)->toBe($row->getKey())
        ->and($row->fresh()->reclaim_token)->not->toBeNull();
    $disk->assertMissing($row->object_key);
    $row->refresh()->update(['reclaim_expires_at' => now()->subMinute()]);
    expect($reclaimer->reclaim())->toBe(1)->and($reclaimer->reclaim())->toBe(0)
        ->and(DB::table('pending_media_removals')->count())->toBe(0)->and($row->fresh())->toBeNull()
        ->and($cleanup->process($intent->getKey()))->toBeTrue();
    app(MediaObjectJournal::class)->retainDeleteIntent($row, 'duplicate');
    expect(MediaStorageObject::query()->count())->toBe(0);
})->with(['scheduler first' => true, 'project first' => false]);

it('keeps lost staging parents attributable through premature absence, late commits and terminal replies', function (bool $lostReply): void {
    $projectId = syntheticWriterEpoch();
    $reclaimer = app(MediaObjectReclaimer::class);
    $observed = false;
    $this->secondary->beforeExecuting(function (string $sql, array $bindings) use ($lostReply, $reclaimer, &$observed): void {
        if (! assignsTerminalSendState($sql, $bindings)) {
            return;
        }
        $row = $this->tertiary->table('media_storage_objects')->sole();
        $this->tertiary->table('image_uploads')->where('id', $row->scope_id)->delete();
        $this->tertiary->table('media_storage_objects')->where('id', $row->id)->update(['write_expires_at' => now()->subHour()]);
        expect($reclaimer->reclaim())->toBe(0);
        Storage::disk('local')->assertMissing($row->object_key);
        $observed = true;
        if ($lostReply) {
            throw new RuntimeException('synthetic timeout');
        }
    });
    expect(fn () => app(Upload::class)->handle(syntheticUpload(), $this->mediaContext))->toThrow(MediaPipelineException::class);
    $row = MediaStorageObject::query()->sole();
    expect($observed)->toBeTrue()
        ->and($row->send_state)->toBe($lostReply ? MediaObjectJournal::SEND_UNKNOWN : MediaObjectJournal::SEND_TERMINAL)
        ->and($row->written_at)->toBeNull()->and($row->delete_attempts)->toBe(1)
        ->and(DB::table('image_uploads')->count())->toBe(0);
    $intent = syntheticProjectCut($projectId);
    $cleanup = app(ContentCleanupService::class);
    expect($cleanup->process($intent->getKey()))->toBeFalse();
    if ($lostReply) {
        Storage::disk('local')->put($row->object_key, 'late');
    }
    $row->update(['next_attempt_at' => null]);
    expect($reclaimer->reclaim())->toBe($lostReply ? 0 : 1)
        ->and($cleanup->process($intent->getKey()))->toBe(! $lostReply)
        ->and(DB::table('pending_media_removals')->count())->toBe($lostReply ? 1 : 0);
    Storage::disk('local')->assertMissing($row->object_key);
    if ($lostReply) {
        expect($row->fresh()->delete_attempts)->toBe(2)->and($row->fresh()->next_attempt_at)->not->toBeNull();
    }
})->with(['lost terminal proof' => true, 'late terminal proof' => false]);

it('never mistakes a crash at send authorization or a retry capable disk for a closed writer', function (): void {
    $projectId = syntheticWriterEpoch();
    $request = ImageGenerationRequestRecord::factory()->create(['project_id' => $projectId, 'api_key_id' => $this->mediaApiKey->getKey()]);
    $writer = app(MediaObjectJournal::class);
    [$row] = $writer->reserveOutput('attempt', $request->getKey(), 'local');
    $disk = Storage::disk('local');
    $unqualified = Mockery::mock(Filesystem::class);
    $unqualified->shouldNotReceive('put');
    Storage::set('local', $unqualified);
    config(['envai.media.synthetic_single_put_disks' => ['local' => $unqualified]]);
    expect(fn () => $writer->put($row, 'blocked'))->toThrow(RuntimeException::class, 'Media write not qualified');
    Storage::set('local', $disk);
    config(['envai.media.synthetic_single_put_disks' => ['local' => $disk]]);
    $crash = true;
    Event::listen(TransactionCommitted::class, function (TransactionCommitted $event) use (&$crash): void {
        if ($crash && $event->connection === $this->secondary) {
            $crash = false;
            throw new RuntimeException('synthetic process loss');
        }
    });
    expect(fn () => $writer->put($row, 'never delivered'))->toThrow(RuntimeException::class, 'synthetic process loss')
        ->and($this->tertiary->table('media_storage_objects')->sole()->send_state)->toBe(MediaObjectJournal::SEND_UNKNOWN)
        ->and(fn () => $writer->put($row, 'retry'))->toThrow(RetentionWindowClosedException::class);
    $disk->assertMissing($row->object_key);
    $request->delete();
    $row->update(['write_expires_at' => now()->subHour()]);
    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0)
        ->and($row->fresh()->delete_attempts)->toBe(1)
        ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($row->getKey());
});

it('rejects generated reservations and sends behind the company and project cut and closes only a never-authorized claim', function (): void {
    $projectId = syntheticWriterEpoch();
    $request = ImageGenerationRequestRecord::factory()->create(['project_id' => $projectId, 'api_key_id' => $this->mediaApiKey->getKey()]);
    $journal = app(MediaObjectJournal::class);
    $reserve = fn () => $journal->reserveOutput('attempt', $request->getKey(), 'local')[0];
    $row = $reserve();
    $this->secondary->statement('SET lock_timeout = 200');
    $this->tertiary->beginTransaction();
    try {
        $this->tertiary->table('companies')->where('id', $this->mediaCompany->getKey())->lockForUpdate()->first();
        expect(fn () => $journal->put($row, 'blocked'))->toThrow(QueryException::class)
            ->and(fn () => app(Upload::class)->handle(syntheticUpload(), $this->mediaContext))->toThrow(QueryException::class);
    } finally {
        $this->tertiary->rollBack();
        $this->secondary->statement('SET lock_timeout = 0');
    }
    config(['envai.media.synthetic_writer_epoch' => false]);
    expect(fn () => $journal->put($row, 'blocked'))->toThrow(RetentionWindowClosedException::class);
    config(['envai.media.synthetic_writer_epoch' => true]);
    syntheticProjectCut($projectId);
    expect($reserve)->toThrow(RetentionWindowClosedException::class)
        ->and(fn () => $journal->put($row, 'blocked'))->toThrow(RetentionWindowClosedException::class)
        ->and($row->fresh()->send_state)->toBe(MediaObjectJournal::SEND_RESERVED);
    $request->delete();
    $journal->retainDeleteIntent($row, 'aborted');
    $reclaimer = app(MediaObjectReclaimer::class);
    $claim = new ReflectionMethod($reclaimer, 'claim');
    $finish = new ReflectionMethod($reclaimer, 'finalize');
    [$old, $oldToken, $oldProject] = $claim->invoke($reclaimer, $row->getKey());
    $this->tertiary->table('media_storage_objects')->where('id', $row->getKey())->update(['reclaim_expires_at' => now()->subMinute()]);
    [$fresh, $newToken, $newProject] = $claim->invoke($reclaimer, $row->getKey());
    expect($oldProject)->toBe($projectId)->and($newProject)->toBe($projectId)
        ->and($finish->invoke($reclaimer, $old, $oldToken, true, $oldProject))->toBeFalse()
        ->and(DB::table('pending_media_removals')->count())->toBe(1)
        ->and($finish->invoke($reclaimer, $fresh, $newToken, true, $newProject))->toBeTrue()
        ->and($finish->invoke($reclaimer, $fresh, $newToken, true, $newProject))->toBeFalse();
    Storage::disk('local')->assertMissing($row->object_key);
});

it('reserves generated output with its live project and never reopens a locator during duplicate compensation', function (): void {
    $projectId = syntheticWriterEpoch();
    $request = ImageGenerationRequestRecord::factory()->create(['project_id' => $projectId, 'api_key_id' => $this->mediaApiKey->getKey()]);
    $storage = app(ArtifactStorageService::class);
    $files = $storage->persistGeneratedImages($request, new ImageGenerationResponseData(
        model: 'test/model', provider: 'replicate', prompt: 'test',
        images: [new GeneratedImageData(providerAssetId: 'asset', mimeType: 'image/png', binaryPayload: base64_decode(validPngBase64()), sourceUrl: null, format: 'png')],
    ), null, $request->expires_at);
    $row = MediaStorageObject::query()->sole();
    expect(DB::table('pending_media_removals')->sole()->project_id)->toBe($projectId)
        ->and($row->send_state)->toBe(MediaObjectJournal::SEND_TERMINAL)
        ->and(fn () => app(MediaObjectJournal::class)->put($row, 'duplicate'))->toThrow(RetentionWindowClosedException::class);
    $storage->deleteStored($files);
    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);
    $request->delete();
    expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(1);
    $storage->deleteStored($files);
    expect(MediaStorageObject::query()->count())->toBe(0)->and(DB::table('pending_media_removals')->count())->toBe(0);
});

it('keeps the webhook event unique across two independent connections', function (): void {
    $requestId = concurrentId('igr_');
    $attemptId = concurrentId('iga_');
    $firstEventId = concurrentId('ipe_');
    $secondEventId = concurrentId('ipe_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedAttemptIds[] = $attemptId;
    $this->ownedProviderEventIds[] = $firstEventId;
    $this->ownedProviderEventIds[] = $secondEventId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'test/model',
        'status' => 'processing',
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('image_generation_attempts')->insert([
        'id' => $attemptId,
        'request_id' => $requestId,
        'attempt_number' => 1,
        'status' => 'processing',
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $row = [
        'request_id' => $requestId,
        'attempt_id' => $attemptId,
        'provider' => 'replicate',
        'event_kind' => 'webhook',
        'payload_hash' => 'conc-hash',
        'status' => 'processing',
        'created_at' => now(),
        'updated_at' => now(),
    ];

    $this->secondary->table('image_generation_provider_events')->insert($row + ['id' => $firstEventId]);

    $threw = false;

    try {
        $this->tertiary->table('image_generation_provider_events')->insert($row + ['id' => $secondEventId]);
    } catch (QueryException) {
        $threw = true;
    }

    expect($threw)->toBeTrue();
    expect($this->tertiary->table('image_generation_provider_events')->where('payload_hash', 'conc-hash')->count())->toBe(1);
});

it('serializes the journal write against the reclaimer CAS with two connections', function (): void {
    $requestId = concurrentId('igr_');
    $journalId = concurrentId('mso_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedJournalIds[] = $journalId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'test/model',
        'status' => 'succeeded',
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'generated_output',
        'scope_id' => $requestId,
        'request_id' => $requestId,
        'disk' => 'local',
        'object_key' => 'conc/'.$journalId.'.png',
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'writer-token',
        'write_expires_at' => now()->addMinutes(5),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $journal = app(MediaObjectJournal::class);
    $stored = MediaStorageObject::query()->findOrFail($journalId);

    expect($journal->markWritten($stored, 'wrong-token', app(MediaClock::class)->now()))->toBeFalse();

    $this->secondary->table('media_storage_objects')->where('id', $journalId)->update([
        'delete_state' => MediaObjectJournal::STATE_DELETE_PENDING,
        'write_token' => null,
        'write_expires_at' => null,
        'reclaim_token' => 'reclaimer-token',
        'reclaim_expires_at' => now()->addMinutes(2),
        'delete_attempts' => 1,
        'updated_at' => now(),
    ]);

    expect($journal->markWritten($stored->fresh(), 'writer-token', app(MediaClock::class)->now()))->toBeFalse();
    expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->value('delete_state'))
        ->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
});

it('does not purge an upload bound before the purge runs', function (): void {
    $requestId = concurrentId('igr_');
    $uploadId = concurrentId('upl_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedUploadIds[] = $uploadId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'test/model',
        'status' => 'accepted',
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'ready',
        'disk' => 'local',
        'file_path' => 'conc/'.$uploadId.'.png',
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now()->subHours(3),
        'updated_at' => now()->subHours(3),
        'expires_at' => now()->subHour(),
        'request_id' => null,
    ]);

    $this->secondary->table('image_uploads')->where('id', $uploadId)->update([
        'request_id' => $requestId,
        'bound_at' => now(),
    ]);

    app(GenerationPurgeService::class)->purgeExpiredUploads();

    expect($this->tertiary->table('image_uploads')->where('id', $uploadId)->exists())->toBeTrue();
    expect($this->tertiary->table('image_uploads')->where('id', $uploadId)->value('request_id'))->toBe($requestId);
});

it('cannot bind an upload purged before the binding runs', function (): void {
    $uploadId = concurrentId('upl_');
    $this->ownedUploadIds[] = $uploadId;

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'ready',
        'disk' => 'local',
        'file_path' => 'conc/'.$uploadId.'.png',
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now()->subHours(3),
        'updated_at' => now()->subHours(3),
        'expires_at' => now()->subHour(),
        'request_id' => null,
    ]);

    $purged = app(GenerationPurgeService::class)->purgeExpiredUploads();

    expect($purged)->toBeGreaterThanOrEqual(1);
    expect($this->tertiary->table('image_uploads')->where('id', $uploadId)->exists())->toBeFalse();
});

it('fails publication and reclaims the tracked object when the parent is purged during an active write lease', function (): void {
    Storage::fake('local');

    $uploadId = concurrentId('upl_');
    $journalId = concurrentId('mso_');
    $this->ownedUploadIds[] = $uploadId;
    $this->ownedJournalIds[] = $journalId;
    $objectKey = 'conc/'.$journalId.'.enc';

    Storage::disk('local')->put($objectKey, 'ciphertext');

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'uploading',
        'disk' => 'local',
        'file_path' => $objectKey,
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHour(),
        'request_id' => null,
    ]);

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'staged_upload',
        'scope_id' => $uploadId,
        'request_id' => null,
        'disk' => 'local',
        'object_key' => $objectKey,
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'writer-token',
        'write_expires_at' => now()->addMinutes(5),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $this->secondary->table('image_uploads')->where('id', $uploadId)->delete();

    $journal = app(MediaObjectJournal::class);
    $stored = MediaStorageObject::query()->findOrFail($journalId);

    expect($journal->markWritten($stored, 'writer-token', app(MediaClock::class)->now()))->toBeFalse();
    expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->value('delete_state'))
        ->toBe(MediaObjectJournal::STATE_PENDING);

    config()->set('envai.media.journal_pending_grace_seconds', 0);

    $this->secondary->table('media_storage_objects')->where('id', $journalId)->update([
        'write_expires_at' => now()->subMinute(),
        'updated_at' => now(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim(10))->toBe(1);
    expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->exists())->toBeFalse();
    Storage::disk('local')->assertMissing($objectKey);
});

it('does not drop a due journal row while another connection holds its row lock', function (): void {
    $journalId = concurrentId('mso_');
    $this->ownedJournalIds[] = $journalId;

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'generated_output',
        'scope_id' => 'iga_'.substr($journalId, 4),
        'request_id' => null,
        'disk' => 'local',
        'object_key' => 'conc/'.$journalId.'.enc',
        'delete_state' => MediaObjectJournal::STATE_PENDING,
        'write_token' => 'writer-token',
        'write_expires_at' => now()->subHours(2),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $this->tertiary->beginTransaction();

    try {
        $locked = $this->tertiary->table('media_storage_objects')->where('id', $journalId)->lockForUpdate()->first();
        expect($locked)->not->toBeNull();

        $reclaimed = app(MediaObjectReclaimer::class)->reclaim(10);
        expect($reclaimed)->toBe(0);
        expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->exists())->toBeTrue();
    } finally {
        $this->tertiary->commit();
    }

    $reclaimed = app(MediaObjectReclaimer::class)->reclaim(10);
    expect($reclaimed)->toBe(1);
    expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->exists())->toBeFalse();
});

it('makes the reclaimer take the upload lock before the journal and keep the object once the parent turns active', function (): void {
    Storage::fake('local');

    $requestId = concurrentId('igr_');
    $uploadId = concurrentId('upl_');
    $journalId = concurrentId('mso_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedUploadIds[] = $uploadId;
    $this->ownedJournalIds[] = $journalId;
    $objectKey = 'conc/'.$journalId.'.enc';

    Storage::disk('local')->put($objectKey, 'ciphertext');

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'ready',
        'disk' => 'local',
        'file_path' => $objectKey,
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now()->subHours(3),
        'updated_at' => now()->subHours(3),
        'expires_at' => now()->subMinute(),
        'request_id' => null,
    ]);

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'staged_upload',
        'scope_id' => $uploadId,
        'request_id' => null,
        'disk' => 'local',
        'object_key' => $objectKey,
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'write_token' => null,
        'write_expires_at' => null,
        'written_at' => now()->subHour(),
        'created_at' => now()->subHour(),
        'updated_at' => now()->subHour(),
    ]);

    $this->tertiary->beginTransaction();

    try {
        $this->tertiary->table('image_uploads')->where('id', $uploadId)->lockForUpdate()->first();

        $this->tertiary->table('image_generation_requests')->insert([
            'id' => $requestId,
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'model' => 'test/model',
            'status' => 'accepted',
            'created_at' => now(),
            'updated_at' => now(),
            'expires_at' => now()->addHours(2),
        ]);

        $this->tertiary->table('image_uploads')->where('id', $uploadId)->update([
            'request_id' => $requestId,
            'bound_at' => now(),
        ]);

        $this->tertiary->table('media_storage_objects')->where('id', $journalId)->update([
            'request_id' => $requestId,
            'updated_at' => now(),
        ]);

        $this->secondary->statement('SET lock_timeout = 200');

        expect(app(MediaObjectReclaimer::class)->reclaim(10))->toBe(0);
        expect($this->tertiary->table('media_storage_objects')->where('id', $journalId)->value('delete_state'))
            ->toBe(MediaObjectJournal::STATE_WRITTEN);

        $this->tertiary->commit();
    } finally {
        if ($this->tertiary->transactionLevel() > 0) {
            $this->tertiary->rollBack();
        }

        $this->secondary->statement('SET lock_timeout = 0');
    }

    expect(app(MediaObjectReclaimer::class)->reclaim(10))->toBe(0);

    $journal = $this->tertiary->table('media_storage_objects')->where('id', $journalId)->first();

    expect($journal)->not->toBeNull();
    expect($journal->request_id)->toBe($requestId);
    expect($journal->delete_state)->toBe(MediaObjectJournal::STATE_WRITTEN);
    expect($this->tertiary->table('image_uploads')->where('id', $uploadId)->value('request_id'))->toBe($requestId);
    Storage::disk('local')->assertExists($objectKey);
});

it('rejects generation admission after the reclaimer claims and removes the expired upload journal', function (): void {
    Storage::fake('local');
    Bus::fake();

    $uploadId = concurrentId('upl_');
    $journalId = concurrentId('mso_');
    $this->ownedUploadIds[] = $uploadId;
    $this->ownedJournalIds[] = $journalId;
    $objectKey = 'conc/'.$journalId.'.enc';

    Storage::disk('local')->put($objectKey, 'ciphertext');

    $this->secondary->table('image_uploads')->insert([
        'id' => $uploadId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => 'ready',
        'disk' => 'local',
        'file_path' => $objectKey,
        'mime_type' => 'image/png',
        'original_filename' => 'conc.png',
        'size' => 10,
        'created_at' => now()->subHours(3),
        'updated_at' => now()->subHours(3),
        'expires_at' => now()->subMinute(),
        'request_id' => null,
    ]);

    $this->secondary->table('media_storage_objects')->insert([
        'id' => $journalId,
        'object_kind' => 'staged_upload',
        'scope_id' => $uploadId,
        'request_id' => null,
        'disk' => 'local',
        'object_key' => $objectKey,
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'write_token' => null,
        'write_expires_at' => null,
        'written_at' => now()->subHour(),
        'created_at' => now()->subHour(),
        'updated_at' => now()->subHour(),
    ]);

    expect(app(MediaObjectReclaimer::class)->reclaim(10))->toBe(1);
    expect($this->secondary->table('media_storage_objects')->where('id', $journalId)->exists())->toBeFalse();
    Storage::disk('local')->assertMissing($objectKey);

    $dto = new ImageGenerationRequestData(
        model: 'prunaai/p-image-edit',
        prompt: 'Edit this image',
        webhookUrl: 'https://example.com/webhook',
    );

    $payload = [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit this image',
        'webhook_url' => 'https://example.com/webhook',
        'input_images' => [['type' => 'upload_id', 'payload' => $uploadId]],
    ];

    expect(fn () => app(Generate::class)->handle($dto, $payload, $this->mediaContext))
        ->toThrow(ValidationException::class);

    Bus::assertNotDispatched(SubmitSynchronousImageGeneration::class);
    expect($this->secondary->table('image_generation_requests')->where('id', 'like', 'igr_conc%')->count())->toBe(0);
    expect($this->secondary->table('image_uploads')->where('id', $uploadId)->value('request_id'))->toBeNull();
});

it('serializes ProcessProviderWebhookEvent claims across two independent connections', function (): void {
    $requestId = concurrentId('igr_');
    $attemptId = concurrentId('iga_');
    $eventId = concurrentId('ipe_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedAttemptIds[] = $attemptId;
    $this->ownedProviderEventIds[] = $eventId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'google/nano-banana-2',
        'provider' => 'replicate',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'status' => 'processing',
        'current_attempt_id' => $attemptId,
        'submitted_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('image_generation_attempts')->insert([
        'id' => $attemptId,
        'request_id' => $requestId,
        'attempt_number' => 1,
        'provider' => 'replicate',
        'model' => 'replicate/google/nano-banana-2',
        'canonical_model' => 'google/nano-banana-2',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'status' => 'submitted',
        'submitted_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $this->secondary->table('image_generation_provider_events')->insert([
        'id' => $eventId,
        'request_id' => $requestId,
        'attempt_id' => $attemptId,
        'provider' => 'replicate',
        'event_kind' => 'webhook',
        'payload_hash' => 'conc-claim-hash',
        'payload' => json_encode(['id' => 'job-conc', 'status' => 'failed', 'error' => 'boom'], JSON_THROW_ON_ERROR),
        'status' => 'queued',
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    DB::setDefaultConnection('pgsql_secondary');
    (new ProcessProviderWebhookEvent($eventId))->handle(app(ProviderWebhookProcessor::class));

    DB::setDefaultConnection('pgsql_tertiary');
    (new ProcessProviderWebhookEvent($eventId))->handle(app(ProviderWebhookProcessor::class));

    expect($this->tertiary->table('image_generation_provider_events')->where('id', $eventId)->value('status'))->toBe('accepted')
        ->and($this->tertiary->table('image_generation_requests')->where('id', $requestId)->value('status'))->toBe('failed')
        ->and($this->tertiary->table('media_billing_aggregates')->where('project_id', (string) $this->mediaProject->getKey())->where('api_key_id', (string) $this->mediaApiKey->getKey())->value('unknown_observations'))->toBe(1);

    $this->secondary->table('media_billing_aggregates')
        ->where('project_id', (string) $this->mediaProject->getKey())
        ->where('api_key_id', (string) $this->mediaApiKey->getKey())
        ->delete();
});

it('claims a webhook in top-down order without deadlocking a callback that holds the request lock', function (): void {
    $requestId = concurrentId('igr_');
    $attemptId = concurrentId('iga_');
    $eventId = concurrentId('ipe_');
    $this->ownedRequestIds[] = $requestId;
    $this->ownedAttemptIds[] = $attemptId;
    $this->ownedProviderEventIds[] = $eventId;

    $this->secondary->table('image_generation_requests')->insert([
        'id' => $requestId,
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'model' => 'google/nano-banana-2',
        'provider' => 'replicate',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'status' => 'processing',
        'current_attempt_id' => $attemptId,
        'submitted_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
        'expires_at' => now()->addHours(2),
    ]);

    $this->secondary->table('image_generation_attempts')->insert([
        'id' => $attemptId,
        'request_id' => $requestId,
        'attempt_number' => 1,
        'provider' => 'replicate',
        'model' => 'replicate/google/nano-banana-2',
        'canonical_model' => 'google/nano-banana-2',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'status' => 'submitted',
        'submitted_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $this->secondary->table('image_generation_provider_events')->insert([
        'id' => $eventId,
        'request_id' => $requestId,
        'attempt_id' => $attemptId,
        'provider' => 'replicate',
        'event_kind' => 'webhook',
        'payload_hash' => 'conc-lock-order-hash',
        'payload' => json_encode(['id' => 'job-conc-lock', 'status' => 'failed', 'error' => 'boom'], JSON_THROW_ON_ERROR),
        'status' => 'queued',
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $workers = [];

    try {
        $this->tertiary->beginTransaction();
        $lockedRequest = $this->tertiary->table('image_generation_requests')->where('id', $requestId)->lockForUpdate()->first();
        expect($lockedRequest)->not->toBeNull();

        $worker = ConcurrentDatabaseWorker::start([
            'operation' => 'webhook-claim',
            'event_id' => $eventId,
        ]);
        $workers[] = $worker;
        ConcurrentDatabaseWorker::waitForLockWaiters([$worker]);

        $lockedAttempt = $this->tertiary->table('image_generation_attempts')->where('id', $attemptId)->lockForUpdate()->first();
        $lockedEvent = $this->tertiary->table('image_generation_provider_events')->where('id', $eventId)->lockForUpdate()->first();

        expect($lockedAttempt)->not->toBeNull()
            ->and($lockedEvent)->not->toBeNull();

        $this->tertiary->commit();
        $worker->wait();

        expect($worker->exitCode())->toBe(0)
            ->and($worker->result())->toBe('success')
            ->and($this->tertiary->table('image_generation_provider_events')->where('id', $eventId)->value('status'))->toBe('accepted')
            ->and($this->tertiary->table('image_generation_requests')->where('id', $requestId)->value('status'))->toBe('failed');
    } finally {
        foreach ($workers as $worker) {
            $worker->cleanup();
        }

        if ($this->tertiary->transactionLevel() > 0) {
            $this->tertiary->rollBack();
        }

        $this->secondary->table('media_billing_aggregates')
            ->where('project_id', (string) $this->mediaProject->getKey())
            ->where('api_key_id', (string) $this->mediaApiKey->getKey())
            ->delete();
    }
});
