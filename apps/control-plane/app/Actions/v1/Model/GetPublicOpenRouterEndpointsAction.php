<?php

declare(strict_types=1);

namespace App\Actions\v1\Model;

use App\Http\Requests\v1\Model\IndexModelRequest;
use App\Models\LlmModel;
use App\Services\ModelCatalog\PublicOpenRouterEndpoints;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetPublicOpenRouterEndpointsAction
{
    use AsAction;

    public function asController(IndexModelRequest $request, PublicOpenRouterEndpoints $inventory, string $author, string $slug): JsonResponse
    {
        $id = $author.'/'.$slug;

        $model = LlmModel::query()->chatAvailable()
            ->where('id', '<>', LlmModel::SYSTEM_SUMMARY_MODEL)
            ->findOrFail($id);

        $entries = $inventory->forModel($id, $model->catalog_metadata['routing_only'] ?? null);
        $data = $entries === null ? null : array_map(static function (array $entry): array {
            unset($entry['service_tier']);

            return $entry;
        }, $entries);

        return response()->json(['openrouter_endpoints' => $data]);
    }
}
