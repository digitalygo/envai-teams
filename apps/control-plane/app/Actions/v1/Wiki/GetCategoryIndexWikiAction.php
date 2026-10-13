<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\GetCategoryIndexWikiRequest;
use App\Models\Workspace;
use App\Services\Wiki\CatalogService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetCategoryIndexWikiAction
{
    use AsAction;

    public function asController(GetCategoryIndexWikiRequest $request, Workspace $workspace, string $category_id): JsonResponse
    {
        $result = app(CatalogService::class)->index($workspace->id, $category_id, $request->validated());

        return response()->json(['data' => $result]);
    }
}
