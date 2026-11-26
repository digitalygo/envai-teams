<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\CompanyMember;

use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteCompanyMemberRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $access = app(TenancyAccess::class);
        $company = $access->managedCompany($user, (string) $this->route('company'));
        $membership = $access->companyMember($user, $company, (string) $this->route('user'));

        return Gate::allows('delete', [$membership, $company]);
    }

    public function rules(): array
    {
        return [];
    }
}
