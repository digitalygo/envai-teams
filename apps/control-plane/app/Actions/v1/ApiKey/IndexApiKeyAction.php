<?php

declare(strict_types=1);

namespace App\Actions\v1\ApiKey;

use App\Http\Requests\v1\ApiKey\IndexApiKeyRequest;
use App\Http\Resources\v1\ApiKey\ApiKeyCollection;
use App\Models\ApiKey;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexApiKeyAction
{
    use AsAction;

    public function handle(ProjectContext $context): EloquentCollection
    {
        return ApiKey::query()
            ->where('project_id', $context->projectId())
            ->orderBy('created_at')
            ->orderBy('id')
            ->get();
    }

    public function asController(IndexApiKeyRequest $request, ProjectContext $context): ApiKeyCollection
    {
        return new ApiKeyCollection($this->handle($context));
    }
}
