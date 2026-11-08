<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ProjectTool;

use App\Models\ProjectTool;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class DeleteProjectToolRequest extends FormRequest
{
    public function authorize(): bool
    {
        $tool = $this->route('tool');

        return $tool instanceof ProjectTool && Gate::allows('delete', $tool);
    }

    public function rules(): array
    {
        return [];
    }
}
