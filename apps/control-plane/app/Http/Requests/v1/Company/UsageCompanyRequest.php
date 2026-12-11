<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Company;

use App\Models\Company;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class UsageCompanyRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $routeCompany = $this->route('company');
        $company = app(TenancyAccess::class)->managedCompany(
            $user,
            $routeCompany instanceof Company ? (string) $routeCompany->getKey() : (string) $routeCompany,
        );

        return Gate::allows('view', $company);
    }

    public function rules(): array
    {
        return [
            'from' => ['sometimes', 'date_format:Y-m-d'],
            'to' => ['sometimes', 'date_format:Y-m-d'],
            'project_id' => ['sometimes', 'string', 'max:30'],
            'api_key_id' => ['sometimes', 'string', 'max:30'],
            'per_page' => ['sometimes', 'integer', 'min:1'],
            'page' => ['sometimes', 'integer', 'min:1'],
        ];
    }
}
