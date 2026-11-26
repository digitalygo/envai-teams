<?php

declare(strict_types=1);

namespace App\Services;

use App\Models\LlmModel;
use App\Models\ModelDefault;

final class ModelResolver
{
    public function resolve(string $role, ?string $requestModel = null, ?string $agentModel = null): string
    {
        if ($requestModel !== null && $this->isChatAvailable($requestModel)) {
            return $requestModel;
        }

        if ($agentModel !== null && $this->isChatAvailable($agentModel)) {
            return $agentModel;
        }

        $default = ModelDefault::query()->find($role);
        $defaultModel = $default === null ? null : LlmModel::query()->find($default->model_id);

        if ($default !== null && $defaultModel !== null && $defaultModel->isChatCapable()) {
            return $default->model_id;
        }

        return '';
    }

    private function isChatAvailable(string $model): bool
    {
        $catalog = LlmModel::query()->find($model);

        return $catalog !== null && $catalog->isChatAvailable();
    }
}
