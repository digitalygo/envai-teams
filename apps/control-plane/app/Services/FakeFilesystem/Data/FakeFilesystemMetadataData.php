<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem\Data;

use Carbon\CarbonImmutable;

final readonly class FakeFilesystemMetadataData
{
    /**
     * @param  'file'|'directory'  $type
     */
    public function __construct(
        public string $path,
        public int $size,
        public string $type,
        public ?CarbonImmutable $modifiedAt = null,
    ) {}
}
