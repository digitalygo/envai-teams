<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Services\Media\MediaClock;
use App\Services\Media\MediaObjectJournal;

describe('MediaObjectJournal', function (): void {
    it('reserves a committed pending row with a write token and bounded lease', function (): void {
        $journal = app(MediaObjectJournal::class)->reserve(
            'generated_output',
            'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'local',
            'media/v1/local/generations/igr/attempts/iga/outputs/art.enc',
        );

        $row = MediaStorageObject::query()->findOrFail($journal->getKey());

        expect($row->delete_state)->toBe(MediaObjectJournal::STATE_PENDING);
        expect($row->write_token)->toBeString()->not->toBeEmpty();
        expect($row->write_expires_at)->not->toBeNull();
        expect($row->write_expires_at->greaterThan(app(MediaClock::class)->now()))->toBeTrue();
    });

    it('only marks written when the pending state, token, and live lease all match', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        $journal = app(MediaObjectJournal::class)->reserve(
            'generated_output',
            'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            (string) $request->getKey(),
            'local',
            'media/v1/local/generated/object.enc',
        );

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

        $journal = app(MediaObjectJournal::class)->reserve(
            'generated_output',
            'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            (string) $request->getKey(),
            'local',
            'media/v1/local/generated/object.enc',
        );

        MediaStorageObject::query()
            ->whereKey($journal->getKey())
            ->update(['write_expires_at' => now()->subMinute()]);

        $marked = app(MediaObjectJournal::class)->markWritten($journal->fresh(), (string) $journal->write_token, app(MediaClock::class)->now());

        expect($marked)->toBeFalse();
    });

    it('refuses to mark written when the linked request no longer exists', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        $journal = app(MediaObjectJournal::class)->reserve(
            'generated_output',
            'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            (string) $request->getKey(),
            'local',
            'media/v1/local/generated/gone.enc',
        );

        $request->delete();

        $marked = app(MediaObjectJournal::class)->markWritten($journal, (string) $journal->write_token, app(MediaClock::class)->now());

        expect($marked)->toBeFalse();
        expect(MediaStorageObject::query()->findOrFail($journal->getKey())->delete_state)->toBe(MediaObjectJournal::STATE_PENDING);
    });

    it('refuses to mark a staged upload written when the upload was purged', function (): void {
        $upload = ImageUploadRecord::factory()->create(['status' => 'uploading']);

        $journal = app(MediaObjectJournal::class)->reserve(
            'staged_upload',
            (string) $upload->getKey(),
            null,
            'local',
            'media/v1/local/uploads/purged.enc',
        );

        $upload->delete();

        $marked = app(MediaObjectJournal::class)->markWritten($journal, (string) $journal->write_token, app(MediaClock::class)->now());

        expect($marked)->toBeFalse();
        expect(MediaStorageObject::query()->findOrFail($journal->getKey())->delete_state)->toBe(MediaObjectJournal::STATE_PENDING);
    });

    it('recreates a content-free delete intent when the journal row is missing', function (): void {
        app(MediaObjectJournal::class)->retainDeleteIntent(
            'staged_upload',
            'upl_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            null,
            'local',
            'media/v1/local/uploads/missing.enc',
            'upload_compensation_failed',
        );

        $row = MediaStorageObject::query()->where('object_key', 'media/v1/local/uploads/missing.enc')->firstOrFail();

        expect($row->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
        expect($row->write_token)->toBeNull();
        expect($row->reclaim_token)->toBeNull();
        expect($row->last_error_code)->toBe('upload_compensation_failed');
        expect($row->next_attempt_at)->not->toBeNull();
    });

    it('turns an existing written row into a delete intent and clears any active write lease', function (): void {
        $journal = app(MediaObjectJournal::class)->reserve(
            'generated_output',
            'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'local',
            'media/v1/local/generated/object.enc',
        );

        app(MediaObjectJournal::class)->retainDeleteIntent(
            'generated_output',
            'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            'local',
            'media/v1/local/generated/object.enc',
            'artifact_compensation_failed',
        );

        $row = MediaStorageObject::query()->findOrFail($journal->getKey());

        expect($row->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING);
        expect($row->write_token)->toBeNull();
        expect($row->write_expires_at)->toBeNull();
        expect($row->last_error_code)->toBe('artifact_compensation_failed');
    });
});
