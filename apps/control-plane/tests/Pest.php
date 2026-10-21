<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use App\Services\Media\MediaObjectJournal;
use Tests\TestCase;

pest()->extend(TestCase::class);

pest()->beforeEach(function (): void {
    $this->withHeaders(['X-Envai-Contract-Version' => '3']);
})->in('Feature/Http/Actions/v1/Wiki');

function projectToken(Project $project, ?User $creator = null, string $name = 'Test key'): string
{
    [, $token] = app(ApiKeyService::class)->createForProject($project, $creator, $name, null, 'never');

    return $token;
}

function assignGenerationDeadline(ImageGenerationRequestRecord $record, ?DateTimeInterface $expiresAt = null): void
{
    $expiresAt ??= now()->addHours(2);
    $record->created_at = $expiresAt->copy()->subHours(2);
    $record->expires_at = $expiresAt;
}

function stagedUploadJournal(ImageUploadRecord $upload, array $overrides = []): MediaStorageObject
{
    return MediaStorageObject::query()->create(array_merge([
        'object_kind' => 'staged_upload',
        'scope_id' => (string) $upload->getKey(),
        'request_id' => null,
        'disk' => $upload->disk,
        'object_key' => $upload->file_path,
        'delete_state' => MediaObjectJournal::STATE_WRITTEN,
        'write_token' => null,
        'write_expires_at' => null,
        'written_at' => now(),
    ], $overrides));
}

function expectFakeFilesystemFailure(callable $callback): FakeFilesystemException
{
    try {
        $callback();
    } catch (FakeFilesystemException $e) {
        return $e;
    }

    throw new RuntimeException('Expected a FakeFilesystemException to be thrown.');
}

function validPngBase64(): string
{
    return 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
}

function validJpegBase64(): string
{
    $img = imagecreatetruecolor(1, 1);
    imagefill($img, 0, 0, imagecolorallocate($img, 255, 0, 0));
    ob_start();
    imagejpeg($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    return base64_encode((string) $binary);
}

function validGifBase64(): string
{
    $img = imagecreatetruecolor(1, 1);
    imagefill($img, 0, 0, imagecolorallocate($img, 0, 255, 0));
    ob_start();
    imagegif($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    return base64_encode((string) $binary);
}
