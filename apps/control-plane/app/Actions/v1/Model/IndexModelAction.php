<?php

declare(strict_types=1);

namespace App\Actions\v1\Model;

use App\Http\Requests\v1\Model\IndexModelRequest;
use App\Http\Resources\v1\Model\ModelCatalogResource;
use App\Models\LlmModel;
use App\Models\ModelDefault;
use App\Models\Team;
use App\Models\User;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexModelAction
{
    use AsAction;

    /**
     * @return array<string, mixed>
     */
    public function handle(User $user): array
    {
        $models = LlmModel::query()
            ->whereNull('sunset_at')
            ->orWhere('sunset_at', '>', now())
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
                'sunset_at' => $model->sunset_at?->toISOString(),
            ];
        }

        $data[] = [
            'id' => config('envai.default_team_alias'),
            'object' => 'model',
            'type' => 'team',
            'owned_by' => 'envai',
            'team_id' => null,
            'deprecated' => false,
            'sunset_at' => null,
        ];

        $teams = Team::query()
            ->where('user_id', $user->getKey())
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

        $defaults = ModelDefault::query()->pluck('model_id', 'role');

        return [
            'object' => 'list',
            'data' => $data,
            'defaults' => [
                'orchestrator' => $defaults->get('orchestrator'),
                'subagent' => $defaults->get('subagent'),
            ],
        ];
    }

    public function asController(IndexModelRequest $request): JsonResponse
    {
        return (new ModelCatalogResource($this->handle($request->user())))->response();
    }
}
