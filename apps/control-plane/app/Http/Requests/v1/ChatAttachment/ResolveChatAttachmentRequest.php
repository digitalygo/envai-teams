<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatAttachment;

use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Validator;

final class ResolveChatAttachmentRequest extends FormRequest
{
    public function authorize(): bool
    {
        $token = (string) config('chat_attachments.service_token');

        return $token !== '' && hash_equals($token, (string) $this->bearerToken());
    }

    public function rules(): array
    {
        return [
            'user_id' => ['required', 'string', 'max:40'],
            'workspace_id' => ['required', 'string', 'max:40'],
            'chat_id' => ['required', 'string', 'max:40'],
            'message' => ['required', 'string'],
            'idempotency_key' => ['required', 'string', 'max:255', 'regex:/^[\x21-\x7e]+$/D'],
            'attachment_ids' => ['present', 'array', 'max:'.config('chat_attachments.max_attachments')],
            'attachment_ids.*' => ['required', 'string', 'max:40', 'distinct'],
            'anonymize' => ['sometimes', 'boolean:strict'],
            'dictionary' => ['sometimes', 'array', 'max:'.max(1, (int) config('pii.dictionary.max_entries', 10000))],
            'dictionary.*' => ['required', 'string', 'max:'.max(1, (int) config('pii.dictionary.max_value_length', 4096))],
        ];
    }

    public function after(): array
    {
        return [
            function (Validator $validator): void {
                $dictionary = $this->input('dictionary');
                if (! is_array($dictionary)) {
                    return;
                }
                if ($dictionary !== [] && array_is_list($dictionary)) {
                    $validator->errors()->add('dictionary', 'The dictionary must be an object keyed by placeholder.');

                    return;
                }
                $maxKeyLength = max(1, (int) config('pii.dictionary.max_key_length', 255));
                $maxTotalLength = max(1, (int) config('pii.dictionary.max_total_value_length', 1048576));
                $total = 0;
                foreach ($dictionary as $key => $value) {
                    if (! is_string($key) || trim($key) === '' || mb_strlen($key) > $maxKeyLength) {
                        $validator->errors()->add('dictionary', 'The dictionary keys must be bounded non-empty strings.');

                        return;
                    }
                    if (is_string($value)) {
                        $total += mb_strlen($value);
                    }
                }
                if ($total > $maxTotalLength) {
                    $validator->errors()->add('dictionary', 'The dictionary is too large.');

                    return;
                }
                if ($this->input('anonymize') !== true && $dictionary !== []) {
                    $validator->errors()->add('dictionary', 'A non-empty dictionary requires anonymize to be true.');
                }
            },
        ];
    }
}
