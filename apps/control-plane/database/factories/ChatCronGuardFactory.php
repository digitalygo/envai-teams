<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\ChatCron;
use Illuminate\Database\Eloquent\Factories\Factory;

class ChatCronGuardFactory extends Factory
{
    public function definition(): array
    {
        return [
            'cron_id' => ChatCron::factory(),
            'protected_chat_id' => fn (array $attributes): string => ChatCron::query()
                ->findOrFail($attributes['cron_id'])
                ->origin_chat_id,
        ];
    }
}
