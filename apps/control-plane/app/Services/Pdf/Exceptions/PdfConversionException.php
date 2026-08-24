<?php

declare(strict_types=1);

namespace App\Services\Pdf\Exceptions;

use RuntimeException;

final class PdfConversionException extends RuntimeException
{
    public static function timeout(): self
    {
        return new self('PDF conversion timed out.', PdfConversionFailure::Timeout);
    }

    public static function executionFailure(): self
    {
        return new self('PDF conversion failed.', PdfConversionFailure::ExecutionFailure);
    }

    public static function missingBinary(): self
    {
        return new self('The PDF conversion tool is unavailable.', PdfConversionFailure::MissingBinary);
    }

    public static function invalidOutput(): self
    {
        return new self('PDF conversion produced an invalid document.', PdfConversionFailure::InvalidOutput);
    }

    public static function oversizedOutput(): self
    {
        return new self('PDF conversion produced an oversized document.', PdfConversionFailure::OversizedOutput);
    }

    private function __construct(
        string $message,
        private readonly PdfConversionFailure $reason,
    ) {
        parent::__construct($message);
    }

    public function reason(): PdfConversionFailure
    {
        return $this->reason;
    }
}
