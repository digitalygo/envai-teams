<?php

declare(strict_types=1);

namespace App\Rules;

use App\Models\LlmModel;
use Closure;
use Illuminate\Contracts\Validation\ValidationRule;

final class AvailableCatalogModel implements ValidationRule
{
    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        $model = LlmModel::query()->find($value);

        if ($model === null || ! $model->isChatAvailable()) {
            $fail('The selected model is not available in the catalog.');
        }
    }
}
