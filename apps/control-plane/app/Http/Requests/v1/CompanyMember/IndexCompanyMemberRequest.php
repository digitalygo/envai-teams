<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\CompanyMember;

use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexCompanyMemberRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $company = app(TenancyAccess::class)->managedCompany($user, (string) $this->route('company'));

        return Gate::allows('viewAny', [CompanyMembership::class, $company]);
    }

    public function rules(): array
    {
        return [
            'page' => ['sometimes', 'integer', 'min:1'],
            'per_page' => ['sometimes', 'integer', 'min:1', 'max:100'],
        ];
    }
}
