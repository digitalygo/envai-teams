<?php

declare(strict_types=1);

namespace App\Http\Requests\v1\Image;

use App\Models\ImageUploadRecord;
use App\Services\AI\Helpers\HostDnsValidator;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Support\Facades\Storage;
use Illuminate\Validation\Validator;

final class GenerateRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    protected function prepareForValidation(): void
    {
        if ($this->has('prompt') && is_string($this->input('prompt'))) {
            $this->merge([
                'prompt' => trim($this->input('prompt')),
            ]);
        }
    }

    /**
     * @return array<string, array<int, string>>
     */
    public function rules(): array
    {
        return [
            'model' => ['required', 'string', 'max:255'],
            'prompt' => ['required', 'string', 'max:5000'],
            'webhook_url' => ['required', 'string', 'url:https', 'max:2048'],
            'input_images' => ['sometimes', 'array', 'list', 'max:10'],
            'input_images.*' => ['array:type,payload,reference,mime_type'],
            'input_images.*.type' => ['required_with:input_images', 'string', 'in:url,base64,upload_id'],
            'input_images.*.payload' => ['required_with:input_images', 'string', 'max:10485760'],
            'input_images.*.reference' => ['sometimes', 'nullable', 'string', 'max:255'],
            'input_images.*.mime_type' => ['sometimes', 'nullable', 'string', 'in:image/png,image/jpeg,image/webp'],
            'input_image' => ['sometimes', 'array:type,payload,reference,mime_type'],
            'input_image.type' => ['required_with:input_image', 'string', 'in:url,base64,upload_id'],
            'input_image.payload' => ['required_with:input_image', 'string', 'max:10485760'],
            'input_image.reference' => ['sometimes', 'nullable', 'string', 'max:255'],
            'input_image.mime_type' => ['sometimes', 'nullable', 'string', 'in:image/png,image/jpeg,image/webp'],
            'mask_image' => ['sometimes', 'array:type,payload,reference,mime_type'],
            'mask_image.type' => ['required_with:mask_image', 'string', 'in:url,base64,upload_id'],
            'mask_image.payload' => ['required_with:mask_image', 'string', 'max:10485760'],
            'mask_image.reference' => ['sometimes', 'nullable', 'string', 'max:255'],
            'mask_image.mime_type' => ['sometimes', 'nullable', 'string', 'in:image/png,image/jpeg,image/webp'],
            'objects_image' => ['sometimes', 'array:type,payload,reference,mime_type'],
            'objects_image.type' => ['required_with:objects_image', 'string', 'in:url,base64,upload_id'],
            'objects_image.payload' => ['required_with:objects_image', 'string', 'max:10485760'],
            'objects_image.reference' => ['sometimes', 'nullable', 'string', 'max:255'],
            'objects_image.mime_type' => ['sometimes', 'nullable', 'string', 'in:image/png,image/jpeg,image/webp'],
            'resolution' => ['sometimes', 'string', 'in:0.5k,1k,2k,3k,4k'],
            'dimensions' => ['sometimes', 'array:width,height'],
            'dimensions.width' => ['required_with:dimensions', 'integer', 'min:1'],
            'dimensions.height' => ['required_with:dimensions', 'integer', 'min:1'],
            'aspect_ratio' => ['sometimes', 'string', 'in:1:1,16:9,9:16,4:3,3:4,3:2,2:3,21:9,9:21,as_input_image'],
            'format' => ['sometimes', 'string', 'in:png,jpeg,webp,svg'],
            'quality' => ['sometimes', 'integer', 'min:1', 'max:100'],
            'model_settings' => ['sometimes', 'array'],
            'providers' => ['sometimes', 'array', 'min:1', 'distinct'],
            'providers.*' => ['string'],
        ];
    }

    public function after(): array
    {
        return [
            function (Validator $validator): void {
                if (! $this->headers->has('Idempotency-Key')) {
                    return;
                }

                $idempotencyKey = $this->header('Idempotency-Key');
                if (! is_string($idempotencyKey) || $idempotencyKey === '' || strlen($idempotencyKey) > 255) {
                    $validator->errors()->add(
                        'Idempotency-Key',
                        'The Idempotency-Key header must be a non-empty string of at most 255 bytes.',
                    );
                }
            },
            function (Validator $validator): void {
                $allowed = $this->allowedKeys();
                $keys = array_keys($this->all());

                foreach ($keys as $key) {
                    if (! in_array($key, $allowed, true)) {
                        $validator->errors()->add(
                            $key,
                            "The '{$key}' field is not recognized.",
                        );
                    }
                }
            },
            function (Validator $validator): void {
                $url = $this->input('webhook_url');
                if (! is_string($url) || $url === '') {
                    return;
                }

                $parsed = parse_url($url);
                if (! is_array($parsed) || ! isset($parsed['host'])) {
                    return;
                }

                $host = mb_strtolower($parsed['host']);

                if (! isset($parsed['scheme']) || $parsed['scheme'] !== 'https') {
                    $validator->errors()->add(
                        'webhook_url',
                        'The webhook_url must use the HTTPS scheme.',
                    );
                }

                $privatePatterns = [
                    '/^localhost$/i',
                    '/^127\.\d+\.\d+\.\d+$/',
                    '/^10\.\d+\.\d+\.\d+$/',
                    '/^172\.(1[6-9]|2\d|3[01])\.\d+\.\d+$/',
                    '/^192\.168\.\d+\.\d+$/',
                    '/^169\.254\.\d+\.\d+$/',
                    '/^0\.0\.0\.0$/',
                    '/^\[::1\]$/',
                    '/^\[fc00:/',
                    '/^\[fe80:/',
                    '/^metadata\.google\.internal$/i',
                ];

                foreach ($privatePatterns as $pattern) {
                    if (preg_match($pattern, $host)) {
                        $validator->errors()->add(
                            'webhook_url',
                            'The webhook_url must not target private or reserved network addresses.',
                        );

                        break;
                    }
                }
            },
            function (Validator $validator): void {
                $this->validateMutualExclusion($validator);
                $this->validateCompanionFields($validator);
            },
            function (Validator $validator): void {
                $skipUploadAvailability = $this->headers->has('Idempotency-Key');
                $this->validateImageField('input_images', 'input_images', $validator, $skipUploadAvailability);
                $this->validateSingularImageField('input_image', $validator, $skipUploadAvailability);
                $this->validateSingularImageField('mask_image', $validator, $skipUploadAvailability);
                $this->validateSingularImageField('objects_image', $validator, $skipUploadAvailability);
            },
        ];
    }

    private function validateMutualExclusion(Validator $validator): void
    {
        if ($this->has('input_image') && $this->has('input_images')) {
            $validator->errors()->add(
                'input_image',
                "The 'input_image' and 'input_images' fields are mutually exclusive.",
            );
        }

        if ($this->has('mask_image') && $this->has('input_images')) {
            $validator->errors()->add(
                'mask_image',
                "The 'mask_image' field cannot be present when 'input_images' is present.",
            );
        }

        if ($this->has('objects_image') && $this->has('input_images')) {
            $validator->errors()->add(
                'objects_image',
                "The 'objects_image' field cannot be present when 'input_images' is present.",
            );
        }
    }

    private function validateCompanionFields(Validator $validator): void
    {
        if ($this->has('mask_image') && ! $this->has('input_image')) {
            $validator->errors()->add(
                'mask_image',
                "The 'mask_image' field requires 'input_image' to be present.",
            );
        }

        if ($this->has('objects_image') && ! $this->has('input_image')) {
            $validator->errors()->add(
                'objects_image',
                "The 'objects_image' field requires 'input_image' to be present.",
            );
        }
    }

    private function validateImageField(
        string $fieldName,
        string $errorPrefix,
        Validator $validator,
        bool $skipUploadAvailability,
    ): void {
        $images = $this->input($fieldName);
        if (! is_array($images)) {
            return;
        }

        foreach ($images as $i => $image) {
            if (! is_array($image)) {
                continue;
            }

            $type = $image['type'] ?? null;

            if ($type === 'url') {
                $payload = $image['payload'] ?? '';
                if (! is_string($payload) || $payload === '') {
                    continue;
                }

                $parsed = parse_url($payload);
                if (! is_array($parsed) || ! isset($parsed['scheme'])) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Input image URL is not valid.',
                    );

                    continue;
                }

                if (! in_array($parsed['scheme'], ['http', 'https'], true)) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Input image URL must use http or https scheme.',
                    );

                    continue;
                }

                if (! HostDnsValidator::isHostSafe($payload)) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Input image URL must not target private, reserved, or metadata network addresses.',
                    );
                }
            }

            if ($type === 'upload_id') {
                $payload = $image['payload'] ?? '';
                if (! is_string($payload) || $payload === '') {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Upload ID is required when type is upload_id.',
                    );

                    continue;
                }

                if (! preg_match(ImageUploadRecord::prefixRegex(), $payload)) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Upload ID format is not valid.',
                    );

                    continue;
                }

                if ($skipUploadAvailability) {
                    continue;
                }

                $upload = $this->findProjectUpload($payload);

                if ($upload === null || $upload->isExpired()) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Upload record not found.',
                    );

                    continue;
                }

                if (! Storage::disk($upload->disk)->exists($upload->file_path)) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Upload record file is no longer available.',
                    );
                }
            }

            if ($type === 'base64') {
                $payload = $image['payload'] ?? '';
                if (! is_string($payload) || $payload === '') {
                    continue;
                }

                $raw = $payload;
                if (str_contains($raw, ',')) {
                    $parts = explode(',', $raw, 2);
                    $raw = $parts[1] ?? $raw;
                }

                $decoded = base64_decode($raw, true);

                if ($decoded === false) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Input image payload is not valid base64.',
                    );

                    continue;
                }

                $format = $this->detectSupportedImageFormat($decoded);

                if ($format === null) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.payload",
                        'Input image payload is not a supported PNG, JPEG, or WebP image.',
                    );

                    continue;
                }

                $declared = $image['mime_type'] ?? null;

                if (is_string($declared) && $declared !== '' && $declared !== $this->mimeTypeForFormat($format)) {
                    $validator->errors()->add(
                        "{$errorPrefix}.{$i}.mime_type",
                        'Input image mime type does not match the decoded payload.',
                    );
                }
            }
        }
    }

    private function validateSingularImageField(
        string $fieldName,
        Validator $validator,
        bool $skipUploadAvailability,
    ): void {
        $image = $this->input($fieldName);
        if (! is_array($image)) {
            return;
        }

        $type = $image['type'] ?? null;

        if ($type === 'url') {
            $payload = $image['payload'] ?? '';
            if (! is_string($payload) || $payload === '') {
                return;
            }

            $parsed = parse_url($payload);
            if (! is_array($parsed) || ! isset($parsed['scheme'])) {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Input image URL is not valid.',
                );

                return;
            }

            if (! in_array($parsed['scheme'], ['http', 'https'], true)) {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Input image URL must use http or https scheme.',
                );

                return;
            }

            if (! HostDnsValidator::isHostSafe($payload)) {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Input image URL must not target private, reserved, or metadata network addresses.',
                );
            }
        }

        if ($type === 'upload_id') {
            $payload = $image['payload'] ?? '';
            if (! is_string($payload) || $payload === '') {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Upload ID is required when type is upload_id.',
                );

                return;
            }

            if (! preg_match(ImageUploadRecord::prefixRegex(), $payload)) {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Upload ID format is not valid.',
                );

                return;
            }

            if ($skipUploadAvailability) {
                return;
            }

            $upload = $this->findProjectUpload($payload);

            if ($upload === null || $upload->isExpired()) {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Upload record not found.',
                );

                return;
            }

            if (! Storage::disk($upload->disk)->exists($upload->file_path)) {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Upload record file is no longer available.',
                );
            }
        }

        if ($type === 'base64') {
            $payload = $image['payload'] ?? '';
            if (! is_string($payload) || $payload === '') {
                return;
            }

            $raw = $payload;
            if (str_contains($raw, ',')) {
                $parts = explode(',', $raw, 2);
                $raw = $parts[1] ?? $raw;
            }

            $decoded = base64_decode($raw, true);

            if ($decoded === false) {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Input image payload is not valid base64.',
                );

                return;
            }

            $format = $this->detectSupportedImageFormat($decoded);

            if ($format === null) {
                $validator->errors()->add(
                    "{$fieldName}.payload",
                    'Input image payload is not a supported PNG, JPEG, or WebP image.',
                );

                return;
            }

            $declared = $image['mime_type'] ?? null;

            if (is_string($declared) && $declared !== '' && $declared !== $this->mimeTypeForFormat($format)) {
                $validator->errors()->add(
                    "{$fieldName}.mime_type",
                    'Input image mime type does not match the decoded payload.',
                );
            }
        }
    }

    private function detectSupportedImageFormat(string $binary): ?string
    {
        if (str_starts_with($binary, "\x89PNG\r\n\x1a\n")) {
            return 'png';
        }

        if (str_starts_with($binary, "\xFF\xD8\xFF")) {
            return 'jpeg';
        }

        if (str_starts_with($binary, 'RIFF') && substr($binary, 8, 4) === 'WEBP') {
            return 'webp';
        }

        return null;
    }

    private function mimeTypeForFormat(string $format): string
    {
        return match ($format) {
            'jpeg' => 'image/jpeg',
            'webp' => 'image/webp',
            default => 'image/png',
        };
    }

    private function findProjectUpload(string $uploadId): ?ImageUploadRecord
    {
        return ImageUploadRecord::query()
            ->where('project_id', app(ProjectContext::class)->projectId())
            ->where('id', $uploadId)
            ->where('status', ImageUploadRecord::STATUS_READY)
            ->whereNull('request_id')
            ->first();
    }

    /**
     * @return array<int, string>
     */
    private function allowedKeys(): array
    {
        return [
            'model',
            'prompt',
            'webhook_url',
            'input_images',
            'input_image',
            'mask_image',
            'objects_image',
            'resolution',
            'dimensions',
            'aspect_ratio',
            'format',
            'quality',
            'model_settings',
            'providers',
        ];
    }

    /**
     * @return array<string, string>
     */
    public function messages(): array
    {
        return [
            'model.required' => 'The model field is required.',
            'prompt.required' => 'The prompt field is required.',
            'webhook_url.required' => 'The webhook_url field is required.',
            'webhook_url.url' => 'The webhook_url must be a valid HTTPS URL.',
            'input_images.max' => 'A maximum of 10 input images is allowed.',
            'input_images.*.payload.max' => 'The input image payload must not exceed 10 MB.',
            'input_images.*.type.in' => 'The input image type must be one of: url, base64, upload_id.',
            'input_images.*.mime_type.in' => 'The input image mime type must be one of: image/png, image/jpeg, image/webp.',
            'input_image.*.payload.max' => 'The input image payload must not exceed 10 MB.',
            'input_image.*.type.in' => 'The input image type must be one of: url, base64, upload_id.',
            'input_image.*.mime_type.in' => 'The input image mime type must be one of: image/png, image/jpeg, image/webp.',
            'mask_image.*.payload.max' => 'The mask image payload must not exceed 10 MB.',
            'mask_image.*.type.in' => 'The mask image type must be one of: url, base64, upload_id.',
            'mask_image.*.mime_type.in' => 'The mask image mime type must be one of: image/png, image/jpeg, image/webp.',
            'objects_image.*.payload.max' => 'The objects image payload must not exceed 10 MB.',
            'objects_image.*.type.in' => 'The objects image type must be one of: url, base64, upload_id.',
            'objects_image.*.mime_type.in' => 'The objects image mime type must be one of: image/png, image/jpeg, image/webp.',
            'resolution.in' => 'The resolution must be one of: 0.5k, 1k, 2k, 3k, 4k.',
            'aspect_ratio.in' => 'The aspect ratio must be one of: 1:1, 16:9, 9:16, 4:3, 3:4, 3:2, 2:3, 21:9, 9:21, as_input_image.',
            'format.in' => 'The format must be one of: png, jpeg, webp, svg.',
            'quality.min' => 'The quality must be between 1 and 100.',
            'quality.max' => 'The quality must be between 1 and 100.',
        ];
    }
}
