<?php

declare(strict_types=1);

namespace App\Actions\v1\ChatCron;

use App\Exceptions\CronApiException;
use App\Http\Requests\v1\ChatCron\UpdateChatCronRequest;
use App\Http\Resources\v1\ChatCron\ChatCronResource;
use App\Models\ChatCron;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronGuardService;
use App\Services\ChatCron\ChatCronLocking;
use App\Services\ChatCron\ChatCronSchedule;
use App\Services\ChatCron\ChatCronScheduleCursor;
use App\Services\ChatCron\ChatCronScheduleFactory;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Carbon\CarbonImmutable;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use InvalidArgumentException;
use Lorisleiva\Actions\Concerns\AsAction;
use RuntimeException;

final class UpdateChatCronAction
{
    use AsAction;

    public function handle(Collection $data, ChatCron $cron, ChatCronGuardService $guards, ChatCronLocking $locking): ChatCron
    {
        $result = DB::transaction(function () use ($data, $cron, $locking): array {
            $locked = $locking->lockCron($cron->getKey());

            if ($locked === null || $locked->status !== ChatCronStatus::Active) {
                throw CronApiException::conflict('cron_not_active');
            }

            try {
                $schedule = $this->schedule($locked, $data);
            } catch (InvalidArgumentException|RuntimeException) {
                throw CronApiException::conflict('cron_schedule_invalid');
            }

            if ($schedule->repeatCount() !== null && $schedule->repeatCount() < $locked->scheduled_count) {
                throw CronApiException::conflict('cron_schedule_invalid');
            }

            $attributes = $data->only([
                'prompt',
                'interval_minutes',
                'daily_at',
                'timezone',
                'start_at',
                'repeat_count',
                'until',
            ])->all();

            if ($data->has('target_mode')) {
                $attributes['mode'] = $data->get('target_mode');
            }

            $locked->fill($attributes);

            $next = ChatCronScheduleCursor::nextSlot(
                $schedule,
                $locked->repeat_count,
                $locked->max_until,
                $locked->scheduled_count,
            );

            $locked->forceFill([
                'next_due_at' => $next,
                'status' => $next === null ? ChatCronStatus::Completed : ChatCronStatus::Active,
            ]);

            if ($next === null) {
                $locked->prompt = '';
            }

            $locked->save();

            return [$locked, $next === null ? $locked->origin_chat_id : null];
        });

        if ($result[1] !== null) {
            $guards->releaseForChat($result[1]);
        }

        return $result[0];
    }

    public function asController(
        UpdateChatCronRequest $request,
        Workspace $workspace,
        ChatCron $cron,
        ChatCronGuardService $guards,
        ChatCronLocking $locking,
    ): ChatCronResource {
        return new ChatCronResource($this->handle(collect($request->validated()), $cron, $guards, $locking));
    }

    private function schedule(ChatCron $cron, Collection $data): ChatCronSchedule
    {
        $createdAt = CarbonImmutable::instance($cron->created_at)->utc();
        $maxUntil = CarbonImmutable::instance($cron->max_until)->utc();

        return ChatCronSchedule::create([
            'interval_minutes' => $data->has('interval_minutes') ? $data->get('interval_minutes') : $cron->interval_minutes,
            'daily_at' => $data->has('daily_at') ? $data->get('daily_at') : $cron->daily_at,
            'timezone' => $data->has('timezone') ? $data->get('timezone') : $cron->timezone,
            'start_at' => $data->has('start_at') ? $data->get('start_at') : $cron->start_at?->toIso8601String(),
            'repeat_count' => $data->has('repeat_count') ? $data->get('repeat_count') : $cron->repeat_count,
            'until' => $data->has('until') ? $data->get('until') : $cron->until?->toIso8601String(),
        ], $createdAt, ChatCronScheduleFactory::durationDays($createdAt, $maxUntil));
    }
}
