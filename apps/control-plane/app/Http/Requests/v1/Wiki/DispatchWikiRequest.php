<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Wiki;

use Illuminate\Foundation\Http\FormRequest;

final class DispatchWikiRequest extends FormRequest
{
    public function authorize(): bool
    {
        $token = (string) config('wiki.service_token');
        $bearer = (string) $this->bearerToken();
        $projectKeyPrefix = (string) config('envai.api_keys.token_prefix', 'envai_sk_');

        return config('wiki.enabled', false) && $token !== '' && ! str_starts_with($bearer, $projectKeyPrefix) && hash_equals($token, $bearer);
    }

    public function rules(): array
    {
        $required = match ($this->input('action')) {
            'get_category_index' => ['category_id'],
            'begin_source_summary' => ['file_id'],
            'complete_source_summary' => ['file_id', 'owner_nonce', 'source_checksum', 'invocation_id', 'description'],
            'fail_source_summary' => ['file_id', 'owner_nonce', 'source_checksum', 'status'],
            'create_category_with_raw' => ['file_id', 'name', 'description', 'entry_description'],
            'upsert_raw_reference' => ['file_id', 'category_id', 'description'],
            'confirm_inbox_file' => ['path'],
            'confirm_outbox_file' => ['file_id'],
            'register_artifact_mutation' => ['mutation_id', 'operation', 'payload_hash', 'expected_fence'],
            'project_artifact', 'mutation_status' => ['mutation_id'],
            'request_artifact_reference' => ['mutation_id', 'artifact_id', 'category_id', 'expected_revision', 'description'],
            'remove_artifact_reference' => ['artifact_id', 'category_id'],
            'finish_operation' => ['status', 'phases'],
            default => [],
        };
        $rules = ['project_id' => ['required', 'string', 'max:30'], 'api_key_id' => ['required', 'string', 'max:30'], 'workspace_id' => ['required', 'string', 'max:40'], 'user_id' => ['prohibited'], 'actor' => ['required', 'array:operation_id,claim_token,fence,phase,chat_id,turn_id,file_id,attempt_id,attempt_fence'], 'action' => ['required', 'string'], 'arguments' => ['present', 'array']];
        foreach (['file_id', 'path', 'category_id', 'name', 'description', 'entry_description', 'mutation_id', 'operation', 'payload_hash', 'artifact_id', 'ffs_handle', 'status', 'owner_nonce', 'source_checksum', 'model', 'prompt_version', 'invocation_id', 'error_code'] as $field) {
            $rules['arguments.'.$field] = ['sometimes', 'nullable', 'string'];
        }
        $rules['arguments.source_checksum'] = ['sometimes', 'nullable', 'regex:/^[a-f0-9]{64}$/D'];
        foreach (['expected_fence', 'expected_revision', 'catalog_revision', 'source_revision', 'from', 'to'] as $field) {
            $rules['arguments.'.$field] = ['sometimes', 'integer', 'min:0'];
        }
        $rules['arguments.expected_checksum'] = ['sometimes', 'nullable', 'regex:/^[a-f0-9]{64}$/D'];
        $rules['arguments.renew_lease'] = ['sometimes', 'boolean'];
        $rules['arguments.invocable'] = ['sometimes', 'boolean'];
        $rules['arguments.all'] = ['sometimes', 'boolean'];
        $rules['arguments.type'] = ['sometimes', 'in:raw,artifact'];
        $rules['arguments.phases'] = ['sometimes', 'array'];
        $rules['arguments.error_code'] = ['sometimes', 'nullable', 'string', 'max:120'];
        foreach ($required as $field) {
            $rules['arguments.'.$field] = ['required', in_array($field, ['expected_fence', 'expected_revision'], true) ? 'integer' : ($field === 'phases' ? 'array' : 'string')];
        }
        if ($this->input('action') === 'fail_source_summary') {
            $rules['arguments.status'] = ['required', 'in:failed,outcome_unknown'];
        }

        return $rules;
    }
}
