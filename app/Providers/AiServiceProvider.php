<?php

declare(strict_types=1);

namespace App\Providers;

use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Fal\FalProviderDriver;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Replicate\ReplicateProviderDriver;
use App\Services\AI\Vertex\VertexProviderDriver;
use Illuminate\Contracts\Foundation\Application;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\ServiceProvider;

final class AiServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(Factory::class, Factory::class);

        $this->app->singleton(ProviderRegistry::class, function (Application $app): ProviderRegistry {
            return new ProviderRegistry($this->registeredProviders());
        });

        $this->app->singleton(ProviderDispatcher::class, fn (Application $app): ProviderDispatcher => new ProviderDispatcher(
            $app[ProviderRegistry::class],
        ));

        $this->app->singleton(StateTransitionService::class, fn (): StateTransitionService => new StateTransitionService);
        $this->app->singleton(ArtifactStorageService::class, fn (Application $app): ArtifactStorageService => new ArtifactStorageService(
            $app[ProviderRegistry::class],
        ));

        $this->app->singleton(ResultFinalizer::class, fn (Application $app): ResultFinalizer => new ResultFinalizer(
            $app[ArtifactStorageService::class],
            $app['events'],
        ));

        $this->app->singleton(OutboundWebhookPayloadFactory::class, fn (): OutboundWebhookPayloadFactory => new OutboundWebhookPayloadFactory);
    }

    public function boot(): void
    {
        $registry = $this->app[ProviderRegistry::class];
        $registry->assertUniqueModelCodes();
    }

    /**
     * @return AbstractProviderDriver[]
     */
    protected function registeredProviders(): array
    {
        return [
            new ReplicateProviderDriver($this->app[Factory::class]),
            new VertexProviderDriver($this->app[Factory::class]),
            new FalProviderDriver($this->app[Factory::class]),
        ];
    }
}
