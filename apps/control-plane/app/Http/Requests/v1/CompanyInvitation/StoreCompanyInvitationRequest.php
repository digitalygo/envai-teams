<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\CompanyInvitation;

use App\Models\CompanyInvitation;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class StoreCompanyInvitationRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $company = app(TenancyAccess::class)->managedCompany($user, (string) $this->route('company'));

        return Gate::allows('create', [CompanyInvitation::class, $company]);
    }

    public function rules(): array
    {
        return [
            'email' => ['required', 'string', 'email', 'max:255'],
            'role' => ['required', 'string', 'in:user,admin'],
            'id' => ['prohibited'],
            'company_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'token' => ['prohibited'],
            'token_hash' => ['prohibited'],
            'status' => ['prohibited'],
            'expires_at' => ['prohibited'],
            'accepted_user_id' => ['prohibited'],
            'accepted_at' => ['prohibited'],
            'invited_by_user_id' => ['prohibited'],
            'is_super_admin' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
        ];
    }
}
