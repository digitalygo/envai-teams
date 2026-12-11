<?php

declare(strict_types=1);

use App\Http\Resources\v1\Image\ImageUploadResource;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\User;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
use App\Services\Media\UploadContentReader;
use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Storage::fake('local');
    config()->set('envai.media.encryption_enabled', true);
    config()->set('filesystems.default', 'local');
    config()->set('envai.media.storage_prefix', 'media/v1/local');

    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);

    $this->user = User::factory()->create();
    $this->prepareMediaProject($this->user);
});

it('stores upload ciphertext under a generated managed key and never plaintext', function (): void {
    $file = UploadedFile::fake()->image('secret-name.png', 100, 100);
    $plaintext = (string) file_get_contents($file->getRealPath());

    $response = $this->postJson('/api/v1/images/uploads', ['file' => $file]);

    $response->assertStatus(201);
    expect($response->json('data.original_filename'))->toBe('secret-name.png');

    $id = $response->json('data.id');
    $record = ImageUploadRecord::query()->findOrFail($id);

    expect($record->file_path)->toBe("media/v1/local/uploads/{$id}/original.enc");
    expect($record->original_filename)->toBe('');
    expect($record->status)->toBe(ImageUploadRecord::STATUS_READY);

    $envelope = $record->encryption_envelope;
    expect($envelope)->toBeArray();
    expect($envelope['schema'])->toBe(1);
    expect($envelope['object'])->toHaveKeys(['version', 'algorithm', 'nonce', 'tag']);
    expect($envelope['wrapped_key'])->toBeNull();
    expect($envelope['filename'])->toBeString()->not->toContain('secret-name');

    $ciphertext = Storage::disk('local')->get($record->file_path);
    expect($ciphertext)->not->toBe($plaintext);
    expect($ciphertext)->not->toContain($plaintext);

    $raw = DB::table('image_uploads')->where('id', $id)->first();
    expect($raw->original_filename)->toBe('');
    expect(json_encode($raw->encryption_envelope))->not->toContain('secret-name');

    $journal = MediaStorageObject::query()
        ->where('object_kind', 'staged_upload')
        ->where('scope_id', $id)
        ->firstOrFail();

    expect($journal->object_key)->toBe($record->file_path);
    expect($journal->written_at)->not->toBeNull();
    expect($this->keys->expiry('upload:'.$id))->toBe($record->expires_at->timestamp);
    expect($record->expires_at->timestamp - $record->created_at->timestamp)->toBe(7200);
});

it('writes the staging key before the object write', function (): void {
    $keys = $this->keys;
    $keyPresentAtWrite = null;

    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('put')->once()->andReturnUsing(function (string $path, string $content) use ($keys, &$keyPresentAtWrite): bool {
        preg_match('#/uploads/([^/]+)/#', $path, $matches);

        $keyPresentAtWrite = $matches !== [] && $keys->has('upload:'.$matches[1]);

        return true;
    });
    $mockDisk->shouldReceive('delete')->andReturnTrue();

    Storage::shouldReceive('disk')->andReturn($mockDisk);

    $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('ordering.png', 50, 50),
    ])->assertStatus(201);

    expect($keyPresentAtWrite)->toBeTrue();
});

it('removes the staging key and the journal when the object write fails and deletion is confirmed', function (): void {
    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('put')->once()->andThrow(new RuntimeException('disk unavailable'));
    $mockDisk->shouldReceive('delete')->andReturnTrue();

    Storage::shouldReceive('disk')->andReturn($mockDisk);

    $response = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('failed.png', 50, 50),
    ]);

    $response->assertStatus(500);

    expect(ImageUploadRecord::query()->count())->toBe(0);
    expect(MediaStorageObject::query()->where('object_kind', 'staged_upload')->count())->toBe(0);
    expect($this->keys->keyIds())->toBe([]);
});

