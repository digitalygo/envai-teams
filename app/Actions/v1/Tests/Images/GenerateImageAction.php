<?php

declare(strict_types=1);

namespace App\Actions\v1\Tests\Images;

use App\Http\Requests\v1\Tests\Images\GenerateImageRequest;
use App\Http\Resources\v1\Tests\Images\GenerateImageResource;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\AI\ProviderRegistry;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class GenerateImageAction
{
    use AsAction;

    public function __construct(
        private readonly ?ProviderRegistry $providerRegistry = null,
    ) {}

    /**
     * @param  Collection<string, mixed>  $data
     * @return array{status: string, prompt: string, model_code: string, files_count: int, files: array<int, array{original_name: string, mime_type: string, size: int}>, received_at: string}
     */
    public function handle(Collection $data): array
    {
        $files = $data->get('files', []);

        $filesMetadata = array_map(
            fn (UploadedFile $file): array => [
                'original_name' => $file->getClientOriginalName(),
                'mime_type' => $file->getClientMimeType(),
                'size' => $file->getSize(),
            ],
            $files,
        );

        return [
            'status' => 'received',
            'prompt' => $data->get('prompt', ''),
            'model_code' => $data->get('model_code', ''),
            'files_count' => count($files),
            'files' => $filesMetadata,
            'received_at' => now()->toIso8601String(),
        ];
    }

    public function asController(GenerateImageRequest $request): JsonResponse
    {
        $modelCode = $request->validated('model_code');
        if (is_string($modelCode) && $modelCode !== '' && $modelCode !== '0' && $this->providerRegistry !== null) {
            $known = false;
            try {
                $candidates = $this->providerRegistry->getCandidates($modelCode);
                $known = $candidates !== [];
            } catch (UnknownModelException) {
                $known = false;
            }

            if (! $known) {
                return response()->json([
                    'error' => [
                        'type' => 'validation_error',
                        'message' => 'The given data was invalid.',
                        'details' => [
                            'model_code' => ['Unknown or unsupported model.'],
                        ],
                    ],
                ], 422);
            }
        }

        return (new GenerateImageResource($this->handle(collect($request->validated()))))
            ->response()
            ->setStatusCode(200);
    }
}
