<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\UserTool;

use App\Models\UserTool;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexUserToolRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('viewAny', UserTool::class);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
