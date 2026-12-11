<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Billing;

use App\Models\User;
use Illuminate\Foundation\Http\FormRequest;

final class GetProjectSpendLimitBillingRequest extends FormRequest
{
    public function authorize(): bool
    {
        return $this->user() instanceof User;
    }

    public function rules(): array
    {
        return [];
    }
}
