<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem\Data;

final readonly class FakeFilesystemReadResultData
{
    public function __construct(
        public string $content,
        public bool $truncated,
    ) {}
}
