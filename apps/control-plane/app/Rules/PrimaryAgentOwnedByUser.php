<?php

declare(strict_types=1);

namespace App\Rules;

use App\Models\AgentDefinition;
use App\Models\User;
use Closure;
use Illuminate\Contracts\Validation\ValidationRule;

final class PrimaryAgentOwnedByUser implements ValidationRule
{
    public function __construct(private readonly User $user) {}

    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        $exists = AgentDefinition::query()
            ->whereKey($value)
            ->where('user_id', $this->user->getKey())
            ->where('mode', 'primary')
            ->exists();

        if (! $exists) {
            $fail('The selected agent definition must be a primary agent owned by you.');
        }
    }
}
