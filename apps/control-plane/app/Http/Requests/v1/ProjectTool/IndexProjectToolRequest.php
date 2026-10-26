<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectTool;

use App\Models\ProjectTool;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexProjectToolRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('viewAny', ProjectTool::class);
    }

    public function rules(): array
    {
        return [];
    }
}
