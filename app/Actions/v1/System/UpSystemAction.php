<?php

declare(strict_types=1);

namespace App\Actions\v1\System;

use App\Http\Requests\v1\System\UpSystemRequest;
use App\Http\Resources\v1\System\HealthResource;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

/**
 * OpenAPI Operation
 * operationId: health-check
 * path: /api/v1/up
 * method: GET
 */
final class UpSystemAction
{
    use AsAction;

    /**
     * @return array<string, mixed>
     */
    public function handle(): array
    {
        return [
            'status' => 'up',
            'timestamp' => now()->toIso8601String(),
            'app' => config('app.name'),
            'env' => config('app.env'),
        ];
    }

    public function asController(UpSystemRequest $request): JsonResponse
    {
        return (new HealthResource($this->handle()))
            ->response()
            ->setStatusCode(200);
    }
}
