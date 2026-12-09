<?php

declare(strict_types=1);

namespace App\Services\Wiki;

final class WikiMode
{
    public static function managed(): bool
    {
        return (bool) config('wiki.enabled', false);
    }

    public static function originalStaging(): bool
    {
        return ! self::managed() && (bool) config('wiki.original_sources_enabled', false);
    }

    public static function any(): bool
    {
        return self::managed() || self::originalStaging();
    }
}
