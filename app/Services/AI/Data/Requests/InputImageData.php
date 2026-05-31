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
    ) {}
}
