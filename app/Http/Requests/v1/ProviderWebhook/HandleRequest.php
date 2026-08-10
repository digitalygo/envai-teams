<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProviderWebhook;

use Illuminate\Foundation\Http\FormRequest;

final class HandleRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
