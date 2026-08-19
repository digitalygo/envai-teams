<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Completion;

use App\Models\Completion;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class GetCompletionRequest extends FormRequest
{
    public function authorize(): bool
    {
        $completion = $this->route('completion');

        return $completion instanceof Completion && Gate::allows('view', $completion);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
