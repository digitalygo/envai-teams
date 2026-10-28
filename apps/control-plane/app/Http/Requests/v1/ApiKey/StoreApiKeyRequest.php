<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ApiKey;

use App\Models\ApiKey;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class StoreApiKeyRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('create', ApiKey::class);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [
            'name' => ['required', 'string', 'max:255'],
            'scopes' => ['sometimes', 'array', 'min:1'],
            'scopes.*' => ['string', 'in:completions:write'],
            'expires_at' => ['sometimes', 'string', 'in:1h,30d,90d,1y,never'],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
