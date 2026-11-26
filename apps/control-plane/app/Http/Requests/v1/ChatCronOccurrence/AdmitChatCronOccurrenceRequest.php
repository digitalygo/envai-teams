<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\ChatCronOccurrence;

use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Rule;

final class AdmitChatCronOccurrenceRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    public function rules(): array
    {
        return [
            'lease_token' => ['required', 'string', 'max:64'],
            'turn_id' => ['required', 'string', 'max:128'],
            'execution_api_key_id' => ['required', 'string', 'max:30'],
            'dispatch_mode' => ['required', 'string', Rule::in([
                ChatCronDispatchMode::TurnStarted->value,
                ChatCronDispatchMode::TurnInjected->value,
            ])],
        ];
    }
}
