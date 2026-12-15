<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Image;

use App\Services\Media\ImageSummaryCursorCodec;
use Closure;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Rule;
use Illuminate\Validation\Validator;

final class IndexGenerationsImageRequest extends FormRequest
{
    private const array ALLOWED_STATUSES = [
        'accepted',
        'submitted',
        'queued',
        'processing',
        'succeeded',
        'failed',
        'cancelled',
        'in_progress',
        'expired_without_result',
    ];

    public function authorize(): bool
    {
        return true;
    }

    public function withValidator(Validator $validator): void
    {
        $validator->after(function (Validator $validator): void {
            $after = $this->input('created_after');
            $before = $this->input('created_before');

            if (! is_string($after) || ! is_string($before)) {
                return;
            }

            $parsedAfter = ImageSummaryCursorCodec::parseRfc3339($after);
            $parsedBefore = ImageSummaryCursorCodec::parseRfc3339($before);

            if ($parsedAfter === null || $parsedBefore === null) {
                return;
            }

            if (! $parsedAfter->isBefore($parsedBefore)) {
                $validator->errors()->add('created_after', 'The created_after field must be before created_before.');
            }
        });
    }

    public function rules(): array
    {
        $rfc3339Rule = static function (string $attribute, mixed $value, Closure $fail): void {
            if (! is_string($value) || ImageSummaryCursorCodec::parseRfc3339($value) === null) {
                $fail('The '.$attribute.' field must be a valid RFC 3339 timestamp.');
            }
        };

        $cursorRule = static function (string $attribute, mixed $value, Closure $fail): void {
            if (! is_string($value) || ImageSummaryCursorCodec::decode($value) === null) {
                $fail('The '.$attribute.' field is invalid.');
            }
        };

        return [
            'status' => ['nullable', 'string', Rule::in(self::ALLOWED_STATUSES)],
            'model' => ['nullable', 'string', 'max:255'],
            'created_after' => ['nullable', 'string', $rfc3339Rule],
            'created_before' => ['nullable', 'string', $rfc3339Rule],
            'cursor' => ['nullable', 'string', 'max:512', $cursorRule],
            'per_page' => ['nullable', 'integer', 'min:1', 'max:50'],
        ];
    }
}
