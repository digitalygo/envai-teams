<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Project;

use App\Models\Project;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class StoreProjectRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        if (! $user instanceof User) {
            return false;
        }

        $company = app(TenancyAccess::class)->managedCompany($user, (string) $this->route('company'));

        return Gate::allows('create', [Project::class, $company]);
    }

    public function rules(): array
    {
        return [
            'name' => ['required', 'string', 'max:255'],
            'description' => ['nullable', 'string', 'max:5000'],
            'id' => ['prohibited'],
            'company_id' => ['prohibited'],
            'created_by_user_id' => ['prohibited'],
            'is_super_admin' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
            'deleted_at' => ['prohibited'],
            'actor_type' => ['prohibited'],
            'actor_id' => ['prohibited'],
            'request_id' => ['prohibited'],
            'target_type' => ['prohibited'],
            'target_id' => ['prohibited'],
            'result' => ['prohibited'],
            'metadata' => ['prohibited'],
        ];
    }
}
