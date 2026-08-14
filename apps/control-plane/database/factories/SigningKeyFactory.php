<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\SigningKey;
use Illuminate\Database\Eloquent\Factories\Factory;
use Illuminate\Support\Str;

/**
 * @extends Factory<SigningKey>
 */
class SigningKeyFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        return [
            'algorithm' => 'EdDSA',
            'public_key' => $this->pem('PUBLIC KEY'),
            'private_key' => $this->pem('PRIVATE KEY'),
            'is_active' => false,
            'activated_at' => null,
        ];
    }

    public function active(): static
    {
        return $this->state(fn (): array => [
            'is_active' => true,
            'activated_at' => now(),
        ]);
    }

    private function pem(string $label): string
    {
        $body = base64_encode(Str::random(32));

        return "-----BEGIN {$label}-----\n{$body}\n-----END {$label}-----";
    }
}
