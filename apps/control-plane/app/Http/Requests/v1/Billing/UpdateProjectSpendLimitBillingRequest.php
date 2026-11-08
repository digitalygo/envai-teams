<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Billing;

use App\Models\User;
use Illuminate\Foundation\Http\FormRequest;

final class UpdateProjectSpendLimitBillingRequest extends FormRequest
{
    public function authorize(): bool
    {
        return $this->user() instanceof User;
    }

    public function rules(): array
    {
        return [
            'amount' => ['present', 'nullable', 'string', 'max:40', 'regex:/^-?(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/'],
            'reset' => ['present', 'nullable', 'array'],
            'reset.unit' => ['required_with:reset', 'string', 'in:hour,day,week,month'],
            'reset.every' => ['required_with:reset', 'integer', 'min:1'],
            'reset.anchor_at' => ['required_with:reset', 'date'],
            'reset.timezone' => ['required_with:reset', 'string', 'max:64', 'timezone'],
        ];
    }
}
