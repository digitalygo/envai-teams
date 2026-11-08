<?php

declare(strict_types=1);

namespace App\Rules;

use App\Models\AgentDefinition;
use App\Services\Tenancy\ProjectContext;
use Closure;
use Illuminate\Contracts\Validation\ValidationRule;

final class PrimaryAgentInProject implements ValidationRule
{
    public function __construct(private readonly ProjectContext $context) {}

    public function validate(string $attribute, mixed $value, Closure $fail): void
    {
        $exists = AgentDefinition::query()
            ->whereKey($value)
            ->where('project_id', $this->context->projectId())
            ->where('mode', 'primary')
            ->exists();

        if (! $exists) {
            $fail('The selected agent definition must be a primary agent of this project.');
        }
    }
}
