<?php

declare(strict_types=1);

namespace App\Services;

use App\Models\LlmModel;
use App\Models\ModelDefault;

final class ModelResolver
{
    public function resolve(string $role, ?string $requestModel = null, ?string $agentModel = null): string
    {
        if ($requestModel !== null && $this->isAvailable($requestModel)) {
            return $requestModel;
        }

        if ($agentModel !== null && $this->isAvailable($agentModel)) {
            return $agentModel;
        }

        $default = ModelDefault::query()->find($role);

        if ($default !== null) {
            return $default->model_id;
        }

        return '';
    }

    private function isAvailable(string $model): bool
    {
        $catalog = LlmModel::query()->find($model);

        return $catalog !== null && $catalog->isAvailable();
    }
}
