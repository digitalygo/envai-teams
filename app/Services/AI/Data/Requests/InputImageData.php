<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Requests;

use App\Services\AI\Enums\InputImageType;

final readonly class InputImageData
{
    public function __construct(
        public InputImageType $type,
        public string $payload,
        public ?string $reference = null,
        public ?string $mimeType = null,
        public ?string $uploadId = null,
    ) {}

    /**
     * @return array<string, mixed>
     */
    public function toArray(): array
    {
        if ($this->uploadId !== null) {
            return array_filter([
                'type' => InputImageType::UploadId->value,
                'payload' => $this->uploadId,
                'reference' => $this->reference,
                'mime_type' => $this->mimeType,
            ], fn ($v) => $v !== null);
        }

        return array_filter([
            'type' => $this->type->value,
            'payload' => $this->payload,
            'reference' => $this->reference,
            'mime_type' => $this->mimeType,
        ], fn ($v) => $v !== null);
    }
}
