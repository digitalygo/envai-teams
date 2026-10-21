<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use App\Models\ContentCleanupIntent;

final readonly class CleanupLease
{
    public function __construct(
        public ContentCleanupIntent $intent,
        public int $attempt,
    ) {}
}
