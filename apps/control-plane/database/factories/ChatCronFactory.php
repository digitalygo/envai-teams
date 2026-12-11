<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\Workspace;
use App\Services\ChatCron\Enums\ChatCronMode;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Factories\Factory;

class ChatCronFactory extends Factory
{
    protected $model = ChatCron::class;

    public function definition(): array
    {
        $anchor = now();

        return [
            'workspace_id' => Workspace::factory(),
            'project_id' => fn (array $attributes): string => Workspace::query()
                ->findOrFail($attributes['workspace_id'])
                ->project_id,
            'api_key_id' => fn (array $attributes): string => ApiKey::factory()->create([
                'project_id' => $attributes['project_id'],
            ])->getKey(),
            'origin_chat_id' => fn (array $attributes): string => Chat::factory()->create([
                'workspace_id' => $attributes['workspace_id'],
                'project_id' => $attributes['project_id'],
            ])->getKey(),
            'team_id' => fn (array $attributes): string => Chat::query()
                ->findOrFail($attributes['origin_chat_id'])
                ->team_id,
            'mode' => ChatCronMode::SameChat->value,
            'prompt' => fake()->sentence(),
            'interval_minutes' => 60,
            'daily_at' => null,
            'timezone' => null,
            'start_at' => null,
            'repeat_count' => 10,
            'until' => null,
            'status' => ChatCronStatus::Active->value,
            'scheduled_count' => 0,
            'delivery_count' => 0,
            'created_at' => $anchor,
            'next_due_at' => fn (array $attributes): CarbonImmutable => CarbonImmutable::parse($attributes['created_at'])->utc(),
            'max_until' => fn (array $attributes): CarbonImmutable => CarbonImmutable::parse($attributes['created_at'])->utc()->addDays((int) config('envai.crons.max_duration_days')),
            'turn_id' => null,
            'call_id' => null,
        ];
    }

    public function forChat(Chat $chat): static
    {
        return $this->state(fn (): array => [
            'project_id' => $chat->project_id,
            'api_key_id' => ApiKey::factory()->create(['project_id' => $chat->project_id])->getKey(),
            'workspace_id' => $chat->workspace_id,
            'origin_chat_id' => $chat->getKey(),
            'team_id' => $chat->team_id,
        ]);
    }

    public function daily(string $at = '08:00', string $timezone = 'UTC'): static
    {
        return $this->state(fn (): array => [
            'interval_minutes' => null,
            'daily_at' => $at,
            'timezone' => $timezone,
        ]);
    }

    public function newChat(): static
    {
        return $this->state(fn (): array => [
            'mode' => ChatCronMode::NewChat->value,
        ]);
    }

    public function completed(): static
    {
        return $this->state(fn (): array => [
            'status' => ChatCronStatus::Completed->value,
        ]);
    }

    public function cancelled(): static
    {
        return $this->state(fn (): array => [
            'status' => ChatCronStatus::Cancelled->value,
        ]);
    }
}
