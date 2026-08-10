<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\System;

use Illuminate\Foundation\Http\FormRequest;

final class UpSystemRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    /**
     * @return array<string, array<int, string>|string>
     */
    public function rules(): array
    {
        return [];
    }
}
