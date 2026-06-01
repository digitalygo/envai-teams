<?php

declare(strict_types=1);

namespace App\Models\Concerns;

use Illuminate\Database\Eloquent\Concerns\HasUlids;
use Illuminate\Support\Str;

trait HasPrefixedUlid
{
    use HasUlids;

    public function newUniqueId(): string
    {
        return static::prefix().'_'.(string) Str::ulid();
    }

    abstract public static function prefix(): string;

    protected function isValidUniqueId($value): bool
    {
        if (! is_string($value)) {
            return false;
        }

        $prefix = static::prefix().'_';

        if (! str_starts_with($value, $prefix)) {
            return false;
        }

        return Str::isUlid(substr($value, strlen($prefix)));
    }

    public static function prefixRegex(): string
    {
        return '/^'.preg_quote(static::prefix(), '/').'_'.'[0-7][0-9a-hjkmnp-tv-z]{25}$/i';
    }
}
