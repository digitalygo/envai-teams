<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\ImageGenerationRequestRecord;
use App\Models\User;
use App\Services\AI\Enums\GenerationStatus;
use DateTimeInterface;
use Illuminate\Database\Eloquent\Factories\Factory;
use Illuminate\Support\Carbon;
use Illuminate\Support\Str;

/**
 * @extends Factory<ImageGenerationRequestRecord>
 */
class ImageGenerationRequestRecordFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        $createdAt = now()->startOfSecond();

        return [
            'user_id' => User::factory(),
            'status' => GenerationStatus::Accepted,
            'provider' => 'replicate',
            'model' => 'google/nano-banana-2',
            'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
            'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
            'webhook_url' => 'https://example.com/webhook',
            'callback_token' => (string) Str::uuid(),
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
            'expires_at' => $createdAt->copy()->addHours(2),
        ];
    }

    public function expiringAt(DateTimeInterface $expiresAt): static
    {
        $createdAt = Carbon::instance($expiresAt)->startOfSecond()->subHours(2);

        return $this->state(fn (): array => [
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
            'expires_at' => $createdAt->copy()->addHours(2),
        ]);
    }

    public function expired(): static
    {
        return $this->expiringAt(now()->subSecond());
    }
}
