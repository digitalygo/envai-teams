<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\ListCategoriesWikiRequest;
use App\Models\Workspace;
use App\Services\Wiki\CatalogService;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class ListCategoriesWikiAction
{
    use AsAction;

    public function asController(ListCategoriesWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = app(CatalogService::class)->categories($workspace->id);

        return response()->json(['data' => $result]);
    }
}
