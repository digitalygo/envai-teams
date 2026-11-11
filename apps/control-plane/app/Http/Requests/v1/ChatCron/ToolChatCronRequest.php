<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatCron;

use App\Rules\CronPrompt;
use App\Services\ChatCron\ChatCronSchedule;
use Carbon\CarbonImmutable;
use Closure;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Rule;
use Illuminate\Validation\Validator;
use InvalidArgumentException;

final class ToolChatCronRequest extends FormRequest
{
    private const array ROUTING_FIELDS = [
        'project_id',
        'api_key_id',
        'workspace_id',
        'origin_chat_id',
        'agent_id',
        'turn_id',
        'call_id',
        'claim_token',
        'fence',
        'args',
    ];

    public function authorize(): bool
    {
        return true;
    }

    public function rules(): array
    {
        return [
            'project_id' => ['required', 'string', 'max:30'],
            'api_key_id' => ['required', 'string', 'max:30'],
            'workspace_id' => ['required', 'string', 'max:30'],
            'origin_chat_id' => ['required', 'string', 'max:30'],
            'agent_id' => ['required', 'string', 'max:31'],
            'turn_id' => ['required', 'string', 'max:128'],
            'call_id' => ['required', 'string', 'max:128'],
            'claim_token' => ['required', 'string', 'min:1', 'max:128'],
            'fence' => ['required', 'integer', 'min:1', 'max:'.PHP_INT_MAX],
            'args' => [
                'required',
                'array',
                static function (string $attribute, mixed $value, Closure $fail): void {
                    if (! is_array($value)) {
                        return;
                    }

                    $allowedFields = match ($value['action'] ?? null) {
                        'create' => ['action', 'prompt', 'target_mode', 'interval_minutes', 'daily_at', 'timezone', 'start_at', 'repeat_count', 'until'],
                        'list' => ['action'],
                        'cancel' => ['action', 'cron_id'],
                        default => ['action'],
                    };

                    if (array_diff(array_keys($value), $allowedFields) !== []) {
                        $fail('The args field contains unsupported properties.');
                    }
                },
            ],
            'args.action' => ['required', 'string', Rule::in(['create', 'list', 'cancel'])],
            'args.prompt' => ['required_if:args.action,create', 'string', new CronPrompt],
            'args.target_mode' => ['sometimes', 'string', Rule::in(['same_chat', 'new_chat'])],
            'args.interval_minutes' => ['sometimes', 'nullable', 'integer', 'min:1'],
            'args.daily_at' => ['sometimes', 'nullable', 'string', 'regex:/^(?:[01][0-9]|2[0-3]):[0-5][0-9]$/'],
            'args.timezone' => [
                'sometimes',
                'nullable',
                'string',
                static function (string $attribute, mixed $value, Closure $fail): void {
                    if ($value === null) {
                        return;
                    }

                    if (! is_string($value) || ! in_array($value, timezone_identifiers_list(), true)) {
                        $fail('The :attribute must be a valid IANA timezone identifier.');
                    }
                },
            ],
            'args.start_at' => ['sometimes', 'nullable', 'string', 'max:64'],
            'args.repeat_count' => ['sometimes', 'nullable', 'integer', 'min:1'],
            'args.until' => ['sometimes', 'nullable', 'string', 'max:64'],
            'args.cron_id' => ['required_if:args.action,cancel', 'string', 'max:31'],
        ];
    }

    public function after(): array
    {
        return [
            function (Validator $validator): void {
                $unknownRoutingFields = array_diff(array_keys($this->all()), self::ROUTING_FIELDS);

                if ($unknownRoutingFields !== []) {
                    $validator->errors()->add('request', 'The request contains unsupported properties.');
                }

                if ($this->input('args.action') !== 'create') {
                    return;
                }

                $args = $this->input('args');

                if (! is_array($args)) {
                    return;
                }

                try {
                    ChatCronSchedule::create([
                        'interval_minutes' => $args['interval_minutes'] ?? null,
                        'daily_at' => $args['daily_at'] ?? null,
                        'timezone' => $args['timezone'] ?? null,
                        'start_at' => $args['start_at'] ?? null,
                        'repeat_count' => $args['repeat_count'] ?? null,
                        'until' => $args['until'] ?? null,
                    ], CarbonImmutable::now()->utc(), null);
                } catch (InvalidArgumentException $e) {
                    $validator->errors()->add('args', $e->getMessage());
                }
            },
        ];
    }
}
