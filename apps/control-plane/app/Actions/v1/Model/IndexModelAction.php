<?php

declare(strict_types=1);

namespace App\Actions\v1\Model;

use App\Http\Requests\v1\Model\IndexModelRequest;
use App\Http\Resources\v1\Model\ModelCatalogResource;
use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Models\Team;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexModelAction
{
    use AsAction;

    /**
     * @return array<string, mixed>
     */
    public function handle(ProjectContext $context): array
    {
        $models = LlmModel::query()
            ->chatAvailable()
            ->orderBy('id')
            ->get();

        $data = [];

        foreach ($models as $model) {
            $data[] = [
                'id' => $model->getKey(),
                'object' => 'model',
                'created' => $model->released_at?->getTimestamp(),
                'owned_by' => $model->provider,
                'type' => 'llm',
                'deprecated' => $model->isDeprecated(),
                'selectable' => $model->isSelectable(),
                'sunset_at' => $model->sunset_at?->toISOString(),
                'display_name' => $model->display_name,
                'description' => $model->description,
                'canonical_slug' => $model->canonical_slug,
                'hugging_face_id' => $model->hugging_face_id,
                'context_length' => $model->context_length,
                'max_completion_tokens' => $model->max_completion_tokens,
                'pricing' => $model->pricing,
                'architecture' => $model->architecture,
                'supported_parameters' => $model->supported_parameters,
                'default_parameters' => $model->default_parameters,
                'reasoning' => $model->reasoning,
                'knowledge_cutoff' => $model->knowledge_cutoff?->toDateString(),
                'upstream_expiration_date' => $model->upstream_expiration_date?->toDateString(),
                'alias_target' => $model->alias_target,
                'is_moderated' => $model->is_moderated,
                'synced_at' => $model->synced_at?->toISOString(),
            ];
        }

        $teams = $context->projectIdOrNull() === null
            ? collect()
            : Team::query()
                ->where('project_id', $context->projectId())
                ->orderBy('created_at')
                ->orderBy('id')
                ->get();

        foreach ($teams as $team) {
            $data[] = [
                'id' => $team->getKey(),
                'object' => 'model',
                'type' => 'team',
                'owned_by' => 'envai',
                'team_id' => $team->getKey(),
                'created' => $team->created_at?->getTimestamp(),
                'deprecated' => false,
                'sunset_at' => null,
            ];
        }

        $defaults = ModelDefault::query()
            ->whereHas('model', fn (Builder $query): Builder => $query->chatCapable())
            ->pluck('model_id', 'role');

        return [
            'object' => 'list',
            'data' => $data,
            'defaults' => [
                'orchestrator' => $defaults->get('orchestrator'),
                'subagent' => $defaults->get('subagent'),
            ],
        ];
    }

    public function asController(IndexModelRequest $request, ProjectContext $context): JsonResponse
    {
        return (new ModelCatalogResource($this->handle($context)))->response();
    }
}
