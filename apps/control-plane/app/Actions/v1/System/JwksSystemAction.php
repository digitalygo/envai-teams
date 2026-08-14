<?php

declare(strict_types=1);

namespace App\Actions\v1\System;

use App\Http\Requests\v1\System\JwksSystemRequest;
use App\Services\Auth\ApiKeyService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class JwksSystemAction
{
    use AsAction;

    public function __construct(
        private readonly ApiKeyService $apiKeys,
    ) {}

    /**
     * @return list<array{kty: string, crv: string, x: string, kid: string, use: string, alg: string}>
     */
    public function handle(): array
    {
        return $this->apiKeys->jwks();
    }

    public function asController(JwksSystemRequest $request): JsonResponse
    {
        return response()->json([
            'keys' => $this->handle(),
        ]);
    }
}
