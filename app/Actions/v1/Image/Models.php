<?php

declare(strict_types=1);

namespace App\Actions\v1\Image;

use App\Http\Requests\v1\Image\ModelsRequest;
use App\Http\Resources\v1\Image\ModelCatalogResource;
use App\Services\AI\ModelCatalogService;
use Illuminate\Http\Resources\Json\AnonymousResourceCollection;
use Lorisleiva\Actions\Concerns\AsAction;

final class Models
{
    use AsAction;

    public function __construct(
        private readonly ModelCatalogService $catalogService,
    ) {}

    /**
     * @return array<int, array{model: string, providers: array<int, string>, price_classes: array<int, array{key: string, label: string, providers_count: int, average_price: array{amount: string|null, currency: string|null}}>, model_settings: array<int, array{key: string, type: string, providers: array<int, string>, default: mixed, enum: array<int, string>|null, range: array<int, int>|null, defaults_by_provider: array<string, mixed>|null}>}>
     */
    public function handle(): array
    {
        return $this->catalogService->catalog();
    }

    public function asController(ModelsRequest $request): AnonymousResourceCollection
    {
        return ModelCatalogResource::collection($this->handle());
    }
}
