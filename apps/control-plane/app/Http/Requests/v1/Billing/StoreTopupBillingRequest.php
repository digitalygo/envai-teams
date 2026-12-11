<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Billing;

use App\Models\Company;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;

final class StoreTopupBillingRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $company = $this->route('company');
        $companyId = $company instanceof Company ? (string) $company->getKey() : (string) $company;

        app(TenancyAccess::class)->managedCompany($user, $companyId);

        return true;
    }

    public function rules(): array
    {
        return [
            'credit_amount' => [
                'required',
                'string',
                'max:40',
                'regex:/^-?(?:0|[1-9][0-9]{0,17})(?:\.[0-9]{1,12})?$/',
            ],
            'quote_version' => ['required', 'string', 'max:64'],
            'consent_version' => ['sometimes', 'nullable', 'string', 'max:120'],
        ];
    }
}
