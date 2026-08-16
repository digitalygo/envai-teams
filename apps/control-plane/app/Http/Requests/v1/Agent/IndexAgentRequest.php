<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Agent;

use App\Models\AgentDefinition;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexAgentRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('viewAny', AgentDefinition::class);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
