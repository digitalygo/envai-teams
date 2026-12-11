<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\User;
use Illuminate\Database\Eloquent\Factories\Factory;
use Illuminate\Support\Str;

class CompanyInvitationFactory extends Factory
{
    protected $model = CompanyInvitation::class;

    public function definition(): array
    {
        return [
            'company_id' => Company::factory(),
            'email' => fake()->unique()->safeEmail(),
            'role' => CompanyRole::User,
            'token_hash' => hash('sha256', (string) Str::ulid()),
            'expires_at' => now()->addDays(7),
            'status' => CompanyInvitationStatus::Pending,
            'accepted_user_id' => null,
            'accepted_at' => null,
            'invited_by_user_id' => null,
        ];
    }

    public function revoked(): static
    {
        return $this->state(fn (): array => [
            'status' => CompanyInvitationStatus::Revoked,
        ]);
    }

    public function expired(): static
    {
        return $this->state(fn (): array => [
            'status' => CompanyInvitationStatus::Expired,
            'expires_at' => now()->subDay(),
        ]);
    }

    public function accepted(?User $user = null): static
    {
        return $this->state(function () use ($user): array {
            $user ??= User::factory()->create();

            return [
                'status' => CompanyInvitationStatus::Accepted,
                'accepted_user_id' => $user->getKey(),
                'accepted_at' => now(),
            ];
        });
    }
}
