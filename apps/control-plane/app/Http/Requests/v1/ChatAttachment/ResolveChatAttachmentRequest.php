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
        $bearer = (string) $this->bearerToken();
        $projectKeyPrefix = (string) config('envai.api_keys.token_prefix', 'envai_sk_');

        return $token !== '' && ! str_starts_with($bearer, $projectKeyPrefix) && hash_equals($token, $bearer);
    }

    public function rules(): array
    {
        $replay = $this->routeIs('internal.chat-attachments.replay');
        $content = ! $replay && $this->has('content');
        $ocr = $this->input('content.purpose') === 'ocr_text';
        $protectedPreparation = $this->input('anonymize') === true && (config('chat_attachments.protected_ocr_enabled') || config('chat_attachments.direct_text_enabled'));
        $messageField = $ocr ? ['missing'] : ['prohibited'];

        return [
            'native_tasks' => $ocr ? ['missing'] : ['sometimes', 'boolean'],
            'strict_model' => $ocr ? ['missing'] : ['sometimes', 'boolean'],
            'model' => $content ? $messageField : ['sometimes', 'string', 'min:1', 'regex:/^\S(?:.*\S)?$/D'],
            'reasoning_effort' => $content ? ['missing'] : ['sometimes', 'required', 'string', 'in:default,none,minimal,low,medium,high,xhigh,max'],
            'client_turn_context_digest' => $content ? ['missing'] : ['sometimes', 'required', 'string', 'regex:/^[a-f0-9]{64}$/D'],
            'tool_pii_digest' => $content ? ['missing'] : ['sometimes', 'required', 'string', 'regex:/^[a-f0-9]{64}$/D'],
            'context_digest' => $content ? ['missing'] : ['sometimes', 'required', 'string', 'regex:/^[a-f0-9]{64}$/D'],
            'protected_context_digest' => $content ? ['missing'] : ['sometimes', 'required', 'string', 'regex:/^[a-f0-9]{64}$/D'],
            'context_summary' => $content ? ['missing'] : ['sometimes', 'required', 'boolean:strict', 'accepted'],
            'max_output_tokens' => $content ? ['missing'] : ['sometimes', 'required', 'integer:strict', 'min:1'],
            'replay_only' => $content ? ['missing'] : ['sometimes', 'required', 'boolean:strict', ...($replay ? ['accepted'] : [])],
            'project_id' => ['required', 'string', 'max:30'],
            'api_key_id' => ['required', 'string', 'max:30'],
            'workspace_id' => ['required', 'string', 'max:40'],
            'chat_id' => ['required', 'string', 'max:40'],
            'user_id' => $messageField,
            'message' => $content ? $messageField : ['required', 'string'],
            'idempotency_key' => $content ? $messageField : ['required', 'string', 'max:255', 'regex:/^[\x21-\x7e]+$/D'],
            'attachment_ids' => $content ? $messageField : ['present', 'array', ...($protectedPreparation ? ['list'] : []), 'max:'.config('chat_attachments.max_attachments')],
            'attachment_ids.*' => ['required', 'string', 'max:40', 'distinct'],
            'anonymize' => $content ? $messageField : ['sometimes', 'boolean:strict'],
            'direct_text_supported' => $content ? ['prohibited'] : ['sometimes', 'boolean:strict'],
            'dictionary' => $content ? $messageField : ['sometimes', 'array', 'max:'.max(1, (int) config('pii.dictionary.max_entries', 10000))],
            'dictionary.*' => $content ? ['prohibited'] : ['required', 'string', 'max:'.max(1, (int) config('pii.dictionary.max_value_length', 4096))],
            'content' => $replay ? ['missing'] : ['sometimes', 'array:input_id,attachment_id,revision,sha256,bytes,purpose,turn_id,claim_token,fence'],
            'content.input_id' => ['required_with:content', 'string', 'max:40'],
            'content.attachment_id' => ['required_with:content', 'string', 'max:40'],
            'content.revision' => ['required_with:content', 'integer', 'min:1'],
            'content.sha256' => ['required_with:content', 'string', 'regex:/^[a-f0-9]{64}$/D'],
            'content.bytes' => ['required_with:content', 'integer', $ocr ? 'min:1' : 'min:0'],
            'content.purpose' => ['sometimes', 'in:protected_text,ocr_text,direct_text'],
            'content.turn_id' => ['required_if:content.purpose,protected_text,ocr_text,direct_text', 'prohibited_unless:content.purpose,protected_text,ocr_text,direct_text', 'string', 'max:80'],
            'content.claim_token' => ['required_if:content.purpose,protected_text,ocr_text,direct_text', 'prohibited_unless:content.purpose,protected_text,ocr_text,direct_text', 'string', 'max:80'],
            'content.fence' => ['required_if:content.purpose,protected_text,ocr_text,direct_text', 'prohibited_unless:content.purpose,protected_text,ocr_text,direct_text', 'integer', 'min:1'],
        ];
    }

    public function after(): array
    {
        return [
            function (Validator $validator): void {
                if ($this->has('content')) {
                    return;
                }
                if (array_key_exists('reasoning_effort', $this->all()) && ! $this->filled('model')) {
                    $validator->errors()->add('model', 'A model is required with reasoning effort.');
                }
                if ((array_key_exists('context_digest', $this->all()) || array_key_exists('max_output_tokens', $this->all())) && ! $this->filled('model')) {
                    $validator->errors()->add('model', 'A model is required with context digest or maximum output tokens.');
                }
                if ($this->has('protected_context_digest') && ($this->input('anonymize') !== true || $this->has('context_digest') || $this->has('context_summary'))) {
                    $validator->errors()->add('protected_context_digest', 'Protected context requires anonymization and excludes plain context features.');
                }
                if ($this->input('context_summary') === true) {
                    if (! $this->filled('model') || array_key_exists('context_digest', $this->all()) || $this->input('attachment_ids') !== [] || $this->input('anonymize') === true || $this->input('dictionary', []) !== []) {
                        $validator->errors()->add('context_summary', 'A context summary requires an explicit model and no attachments, digest or anonymization.');
                    }
                    $message = $this->input('message');
                    if (is_string($message) && strlen($message) > 8 * 1024 * 1024) {
                        $validator->errors()->add('message', 'A context summary cannot exceed 8 MiB.');
                    }
                }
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
