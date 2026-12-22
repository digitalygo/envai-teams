<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use App\Services\Media\MediaClock;
use App\Services\Media\MediaObjectJournal;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;

describe('MediaObjectJournal', function (): void {
    it('reserves a committed pending row with a write token and bounded lease', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();
        [$journal] = app(MediaObjectJournal::class)->reserveOutput('attempt', $request->getKey(), 'local');

        $row = MediaStorageObject::query()->findOrFail($journal->getKey());

        expect($row->delete_state)->toBe(MediaObjectJournal::STATE_PENDING);
        expect($row->write_token)->toBeString()->not->toBeEmpty();
        expect($row->write_expires_at)->not->toBeNull();
        expect($row->write_expires_at->greaterThan(app(MediaClock::class)->now()))->toBeTrue();
    });

    it('only marks written when the pending state, token, and live lease all match', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        [$journal] = app(MediaObjectJournal::class)->reserveOutput('attempt', $request->getKey(), 'local');

        $missingToken = app(MediaObjectJournal::class)->markWritten($journal, 'not-the-token', app(MediaClock::class)->now());
        expect($missingToken)->toBeFalse();

        $marked = app(MediaObjectJournal::class)->markWritten($journal, (string) $journal->write_token, app(MediaClock::class)->now());
        expect($marked)->toBeTrue();

        $row = MediaStorageObject::query()->findOrFail($journal->getKey());
        expect($row->delete_state)->toBe(MediaObjectJournal::STATE_WRITTEN);
        expect($row->write_token)->toBeNull();
        expect($row->written_at)->not->toBeNull();
    });

    it('refuses to mark written after the lease has expired', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        [$journal] = app(MediaObjectJournal::class)->reserveOutput('attempt', $request->getKey(), 'local');

        MediaStorageObject::query()
            ->whereKey($journal->getKey())
            ->update(['write_expires_at' => now()->subMinute()]);

        $marked = app(MediaObjectJournal::class)->markWritten($journal->fresh(), (string) $journal->write_token, app(MediaClock::class)->now());

        expect($marked)->toBeFalse();
    });

    it('refuses to mark written when the linked request no longer exists', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        [$journal] = app(MediaObjectJournal::class)->reserveOutput('attempt', $request->getKey(), 'local');

        $request->delete();

        $marked = app(MediaObjectJournal::class)->markWritten($journal, (string) $journal->write_token, app(MediaClock::class)->now());

        expect($marked)->toBeFalse();
        expect(MediaStorageObject::query()->findOrFail($journal->getKey())->delete_state)->toBe(MediaObjectJournal::STATE_PENDING);
    });

    it('refuses to mark a staged upload written when the upload was purged', function (): void {
        $upload = ImageUploadRecord::factory()->create(['status' => 'uploading']);

        [, $journal] = app(MediaObjectJournal::class)->reserveUpload($upload->project_id, fn () => $upload);

        $upload->delete();

        $marked = app(MediaObjectJournal::class)->markWritten($journal, (string) $journal->write_token, app(MediaClock::class)->now());

        expect($marked)->toBeFalse();
        expect(MediaStorageObject::query()->findOrFail($journal->getKey())->delete_state)->toBe(MediaObjectJournal::STATE_PENDING);
    });

    it('restores the exact missing legacy retry without adopting a replacement locator', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();
        $service = app(MediaObjectJournal::class);
        [$journal] = $service->reserveOutput('attempt', $request->getKey(), 'local');
        $request->delete();
        MediaStorageObject::query()->whereKey($journal->getKey())->delete();
        $service->retainDeleteIntent($journal, 'artifact_compensation_failed');
        $retry = MediaStorageObject::query()->sole();
        expect($retry->getKey())->toBe($journal->getKey())
            ->and($retry->object_key)->toBe($journal->object_key)
            ->and($retry->request_id)->toBe($request->getKey())
            ->and($retry->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING)
            ->and($retry->write_token)->toBeNull()
            ->and($retry->next_attempt_at)->not->toBeNull()
            ->and($retry->send_state)->toBeNull();
        $retry->delete();
        $replacement = $retry->replicate();
        $replacement->send_state = MediaObjectJournal::SEND_UNKNOWN;
        $replacement->save();
        DB::table('pending_media_removals')->insert(['project_id' => $request->project_id, 'media_storage_object_id' => $replacement->getKey()]);
        expect(fn () => $service->retainDeleteIntent($journal, 'duplicate'))->toThrow(RuntimeException::class, 'Media reservation identity mismatch')
            ->and($replacement->fresh()->send_state)->toBe(MediaObjectJournal::SEND_UNKNOWN)
            ->and($replacement->fresh()->last_error_code)->toBe('artifact_compensation_failed')
            ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($replacement->getKey());
    });

    it('rejects a missing parent and never recreates a closed identity on compensation', function (): void {
        config(['envai.media.synthetic_writer_epoch' => true]);
        $request = ImageGenerationRequestRecord::factory()->create();
        DB::table('media_writer_epochs')->insert(['project_id' => $request->project_id, 'covered_from_birth' => true]);
        $service = app(MediaObjectJournal::class);
        $reserve = fn () => $service->reserveOutput('attempt', $request->getKey(), 'local')[0];
        $journal = $reserve();
        $request->delete();
        DB::transaction(function () use ($journal): void {
            DB::table('pending_media_removals')->where('media_storage_object_id', $journal->getKey())->delete();
            $journal->delete();
        });
        config(['envai.media.synthetic_writer_epoch' => false]);
        $service->retainDeleteIntent($journal, 'artifact_compensation_failed');

        expect($reserve)->toThrow(RetentionWindowClosedException::class)
            ->and(MediaStorageObject::query()->count())->toBe(0);
    });

    it('rolls back both references and refuses a nested dispatch or duplicate locator', function (): void {
        $disk = Storage::fake('local');
        config(['envai.media.synthetic_writer_epoch' => true, 'envai.media.synthetic_single_put_disks' => ['local' => $disk]]);
        $request = ImageGenerationRequestRecord::factory()->create();
        DB::table('media_writer_epochs')->insert(['project_id' => $request->project_id, 'covered_from_birth' => true]);
        $service = app(MediaObjectJournal::class);
        $upload = ImageUploadRecord::factory()->create(['project_id' => $request->project_id, 'status' => 'uploading']);
        $reserve = fn () => $service->reserveUpload($request->project_id, fn () => $upload)[1];
        DB::beginTransaction();
        $journal = $reserve();
        expect(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($journal->getKey());
        DB::rollBack();
        expect(DB::table('pending_media_removals')->count())->toBe(0)->and(MediaStorageObject::query()->count())->toBe(0);
        $journal = $reserve();
        expect($reserve)->toThrow(QueryException::class)
            ->and(fn () => $service->put($journal, 'synthetic'))->toThrow(RuntimeException::class, 'Media write not qualified')
            ->and($service->markWritten($journal, $journal->write_token, now()))->toBeFalse()
            ->and($journal->fresh()->send_state)->toBe(MediaObjectJournal::SEND_RESERVED)
            ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($journal->getKey());
        $disk->assertMissing($journal->object_key);
        $migration = require database_path('migrations/2026_12_16_000001_add_pending_media_removals.php');
        expect(fn () => $migration->down())->toThrow(RuntimeException::class, 'Media removal protocol is in use')
            ->and(fn () => DB::transaction(fn () => $journal->delete()))->toThrow(QueryException::class)
            ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($journal->getKey())
            ->and($journal->fresh()->toArray())->not->toHaveKey('send_state');
    });

    it('turns an existing written row into a delete intent and clears any active write lease', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();
        [$journal] = app(MediaObjectJournal::class)->reserveOutput('attempt', $request->getKey(), 'local');
        $service = app(MediaObjectJournal::class);
        expect($service->markWritten($journal, $journal->write_token, now()))->toBeTrue();
        $service->retainDeleteIntent($journal, 'artifact_compensation_failed');

        $row = MediaStorageObject::query()->findOrFail($journal->getKey());

        expect($row->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
        expect($row->write_token)->toBeNull();
        expect($row->write_expires_at)->toBeNull();
        expect($row->last_error_code)->toBe('artifact_compensation_failed');
        expect($row->reclaim_token)->toBeNull();
        expect($row->next_attempt_at)->not->toBeNull();
    });
});
