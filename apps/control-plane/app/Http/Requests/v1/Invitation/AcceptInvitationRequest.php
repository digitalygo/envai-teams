<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Invitation;

use App\Models\User;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class AcceptInvitationRequest extends FormRequest
{
    public function authorize(): bool
    {
        $user = $this->user();

        return $user instanceof User && Gate::allows('acceptInvitation', $user);
    }

    public function rules(): array
    {
        return [
            'token' => ['required', 'string', 'max:255'],
            'id' => ['prohibited'],
            'company_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'user_id' => ['prohibited'],
            'email' => ['prohibited'],
            'name' => ['prohibited'],
            'password' => ['prohibited'],
            'role' => ['prohibited'],
            'is_super_admin' => ['prohibited'],
            'status' => ['prohibited'],
            'token_hash' => ['prohibited'],
            'expires_at' => ['prohibited'],
            'accepted_user_id' => ['prohibited'],
            'accepted_at' => ['prohibited'],
            'invited_by_user_id' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
        ];
    }
}
