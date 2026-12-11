<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\CompanyMember;

use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class UpdateCompanyMemberRequest extends FormRequest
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

        return Gate::allows('update', [$membership, $company]);
    }

    public function rules(): array
    {
        return [
            'role' => ['required', 'string', 'in:user,admin'],
            'id' => ['prohibited'],
            'company_id' => ['prohibited'],
            'user_id' => ['prohibited'],
            'name' => ['prohibited'],
            'email' => ['prohibited'],
            'password' => ['prohibited'],
            'is_super_admin' => ['prohibited'],
            'accepted_at' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
        ];
    }
}
