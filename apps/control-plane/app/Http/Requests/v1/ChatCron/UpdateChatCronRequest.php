<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatCron;

use App\Models\ChatCron;
use App\Models\Workspace;
use App\Rules\CronPrompt;
use App\Services\ChatCron\ChatCronSchedule;
use App\Services\ChatCron\ChatCronScheduleFactory;
use App\Services\ChatCron\Enums\ChatCronMode;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Carbon\CarbonImmutable;
use Closure;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;
use Illuminate\Validation\Rule;
use Illuminate\Validation\Validator;
use InvalidArgumentException;
use RuntimeException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class UpdateChatCronRequest extends FormRequest
{
    public function authorize(): bool
    {
        $cron = $this->route('cron');
        $workspace = $this->route('workspace');
        if (! $cron instanceof ChatCron || ! $workspace instanceof Workspace || $this->user() === null) {
            return false;
        }

        if ($cron->project_id !== $workspace->project_id || $cron->workspace_id !== $workspace->getKey()) {
            throw new NotFoundHttpException;
        }

        return Gate::allows('update', $cron);
    }

    public function rules(): array
    {
        return [
            'target_mode' => ['sometimes', 'string', Rule::in([ChatCronMode::SameChat->value, ChatCronMode::NewChat->value])],
            'prompt' => ['sometimes', 'string', new CronPrompt],
            'interval_minutes' => ['sometimes', 'nullable', 'integer', 'min:1'],
            'daily_at' => ['sometimes', 'nullable', 'string', 'regex:/^(?:[01][0-9]|2[0-3]):[0-5][0-9]$/'],
            'timezone' => [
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
            'start_at' => ['sometimes', 'nullable', 'string', 'max:64'],
            'repeat_count' => ['sometimes', 'nullable', 'integer', 'min:1'],
            'until' => ['sometimes', 'nullable', 'string', 'max:64'],
            'workspace_id' => ['prohibited'],
            'project_id' => ['prohibited'],
            'api_key_id' => ['prohibited'],
            'execution_api_key_id' => ['prohibited'],
            'user_id' => ['prohibited'],
            'origin_chat_id' => ['prohibited'],
            'team_id' => ['prohibited'],
            'mode' => ['prohibited'],
            'status' => ['prohibited'],
            'scheduled_count' => ['prohibited'],
            'delivery_count' => ['prohibited'],
            'next_due_at' => ['prohibited'],
            'max_until' => ['prohibited'],
            'created_at' => ['prohibited'],
            'updated_at' => ['prohibited'],
            'turn_id' => ['prohibited'],
            'call_id' => ['prohibited'],
        ];
    }

    public function after(): array
    {
        return [
            function (Validator $validator): void {
                $cron = $this->route('cron');

                if (! $cron instanceof ChatCron) {
                    return;
                }

                if ($cron->status !== ChatCronStatus::Active) {
                    return;
                }

                $data = $this->validated();
                $createdAt = CarbonImmutable::instance($cron->created_at)->utc();
                $maxUntil = CarbonImmutable::instance($cron->max_until)->utc();

                try {
                    $days = ChatCronScheduleFactory::durationDays($createdAt, $maxUntil);
                    $schedule = ChatCronSchedule::create([
                        'interval_minutes' => array_key_exists('interval_minutes', $data) ? $data['interval_minutes'] : $cron->interval_minutes,
                        'daily_at' => array_key_exists('daily_at', $data) ? $data['daily_at'] : $cron->daily_at,
                        'timezone' => array_key_exists('timezone', $data) ? $data['timezone'] : $cron->timezone,
                        'start_at' => array_key_exists('start_at', $data) ? $data['start_at'] : $cron->start_at?->toIso8601String(),
                        'repeat_count' => array_key_exists('repeat_count', $data) ? $data['repeat_count'] : $cron->repeat_count,
                        'until' => array_key_exists('until', $data) ? $data['until'] : $cron->until?->toIso8601String(),
                    ], $createdAt, $days);
                } catch (InvalidArgumentException|RuntimeException $e) {
                    $validator->errors()->add('schedule', $e->getMessage());

                    return;
                }

                if (! $schedule->maxUntil()->equalTo($maxUntil)) {
                    $validator->errors()->add('schedule', 'The schedule exceeds the original maximum duration.');

                    return;
                }

                if (array_key_exists('repeat_count', $data)
                    && $data['repeat_count'] !== null
                    && $data['repeat_count'] < $cron->scheduled_count) {
                    $validator->errors()->add('repeat_count', 'The repeat count cannot be lower than the number of scheduled occurrences.');
                }

                if (array_key_exists('until', $data) && $data['until'] !== null && ! CarbonImmutable::parse($data['until'])->isFuture()) {
                    $validator->errors()->add('until', 'The until timestamp must be in the future.');
                }
            },
        ];
    }
}
