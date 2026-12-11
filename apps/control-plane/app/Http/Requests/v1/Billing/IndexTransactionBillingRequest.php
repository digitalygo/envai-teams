<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Billing;

use App\Models\Company;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;

final class IndexTransactionBillingRequest extends FormRequest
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
            'per_page' => ['sometimes', 'integer', 'min:1', 'max:100'],
            'page' => ['sometimes', 'integer', 'min:1'],
        ];
    }
}
