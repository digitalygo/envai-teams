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
            'expires_at' => ['sometimes', 'string', 'in:1h,1d,7d,30d,90d,180d,1y,never'],
            'spend_limit' => ['sometimes', 'array:amount,reset', 'required_array_keys:amount,reset'],
            'spend_limit.amount' => ['nullable', 'string', 'max:40', 'regex:/^-?(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/'],
            'spend_limit.reset' => ['nullable', 'array:unit,every,anchor_at,timezone', 'required_array_keys:unit,every,anchor_at,timezone'],
            'spend_limit.reset.unit' => ['string', 'in:hour,day,week,month'],
            'spend_limit.reset.every' => ['integer', 'min:1'],
            'spend_limit.reset.anchor_at' => ['date'],
            'spend_limit.reset.timezone' => ['string', 'max:64', 'timezone'],
            'project_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'user_id' => ['prohibited'],
        ];
    }
}
