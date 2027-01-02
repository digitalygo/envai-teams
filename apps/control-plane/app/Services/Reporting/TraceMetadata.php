<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use App\Services\ModelCatalog\ReasoningEfforts;

final class TraceMetadata
{
    public const array DATA_KEYS = [
        'usage', 'cost', 'cost_usd', 'finish_reason', 'code', 'call_id', 'tool_name',
        'kind', 'status', 'duration_ms', 'duration', 'reason', 'model', 'role', 'mode',
        'parent_id', 'instance_id', 'child_instance_id', 'artifact_id', 'media_type',
        'size', 'is_error', 'turn_id', 'chat_usage', 'chat_cost',
        'reasoning_effort', 'requested_reasoning_effort',
    ];

    public const array AGENT_KEYS = ['id', 'role', 'mode', 'parent_id', 'instance_id'];

    public const array ENVELOPE_KEYS = [
        'v', 'accepted_protocol_version', 'event_id', 'event_type', 'occurred_at', 'data',
    ];

    public const array CONTENT_KEYS = [
        'text', 'delta', 'input', 'output', 'result', 'arguments', 'args', 'plan',
        'summary', 'new_context', 'content', 'sig', 'signature', 'title', 'name',
        'message', 'prompt', 'prompts', 'transcript', 'markdown', 'tool_output',
        'output_text', 'email', 'password', 'token', 'secret', 'invite',
    ];

    public function decode(mixed $value): array
    {
        if (is_array($value)) {
            return $value;
        }

        if (! is_string($value) || $value === '') {
            return [];
        }

        $decoded = json_decode($value, true, 64, JSON_THROW_ON_ERROR);

        return is_array($decoded) ? $decoded : [];
    }

    public function sanitizeData(array $value): array
    {
        return $this->sanitize($value, self::DATA_KEYS);
    }

    public function sanitizeAgent(array $value): array
    {
        return $this->sanitize($value, self::AGENT_KEYS);
    }

    public function sanitizeTerminalPayload(mixed $value): array
    {
        $payload = $this->decode($value);
        $sanitized = [];

        foreach (self::ENVELOPE_KEYS as $key) {
            if (! array_key_exists($key, $payload) || $this->isContentKey($key)) {
                continue;
            }

            $sanitized[$key] = $key === 'data' && is_array($payload[$key])
                ? $this->sanitizeData($payload[$key])
                : $this->sanitizeValue($payload[$key]);
        }

        return $sanitized;
    }

    private function sanitize(array $value, array $allowed): array
    {
        $result = [];

        foreach ($value as $key => $item) {
            if (! is_string($key) || ! in_array($key, $allowed, true) || $this->isContentKey($key)) {
                continue;
            }

            if (in_array($key, ['reasoning_effort', 'requested_reasoning_effort'], true)) {
                $effort = ReasoningEfforts::recorded($item);
                if ($effort !== null) {
                    $result[$key] = $effort;
                }

                continue;
            }

            $result[$key] = $this->sanitizeValue($item);
        }

        return $result;
    }

    private function sanitizeValue(mixed $value): mixed
    {
        if (! is_array($value)) {
            return $value;
        }

        $result = [];

        foreach ($value as $key => $item) {
            if (is_string($key) && $this->isContentKey($key)) {
                continue;
            }

            $result[$key] = $this->sanitizeValue($item);
        }

        return $result;
    }

    private function isContentKey(string $key): bool
    {
        return in_array($key, self::CONTENT_KEYS, true);
    }
}
