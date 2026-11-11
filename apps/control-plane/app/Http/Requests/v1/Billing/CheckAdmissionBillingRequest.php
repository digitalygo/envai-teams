<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Billing;

use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Validator;

final class CheckAdmissionBillingRequest extends FormRequest
{
    private const array ALLOWED_FIELDS = ['project_id', 'api_key_id', 'workspace_id', 'chat_id'];

    public function authorize(): bool
    {
        return true;
    }

    public function rules(): array
    {
        return [
            'project_id' => ['required', 'string', 'max:40'],
            'api_key_id' => ['required', 'string', 'max:40'],
            'workspace_id' => ['required', 'string', 'max:40'],
            'chat_id' => ['required', 'string', 'max:40'],
        ];
    }

    public function after(): array
    {
        return [function (Validator $validator): void {
            foreach (array_diff(array_keys($this->all()), self::ALLOWED_FIELDS) as $field) {
                $validator->errors()->add($field, 'The field is not supported.');
            }
        }];
    }
}
