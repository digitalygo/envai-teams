<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatCronOccurrence;

use Illuminate\Foundation\Http\FormRequest;

final class ResolveChatCronOccurrenceRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    public function rules(): array
    {
        return [
            'lease_token' => ['required', 'string', 'max:64'],
        ];
    }
}
