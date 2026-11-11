<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectSkill;

use App\Models\ProjectSkill;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexProjectSkillRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('viewAny', ProjectSkill::class);
    }

    public function rules(): array
    {
        return [];
    }
}
