<?php

declare(strict_types=1);

namespace App\Actions\v1\Wiki;

use App\Http\Requests\v1\Wiki\ListCategoriesWikiRequest;
use App\Models\Workspace;
use App\Services\Wiki\CatalogService;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Lorisleiva\Actions\Concerns\AsAction;

final class ListCategoriesWikiAction
{
    use AsAction;

    public function handle(Collection $data, Workspace $workspace): array
    {
        return app(CatalogService::class)->categories($workspace->id);
    }

    public function asController(ListCategoriesWikiRequest $request, Workspace $workspace): JsonResponse
    {
        $result = $this->handle(collect($request->validated()), $workspace);

        return response()->json(['data' => $result]);
    }
}
