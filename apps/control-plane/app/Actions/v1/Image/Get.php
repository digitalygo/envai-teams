<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Resources\v1\Image\ImageGenerationStatusResource;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\Media\StagedUploadService;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Lorisleiva\Actions\Concerns\AsAction;
use Throwable;

final class Get
{
    use AsAction;

    public function handle(ImageGenerationRequestRecord $record): ImageGenerationRequestRecord
    {
        return $record;
    }

    public function asController(Request $request): JsonResponse
    {
        $projectId = app(ProjectContext::class)->projectId();
        $id = $request->route('record');
        \assert(is_string($id));

        $guard = app(GenerationRetentionGuard::class);

        if ($guard->activeRequest($id, $projectId) === null) {
            abort(404);
        }

        $record = ImageGenerationRequestRecord::query()
            ->where('project_id', $projectId)
            ->whereKey($id)
            ->first();

        if ($record === null) {
            abort(404);
        }

        try {
            $this->assertGenerationKey($id);
            $response = (new ImageGenerationStatusResource($this->handle($record)))->response();
            $materialized = $response->getData(true);
        } catch (Throwable) {
            abort(404);
        }

        if ($guard->activeRequest($id, $projectId) === null) {
            abort(404);
        }

        try {
            $this->assertGenerationKey($id);
        } catch (Throwable) {
            abort(404);
        }

        return response()->json($materialized);
    }

    private function assertGenerationKey(string $requestId): void
    {
        if (config('envai.media.encryption_enabled') !== true) {
            return;
        }

        app(StagedUploadService::class)->getGenerationKey($requestId);
    }
}
