<?php

declare(strict_types=1);

namespace App\Actions\v1\ApiKey;

use App\Http\Requests\v1\ApiKey\IndexApiKeyRequest;
use App\Http\Resources\v1\ApiKey\ApiKeyCollection;
use App\Models\ApiKey;
use App\Models\User;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexApiKeyAction
{
    use AsAction;

    public function handle(User $user): EloquentCollection
    {
        return ApiKey::query()
            ->where('user_id', $user->getKey())
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexApiKeyRequest $request): ApiKeyCollection
    {
        return new ApiKeyCollection($this->handle($request->user()));
    }
}
