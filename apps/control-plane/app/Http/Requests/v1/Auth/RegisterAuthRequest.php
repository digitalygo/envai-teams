<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Auth;

use App\Rules\UniqueNormalizedEmail;
use Illuminate\Foundation\Http\FormRequest;

final class RegisterAuthRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    public function rules(): array
    {
        return [
            'name' => ['required', 'string', 'max:255'],
            'email' => ['required', 'string', 'email', 'max:255', new UniqueNormalizedEmail],
            'password' => ['required', 'string', 'min:8', 'max:255', 'confirmed'],
            'company_name' => ['required', 'string', 'max:255'],
            'id' => ['prohibited'],
            'role' => ['prohibited'],
            'user_id' => ['prohibited'],
            'company_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'is_super_admin' => ['prohibited'],
            'email_verified_at' => ['prohibited'],
            'actor_type' => ['prohibited'],
            'actor_id' => ['prohibited'],
            'request_id' => ['prohibited'],
            'target_type' => ['prohibited'],
            'target_id' => ['prohibited'],
            'result' => ['prohibited'],
            'metadata' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
        ];
    }
}
