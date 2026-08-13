<?php

declare(strict_types=1);

namespace App\Rules;

use Closure;
use Illuminate\Contracts\Validation\ImplicitRule;

final class RequiredWithAnyUpdatableField implements ImplicitRule
{
    /** @param Closure(): bool $hasUpdatableField */
    public function __construct(private readonly Closure $hasUpdatableField) {}

    public function passes($attribute, $value)
    {
        return ($this->hasUpdatableField)();
    }

    public function message()
    {
        return 'The :attribute field is required when none of the updatable fields are present.';
    }
}
