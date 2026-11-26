<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\ChatCron;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Illuminate\Database\Eloquent\Factories\Factory;

class ChatCronOccurrenceFactory extends Factory
{
    public function definition(): array
    {
        return [
            'cron_id' => ChatCron::factory(),
            'project_id' => fn (array $attributes): string => ChatCron::query()->findOrFail($attributes['cron_id'])->project_id,
            'api_key_id' => fn (array $attributes): string => ChatCron::query()->findOrFail($attributes['cron_id'])->api_key_id,
            'execution_api_key_id' => null,
            'scheduled_at' => now(),
            'prompt' => fake()->sentence(),
            'settings' => fn (array $attributes): array => $this->settingsForCron($attributes),
            'status' => ChatCronOccurrenceStatus::Pending->value,
            'attempts' => 0,
            'lease_token' => null,
            'lease_expires_at' => null,
            'retry_at' => null,
            'destination_chat_id' => null,
            'turn_id' => null,
            'dispatch_mode' => null,
            'last_error_code' => null,
        ];
    }

    private function settingsForCron(array $attributes): array
    {
        $cron = ChatCron::query()->findOrFail($attributes['cron_id']);

        return [
            'interval_minutes' => $cron->interval_minutes,
            'daily_at' => $cron->daily_at,
            'timezone' => $cron->timezone,
            'start_at' => $cron->start_at?->toIso8601String(),
            'target_mode' => $cron->mode->value,
            'repeat_count' => $cron->repeat_count,
            'until' => $cron->until?->toIso8601String(),
        ];
    }

    public function delivered(): static
    {
        return $this->state(fn (): array => [
            'status' => ChatCronOccurrenceStatus::Delivered->value,
            'execution_api_key_id' => fn (array $attributes): string => ChatCron::query()
                ->findOrFail($attributes['cron_id'])
                ->api_key_id,
        ]);
    }

    public function failed(): static
    {
        return $this->state(fn (): array => [
            'status' => ChatCronOccurrenceStatus::Failed->value,
        ]);
    }

    public function cancelled(): static
    {
        return $this->state(fn (): array => [
            'status' => ChatCronOccurrenceStatus::Cancelled->value,
        ]);
    }
}
