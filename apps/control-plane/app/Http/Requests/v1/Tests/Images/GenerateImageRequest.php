<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Tests\Images;

use Illuminate\Foundation\Http\FormRequest;

final class GenerateImageRequest extends FormRequest
{
    public function authorize(): bool
    {
        return app()->environment(['local', 'testing']);
    }

    /**
     * @return array<string, array<int, string>|string>
     */
    public function rules(): array
    {
        return [
            'files' => ['required', 'array', 'min:1', 'max:4'],
            'files.*' => ['file', 'image', 'max:10240'],
            'prompt' => ['required', 'string', 'max:5000'],
            'model_code' => ['required', 'string', 'max:255'],
        ];
    }
}
