<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Model;

use App\Models\LlmModel;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Gate;

final class IndexModelRequest extends FormRequest
{
    public function authorize(): bool
    {
        return Gate::allows('viewAny', LlmModel::class);
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [];
    }
}
