<?php

declare(strict_types=1);

namespace App\Actions\v1\Model;

use App\Http\Requests\v1\Model\IndexModelRequest;
use App\Http\Resources\v1\Model\ModelCatalogResource;
use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Models\Team;
use App\Services\Billing\BillingException;
use App\Services\Billing\ModelCostEstimateService;
use App\Services\ModelCatalog\ModelCacheReadStatistics;
use App\Services\ModelCatalog\ModelServingProviders;
use App\Services\ModelCatalog\ModelTeamAvailabilityStatistics;
use App\Services\ModelCatalog\ModelTeamPerformanceStatistics;
use App\Services\ModelCatalog\ReasoningEfforts;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexModelAction
{
    use AsAction;

    public function __construct(
        private readonly ModelCostEstimateService $modelCosts,
        private readonly ModelServingProviders $servingProviders,
        private readonly ModelCacheReadStatistics $cacheReads,
        private readonly ModelTeamPerformanceStatistics $teamPerformance,
        private readonly ModelTeamAvailabilityStatistics $teamAvailability,
    ) {}

    /**
     * @return array<string, mixed>
     */
    public function handle(ProjectContext $context): array
    {
        $models = LlmModel::query()
            ->chatAvailable()
            ->where('id', '<>', LlmModel::SYSTEM_SUMMARY_MODEL)
            ->orderBy('id')
            ->get();

        $data = [];
        $estimates = $models->isEmpty() ? [] : $this->estimates();
        $projectId = $context->projectIdOrNull();
        $cacheReads = $models->isNotEmpty() && $projectId !== null
            ? $this->cacheReads->forProject($projectId)
            : [];
        $teamPerformance = $models->isNotEmpty() && $projectId !== null
            ? $this->teamPerformance->forProject($projectId)
            : [];

        $providers = $models->isNotEmpty() && $projectId !== null
            ? $this->servingProviders->forProject($projectId)
            : [];
        $teamAvailability = $models->isNotEmpty() && $projectId !== null
            ? $this->teamAvailability->forProject($projectId)
            : [];

        foreach ($models as $model) {
            $rates = $model->catalog_metadata['rates_per_million'] ?? [];
            $entry = [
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
                'catalog_pricing' => $rates === [] ? null : array_map(floatval(...), $rates),
                'routing_only' => $model->catalog_metadata['routing_only'] ?? null,
                'open_weights' => $model->catalog_metadata['open_weights'] ?? null,
                'cost_estimate' => $this->estimateFor($estimates, $model->getKey()),
                'architecture' => $model->architecture,
                'supported_parameters' => $model->supported_parameters,
                'default_parameters' => $model->default_parameters,
                'reasoning' => $model->reasoning,
                'reasoning_efforts' => ReasoningEfforts::supported($model->getRawOriginal('supported_parameters'), $model->getRawOriginal('reasoning')),
                'knowledge_cutoff' => $model->knowledge_cutoff?->toDateString(),
                'upstream_expiration_date' => $model->upstream_expiration_date?->toDateString(),
                'alias_target' => $model->alias_target,
                'is_moderated' => $model->is_moderated,
                'synced_at' => $model->synced_at?->toISOString(),
            ];

            if (isset($cacheReads[$model->getKey()])) {
                $entry['observed_cache_read'] = $cacheReads[$model->getKey()];
            }

            if (isset($teamPerformance[$model->getKey()])) {
                $entry['observed_team_performance'] = $teamPerformance[$model->getKey()];
            }

            if (isset($providers[$model->getKey()])) {
                $entry['observed_providers'] = $providers[$model->getKey()];
            }

            if (isset($teamAvailability[$model->getKey()])) {
                $entry['observed_team_availability'] = $teamAvailability[$model->getKey()];
            }

            $data[] = $entry;
        }

        $teams = $projectId === null
            ? collect()
            : Team::query()
                ->where('project_id', $projectId)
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
            ->whereHas('model', fn (Builder $query): Builder => $query->chatCapable()->where('id', '<>', LlmModel::SYSTEM_SUMMARY_MODEL))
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

    private function estimates(): ?array
    {
        try {
            return $this->modelCosts->estimates();
        } catch (BillingException) {
            return null;
        }
    }

    private function estimateFor(?array $estimates, string $model): ?array
    {
        if ($estimates === null) {
            return null;
        }

        $estimate = $estimates[$model] ?? [
            'currency' => 'EUR',
            'aggregate' => ['status' => 'insufficient_data'],
            'by_reasoning' => [],
        ];
        $estimate['by_reasoning'] = (object) $estimate['by_reasoning'];

        return $estimate;
    }

    public function asController(IndexModelRequest $request, ProjectContext $context): JsonResponse
    {
        return (new ModelCatalogResource($this->handle($context)))->response();
    }
}
