<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\GetCategoryIndexWikiRequest;
use App\Models\Workspace;
use App\Services\Wiki\CatalogService;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetCategoryIndexWikiAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace, string $categoryId): array
    {
        return app(CatalogService::class)->index($workspace->id, $categoryId, $data->all());
    }

    public function asController(GetCategoryIndexWikiRequest $request, Workspace $workspace, string $category_id): JsonResponse
    {
        $result = $this->handle(collect($request->validated()), $workspace, $category_id);

        return response()->json(['data' => $result]);
    }
}
