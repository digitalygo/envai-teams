<?php

declare(strict_types=1);

namespace App\Services\Pdf\Exceptions;

enum PdfConversionFailure
{
    case Timeout;
    case ExecutionFailure;
    case MissingBinary;
    case InvalidOutput;
    case OversizedOutput;
}
