<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use Illuminate\Database\Eloquent\SoftDeletes;
use Illuminate\Support\Str;

describe('MediaStorageObject', function (): void {
    it('uses the media_storage_objects table', function (): void {
        expect((new MediaStorageObject)->getTable())->toBe('media_storage_objects');
    });

    it('uses a 30 character mso_ prefixed primary key', function (): void {
        $object = new MediaStorageObject;
        $object->object_kind = 'upload';
        $object->scope_id = 'igr_scope';
        $object->disk = 's3';
        $object->object_key = 'generated/key.png';
        $object->delete_state = 'pending';
        $object->save();

        $id = $object->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('mso_');
        expect($id)->toHaveLength(30);
        expect(Str::isUlid(substr($id, 4)))->toBeTrue();
    });

    it('mass assigns only the journal attributes', function (): void {
        $object = new MediaStorageObject([
            'object_kind' => 'upload',
            'scope_id' => 'igr_scope',
            'request_id' => 'igr_scope',
            'disk' => 's3',
            'object_key' => 'uploads/key.png',
            'delete_state' => 'pending',
            'written_at' => now(),
            'delete_attempts' => 4,
            'last_attempt_at' => now(),
            'next_attempt_at' => now(),
            'last_error_code' => 'AccessDenied',
        ]);

        expect($object->object_kind)->toBe('upload');
        expect($object->scope_id)->toBe('igr_scope');
        expect($object->request_id)->toBe('igr_scope');
        expect($object->disk)->toBe('s3');
        expect($object->object_key)->toBe('uploads/key.png');
        expect($object->delete_state)->toBe('pending');
        expect($object->written_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($object->delete_attempts)->toBe(4);
        expect($object->last_attempt_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($object->next_attempt_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($object->last_error_code)->toBe('AccessDenied');
    });

    it('casts the journal timestamps and delete attempts', function (): void {
        $object = new MediaStorageObject;
        $object->object_kind = 'generated-output';
        $object->scope_id = 'igr_scope';
        $object->disk = 's3';
        $object->object_key = 'journal/key.png';
        $object->delete_state = 'failed';
        $object->written_at = now();
        $object->delete_attempts = 2;
        $object->last_attempt_at = now();
        $object->next_attempt_at = now()->addMinute();
        $object->save();

        $fresh = MediaStorageObject::query()->findOrFail($object->getKey());

        expect($fresh->written_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($fresh->delete_attempts)->toBeInt();
        expect($fresh->delete_attempts)->toBe(2);
        expect($fresh->last_attempt_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($fresh->next_attempt_at)->toBeInstanceOf(DateTimeInterface::class);
    });

    it('does not use soft deletes', function (): void {
        expect(in_array(SoftDeletes::class, class_uses_recursive(MediaStorageObject::class), true))->toBeFalse();
    });
});

describe('ImageUploadRecord retention binding', function (): void {
    it('exposes an optional request relation', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();
        $uploadKey = ApiKey::factory()->for($request->project)->create();
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => $request->project_id,
            'api_key_id' => $uploadKey->getKey(),
            'request_id' => $request->getKey(),
        ]);

        expect($upload->request)->not->toBeNull();
        expect($upload->request->is($request))->toBeTrue();
    });

    it('returns null when the upload is unbound', function (): void {
        $upload = ImageUploadRecord::factory()->create(['request_id' => null]);

        expect($upload->request)->toBeNull();
    });

    it('casts the binding timestamp and encryption envelope', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();
        $uploadKey = ApiKey::factory()->for($request->project)->create();

        $upload = ImageUploadRecord::factory()->create([
            'project_id' => $request->project_id,
            'api_key_id' => $uploadKey->getKey(),
            'request_id' => $request->getKey(),
            'bound_at' => now(),
            'status' => 'ready',
            'encryption_envelope' => ['wrapped_key' => 'abc', 'nonce' => 'def'],
        ]);

        $fresh = ImageUploadRecord::query()->findOrFail($upload->getKey());

        expect($fresh->bound_at)->toBeInstanceOf(DateTimeInterface::class);
        expect($fresh->encryption_envelope)->toBe(['wrapped_key' => 'abc', 'nonce' => 'def']);
        expect($fresh->status)->toBe('ready');
    });
});

describe('ImageGenerationRequestRecord retention relations', function (): void {
    it('relates the bound uploads and the object journal', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();
        $uploadKey = ApiKey::factory()->for($request->project)->create();

        $upload = ImageUploadRecord::factory()->create([
            'project_id' => $request->project_id,
            'api_key_id' => $uploadKey->getKey(),
            'request_id' => $request->getKey(),
        ]);

        $journal = new MediaStorageObject;
        $journal->object_kind = 'generated-output';
        $journal->scope_id = $request->getKey();
        $journal->request_id = $request->getKey();
        $journal->disk = 's3';
        $journal->object_key = 'generated/'.$request->getKey().'/output.png';
        $journal->delete_state = 'pending';
        $journal->written_at = now();
        $journal->save();

        $otherRequest = ImageGenerationRequestRecord::factory()->create();
        $otherUploadKey = ApiKey::factory()->for($otherRequest->project)->create();
        ImageUploadRecord::factory()->create([
            'project_id' => $otherRequest->project_id,
            'api_key_id' => $otherUploadKey->getKey(),
            'request_id' => $otherRequest->getKey(),
        ]);

        expect($request->uploads()->pluck('id')->all())->toBe([$upload->getKey()]);
        expect($request->storageObjects()->pluck('id')->all())->toBe([$journal->getKey()]);
    });

    it('relates cascade children and delivery events', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        $delivery = new ImageGenerationDeliveryEvent;
        $delivery->request_id = $request->getKey();
        $delivery->event_name = 'image_generation_finalized';
        $delivery->save();

        expect($request->deliveryEvents()->pluck('id')->all())->toBe([$delivery->getKey()]);
    });
});
