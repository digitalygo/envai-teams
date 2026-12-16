<?php

declare(strict_types=1);

namespace App\Services\AI\Enums;

enum ProviderEventStatus: string
{
    case Queued = 'queued';
    case Processing = 'processing';
    case Accepted = 'accepted';
    case IgnoredDuplicate = 'ignored-duplicate';
    case Unmatched = 'unmatched';
    case FailedProcessing = 'failed-processing';
}
