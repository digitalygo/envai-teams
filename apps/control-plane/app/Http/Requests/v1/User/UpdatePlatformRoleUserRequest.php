<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\User;

use App\Models\User;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class UpdatePlatformRoleUserRequest extends FormRequest
{
    public function authorize(): bool
    {
        $actor = $this->user();

        if (! $actor instanceof User || ! Gate::allows('viewAny', User::class)) {
            return false;
        }

        $target = User::query()->whereKey((string) $this->route('user'))->firstOrFail();

        return Gate::allows('updatePlatformRole', $target);
    }

    public function rules(): array
    {
        return [
            'is_super_admin' => ['required', 'boolean'],
            'id' => ['prohibited'],
            'name' => ['prohibited'],
            'email' => ['prohibited'],
            'password' => ['prohibited'],
            'role' => ['prohibited'],
            'company_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'email_verified_at' => ['prohibited'],
            'remember_token' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
        ];
    }
}
