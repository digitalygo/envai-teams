<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog\Exceptions;

use RuntimeException;

final class ModelCatalogSyncException extends RuntimeException
{
    public static function notConfigured(): self
    {
        return new self('OpenRouter model catalog is not configured.');
    }

    public static function catalogSourceFailed(): self
    {
        return new self('GitHub model catalog could not be fetched.');
    }

    public static function connectionFailed(): self
    {
        return new self('OpenRouter model catalog request failed: connection error.');
    }

    public static function requestFailed(int $status): self
    {
        return new self(sprintf('OpenRouter model catalog request failed with status %d.', $status));
    }

    public static function malformedResponse(): self
    {
        return new self('OpenRouter model catalog returned a malformed response.');
    }

    public static function incompletePagination(): self
    {
        return new self('OpenRouter model catalog pagination was incomplete.');
    }

    public static function invalidSnapshot(): self
    {
        return new self('OpenRouter model catalog snapshot is invalid.');
    }

    public static function unconfirmedShrink(): self
    {
        return new self('OpenRouter model catalog shrink was not confirmed by a second snapshot.');
    }

    public static function staleSnapshot(): self
    {
        return new self('OpenRouter model catalog snapshot is older than the last applied sync.');
    }
}
