<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Billing;

use App\Models\Company;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;

final class SetupPaymentMethodBillingRequest extends FormRequest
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
            'consent_version' => ['required', 'string', 'max:120'],
        ];
    }
}
