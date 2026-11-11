<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Billing;

use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Validator;

final class SettleBillingRequest extends FormRequest
{
    private const array ALLOWED_FIELDS = [
        'invocation_id', 'owner_token', 'project_id', 'api_key_id', 'workspace_id', 'chat_id',
        'origin_type', 'origin_id', 'claim_token', 'claim_fence', 'purpose', 'operation', 'observation_id',
    ];

    public function authorize(): bool
    {
        return true;
    }

    public function rules(): array
    {
        return [
            'invocation_id' => ['required', 'string', 'max:40'],
            'owner_token' => ['required', 'string', 'max:80'],
            'project_id' => ['required', 'string', 'max:40'],
            'api_key_id' => ['required', 'string', 'max:40'],
            'workspace_id' => ['required', 'string', 'max:40'],
            'chat_id' => ['sometimes', 'nullable', 'string', 'max:40'],
            'origin_type' => ['required', 'string', 'in:turn,wiki_operation,upload,classification'],
            'origin_id' => ['required', 'string', 'max:80'],
            'claim_token' => ['sometimes', 'nullable', 'string', 'max:80'],
            'claim_fence' => ['sometimes', 'nullable', 'integer', 'min:1'],
            'purpose' => ['sometimes', 'string', 'max:120'],
            'operation' => ['sometimes', 'string', 'max:120'],
            'observation_id' => ['sometimes', 'nullable', 'string', 'max:40'],
        ];
    }

    public function after(): array
    {
        return [function (Validator $validator): void {
            foreach (array_diff(array_keys($this->all()), self::ALLOWED_FIELDS) as $field) {
                $validator->errors()->add($field, 'The field is not supported.');
            }

            if ($this->exists('claim_token') !== $this->exists('claim_fence')) {
                $validator->errors()->add('claim_token', 'The claim token and fence must be provided together.');
            }
        }];
    }
}
