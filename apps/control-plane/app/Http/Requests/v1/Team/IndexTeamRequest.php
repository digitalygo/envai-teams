<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Team;

use App\Models\Team;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexTeamRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('viewAny', Team::class);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
