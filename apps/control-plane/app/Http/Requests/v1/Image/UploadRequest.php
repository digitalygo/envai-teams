<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Image;

use Illuminate\Foundation\Http\FormRequest;

final class UploadRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    /**
     * @return array<string, array<int, string>|string>
     */
    public function rules(): array
    {
        return [
            'file' => ['required', 'file', 'image', 'mimes:png,jpeg,webp,gif', 'max:10240'],
        ];
    }

    /**
     * @return array<string, string>
     */
    public function messages(): array
    {
        return [
            'file.required' => 'The file field is required.',
            'file.image' => 'The file must be an image.',
            'file.mimes' => 'The file must be of type: png, jpeg, webp, gif.',
            'file.max' => 'The file must not be larger than 10 MB.',
        ];
    }
}
