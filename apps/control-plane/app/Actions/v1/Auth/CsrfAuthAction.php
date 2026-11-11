<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\CsrfAuthRequest;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class CsrfAuthAction
{
    use AsAction;

    public function handle(): array
    {
        return ['csrf_token' => csrf_token()];
    }

    public function asController(CsrfAuthRequest $request): JsonResponse
    {
        return response()->json(['data' => $this->handle()]);
    }
}