it('retains the journal when the object write fails and deletion is uncertain', function (): void {
    $mockDisk = Mockery::mock(Filesystem::class);
    $mockDisk->shouldReceive('put')->once()->andThrow(new RuntimeException('disk unavailable'));
    $mockDisk->shouldReceive('delete')->once()->andThrow(new RuntimeException('delete uncertain'));

    Storage::shouldReceive('disk')->andReturn($mockDisk);

    $response = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('uncertain.png', 50, 50),
    ]);

    $response->assertStatus(500);

    $journal = MediaStorageObject::query()->where('object_kind', 'staged_upload')->firstOrFail();
    $id = (string) $journal->scope_id;

    expect($journal->written_at)->toBeNull();
    expect($this->keys->has('upload:'.$id))->toBeFalse();
    expect(ImageUploadRecord::query()->find($id))->toBeNull();
});

it('fails closed when the staging key is deleted before the upload is bound', function (): void {
    $response = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('lonely.png', 50, 50),
    ]);

    $id = $response->json('data.id');
    $record = ImageUploadRecord::query()->findOrFail($id);

    $this->keys->delete('upload:'.$id);

    expect(fn () => app(UploadContentReader::class)->read($record))
        ->toThrow(MediaKeyNotFoundException::class);
});

it('fails closed when the staged object is missing', function (): void {
    $response = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('missing-object.png', 50, 50),
    ]);

    $record = ImageUploadRecord::query()->findOrFail($response->json('data.id'));
    Storage::disk('local')->delete($record->file_path);

    expect(fn () => app(UploadContentReader::class)->read($record))
        ->toThrow(UploadRehydrationException::class);
});

it('keeps plaintext local behavior and the managed key when encryption is disabled', function (): void {
    config()->set('envai.media.encryption_enabled', false);

    $file = UploadedFile::fake()->image('plain.png', 50, 50);
    $plaintext = (string) file_get_contents($file->getRealPath());

    $response = $this->postJson('/api/v1/images/uploads', ['file' => $file]);

    $response->assertStatus(201);

    $id = $response->json('data.id');
    $record = ImageUploadRecord::query()->findOrFail($id);

    expect($record->file_path)->toBe("media/v1/local/uploads/{$id}/original");
    expect($record->encryption_envelope)->toBeNull();
    expect($record->original_filename)->toBe('plain.png');
    expect(Storage::disk('local')->get($record->file_path))->toBe($plaintext);
    expect($this->keys->keyIds())->toBe([]);
});

it('fails closed when an encrypted record has lost its envelope', function (): void {
    $response = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('lost-envelope.png', 50, 50),
    ])->assertStatus(201);

    $record = ImageUploadRecord::query()->findOrFail($response->json('data.id'));

    DB::table('image_uploads')->where('id', $record->getKey())->update(['encryption_envelope' => null]);

    expect(fn () => app(UploadContentReader::class)->read($record->refresh()))
        ->toThrow(UploadRehydrationException::class);
});

it('never downgrades an encrypted record to plaintext when encryption is disabled', function (): void {
    $response = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('stays-encrypted.png', 50, 50),
    ])->assertStatus(201);

    $record = ImageUploadRecord::query()->findOrFail($response->json('data.id'));
    $ciphertext = (string) Storage::disk('local')->get($record->file_path);

    config()->set('envai.media.encryption_enabled', false);

    $content = app(UploadContentReader::class)->read($record->refresh());

    expect($content)->not->toBe($ciphertext);
    expect(str_starts_with($content, "\x89PNG"))->toBeTrue();
});

it('reads plaintext only for explicitly unencrypted records', function (): void {
    config()->set('envai.media.encryption_enabled', false);

    $file = UploadedFile::fake()->image('explicit-plain.png', 50, 50);
    $plaintext = (string) file_get_contents($file->getRealPath());

    $response = $this->postJson('/api/v1/images/uploads', ['file' => $file])->assertStatus(201);

    $record = ImageUploadRecord::query()->findOrFail($response->json('data.id'));

    expect(app(UploadContentReader::class)->read($record))->toBe($plaintext);
});

it('fails closed when the upload filename key is missing instead of blanking it', function (): void {
    $response = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('key-missing.png', 50, 50),
    ])->assertStatus(201);

    $record = ImageUploadRecord::query()->findOrFail($response->json('data.id'));

    $this->keys->delete('upload:'.$record->getKey());

    expect(fn () => (new ImageUploadResource($record))->toArray(request()))
        ->toThrow(RuntimeException::class);
});
