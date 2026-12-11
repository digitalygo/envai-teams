<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageGenerationRequestRecord;
use Illuminate\Support\Facades\DB;
use JsonException;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Throwable;

final class ImageGenerationIdempotency
{
    private const array REQUEST_FIELDS = [
        'model',
        'prompt',
        'webhook_url',
        'input_image',
        'input_images',
        'mask_image',
        'objects_image',
        'resolution',
        'dimensions',
        'aspect_ratio',
        'format',
        'quality',
        'model_settings',
        'providers',
    ];

    public function __construct(
        private readonly StagedUploadService $stagedUploads,
        private readonly MediaClock $clock,
    ) {}

    public function hash(string $idempotencyKey): string
    {
        return hash('sha256', $idempotencyKey);
    }

    public function lock(string $projectId, string $keyHash): void
    {
        DB::selectOne(
            'SELECT pg_advisory_xact_lock(hashtext(?), hashtext(?))',
            $this->lockArguments($projectId, $keyHash),
        );
    }

    public function lockSession(string $projectId, string $keyHash): void
    {
        DB::selectOne(
            'SELECT pg_advisory_lock(hashtext(?), hashtext(?))',
            $this->lockArguments($projectId, $keyHash),
        );
    }

    public function unlockSession(string $projectId, string $keyHash): bool
    {
        return (bool) DB::selectOne(
            'SELECT pg_advisory_unlock(hashtext(?), hashtext(?)) AS released',
            $this->lockArguments($projectId, $keyHash),
        )->released;
    }

    public function replay(
        string $projectId,
        string $keyHash,
        array $requestPayload,
        bool $lock = false,
    ): ?ImageGenerationRequestRecord {
        $query = ImageGenerationRequestRecord::query()
            ->where('project_id', $projectId)
            ->where('idempotency_key_hash', $keyHash);

        if ($lock) {
            $query->lockForUpdate();
        }

        $record = $query->first();

        if ($record === null) {
            return null;
        }

        if (! $this->clock->isActive($record->expires_at) || ! $this->canDecrypt($record)) {
            throw new ConflictHttpException('The idempotency key cannot be replayed.');
        }

        try {
            $originalPayload = $record->request_payload;
            if (! is_array($originalPayload) || $this->canonicalJson($originalPayload) !== $this->canonicalJson($requestPayload)) {
                throw new ConflictHttpException('The idempotency key cannot be replayed.');
            }
        } catch (ConflictHttpException $exception) {
            throw $exception;
        } catch (Throwable) {
            throw new ConflictHttpException('The idempotency key cannot be replayed.');
        }

        return $record;
    }

    private function lockArguments(string $projectId, string $keyHash): array
    {
        return ['image-generation-idempotency', $projectId.':'.$keyHash];
    }

    private function canDecrypt(ImageGenerationRequestRecord $record): bool
    {
        if (! $this->stagedUploads->enabled()) {
            return true;
        }

        try {
            $this->stagedUploads->getGenerationKey((string) $record->getKey());

            return true;
        } catch (Throwable) {
            return false;
        }
    }

    private function canonicalJson(array $payload): string
    {
        $allowed = array_flip(self::REQUEST_FIELDS);
        $userPayload = array_intersect_key($payload, $allowed);

        try {
            return json_encode(
                $this->sortObjects($userPayload),
                JSON_THROW_ON_ERROR | JSON_PRESERVE_ZERO_FRACTION | JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES,
            );
        } catch (JsonException) {
            throw new ConflictHttpException('The idempotency key cannot be replayed.');
        }
    }

    private function sortObjects(mixed $value): mixed
    {
        if ($value instanceof \stdClass) {
            $properties = get_object_vars($value);
            ksort($properties, SORT_STRING);

            foreach ($properties as $key => $item) {
                $properties[$key] = $this->sortObjects($item);
            }

            return (object) $properties;
        }

        if (! is_array($value)) {
            return $value;
        }

        if (array_is_list($value)) {
            return array_map(fn (mixed $item): mixed => $this->sortObjects($item), $value);
        }

        ksort($value, SORT_STRING);

        foreach ($value as $key => $item) {
            $value[$key] = $this->sortObjects($item);
        }

        return $value;
    }
}
