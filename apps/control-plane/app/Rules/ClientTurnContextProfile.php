<?php

declare(strict_types=1);

namespace App\Rules;

use Illuminate\Validation\ValidationException;

final class ClientTurnContextProfile
{
    private const MARKER = 'client_turn_context_v1';

    public static function present(mixed $config): bool
    {
        return is_array($config) && array_key_exists(self::MARKER, $config);
    }

    public static function validate(array $agent): array
    {
        $config = $agent['config'] ?? [];
        if (! self::present($config)) {
            return $agent;
        }
        $permissions = $agent['permissions'] ?? [];
        $required = ['read', 'list', 'stat', 'write', 'write_skills', 'delete_file', 'execute', 'calculator', 'websearch', 'webfetch', 'unit_converter', 'generate_image', 'register_artifact', 'cron', 'set_chat_title'];
        $valid = $config === [self::MARKER => true]
            && array_key_exists('system_prompt', $agent)
            && in_array($agent['system_prompt'], ['', null], true)
            && ($agent['model'] ?? null) === null
            && ($agent['mode'] ?? null) === 'primary'
            && ($agent['tools_enabled'] ?? []) === []
            && ($agent['external_tools_enabled'] ?? []) === []
            && ($agent['can_write_knowledge'] ?? false) === false
            && ($agent['can_write_skills'] ?? false) === false
            && is_array($permissions)
            && array_diff($required, array_keys($permissions)) === []
            && array_filter($permissions, fn (mixed $value): bool => $value !== false) === [];
        if (! $valid) {
            throw ValidationException::withMessages(['config' => 'The client turn context profile requires a standalone client-only primary agent with an empty system prompt and all server permissions disabled.']);
        }
        $agent['system_prompt'] = '';

        return $agent;
    }

    public static function assertUnchangedKind(mixed $original, mixed $next): void
    {
        if (self::present($original) !== self::present($next)) {
            throw ValidationException::withMessages(['config' => 'The client turn context profile is fixed at creation.']);
        }
    }
}
