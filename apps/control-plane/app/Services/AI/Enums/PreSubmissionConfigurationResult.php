<?php

declare(strict_types=1);

namespace App\Services\AI\Enums;

enum PreSubmissionConfigurationResult
{
    case Cancelled;
    case CurrentAttemptFailed;
    case NoOp;
}
