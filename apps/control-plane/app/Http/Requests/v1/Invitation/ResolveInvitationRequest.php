<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Invitation;

use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Validator;

final class ResolveInvitationRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    public function validationData(): array
    {
        $body = $this->isJson() ? $this->json()->all() : [];
        $query = $this->query->all();
        unset($query['token']);

        return $body + $query;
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

    public function after(): array
    {
        return [
            function (Validator $validator): void {
                if (! $this->isJson()) {
                    $validator->errors()->add('body', 'The request body must be JSON.');
                } else {
                    $unexpectedFields = array_diff(
                        array_keys($this->json()->all()),
                        ['token'],
                    );

                    if ($unexpectedFields !== []) {
                        $validator->errors()->add('body', 'The request body contains unsupported fields.');
                    }
                }

                if (! $this->query->has('token')) {
                    return;
                }

                $validator->errors()->add(
                    'token',
                    'The invitation token must be submitted in the request body.',
                );
            },
        ];
    }
}
