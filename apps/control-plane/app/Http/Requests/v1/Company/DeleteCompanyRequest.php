<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Company;

use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteCompanyRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $company = app(TenancyAccess::class)->managedCompany($user, (string) $this->route('company'));

        return Gate::allows('delete', $company);
    }

    public function rules(): array
    {
        return [
            'id' => ['prohibited'],
            'name' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'is_super_admin' => ['prohibited'],
        ];
    }
}
