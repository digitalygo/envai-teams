<?php

declare(strict_types=1);

namespace App\Actions\v1\ApiKey;

use App\Http\Requests\v1\ApiKey\DeleteApiKeyRequest;
use App\Models\ApiKey;
use App\Services\Auth\ApiKeyService;
use Illuminate\Http\Response;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteApiKeyAction
{
    use AsAction;

    public function __construct(
        private readonly ApiKeyService $apiKeys,
    ) {}

    public function handle(ApiKey $apiKey): ApiKey
    {
        return $this->apiKeys->revoke($apiKey);
    }

    public function asController(DeleteApiKeyRequest $request, ApiKey $apiKey): Response
    {
        $this->handle($apiKey);

        return response()->noContent();
    }
}
