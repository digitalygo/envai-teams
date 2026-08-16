<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ApiKey;

use App\Models\ApiKey;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteApiKeyRequest extends FormRequest
{
    public function authorize(): bool
    {
        $apiKey = $this->route('apiKey');

        return $apiKey instanceof ApiKey && Gate::allows('delete', $apiKey);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
