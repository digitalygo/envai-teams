<?php

declare(strict_types=1);

namespace App\Exceptions;

use RuntimeException;

final class MediaPipelineException extends RuntimeException
{
    public static function unexpected(): self
    {
        return new self('The media generation pipeline failed.');
    }

    public static function retryable(): self
    {
        return new self('The media generation pipeline is temporarily unavailable.');
    }
}
