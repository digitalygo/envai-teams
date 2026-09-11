<?php

declare(strict_types=1);

namespace App\Providers;

use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\AI\Helpers\DnsPinner;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\HostDnsPinner;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ImageStorageDiskResolver;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ModelCatalogService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\BlackForestLabs\BlackForestLabsProviderDriver;
use App\Services\AI\Providers\BytePlus\BytePlusProviderDriver;
use App\Services\AI\Providers\Fal\FalProviderDriver;
use App\Services\AI\Providers\OpenAI\OpenAIProviderDriver;
use App\Services\AI\Providers\Recraft\RecraftProviderDriver;
use App\Services\AI\Providers\Replicate\ReplicateProviderDriver;
use App\Services\AI\Providers\Vertex\VertexProviderDriver;
use App\Services\AI\Routing\ImageRouter;
use App\Services\AI\Routing\ProviderScorer;
use App\Services\AI\Routing\RoutingSnapshotService;
use Illuminate\Contracts\Foundation\Application;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\ServiceProvider;

final class AiServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->bind(DnsPinner::class, HostDnsPinner::class);

        $this->app->singleton(Factory::class, Factory::class);

        $this->app->singleton(ProviderRegistry::class, function (Application $app): ProviderRegistry {
            return new ProviderRegistry($this->registeredProviders());
        });

        $this->app->singleton(ProviderDispatcher::class, fn (Application $app): ProviderDispatcher => new ProviderDispatcher(
            $app[ProviderRegistry::class],
        ));

        $this->app->singleton(ProviderScorer::class, fn (): ProviderScorer => new ProviderScorer);

        $this->app->singleton(RoutingSnapshotService::class, fn (): RoutingSnapshotService => new RoutingSnapshotService);

        $this->app->singleton(ImageRouter::class, fn (Application $app): ImageRouter => new ImageRouter(
            $app[ProviderRegistry::class],
            $app[RoutingSnapshotService::class],
            $app[ProviderScorer::class],
        ));

        $this->app->singleton(StateTransitionService::class, fn (): StateTransitionService => new StateTransitionService);
        $this->app->singleton(ArtifactStorageService::class, fn (Application $app): ArtifactStorageService => new ArtifactStorageService(
            $app[ProviderRegistry::class],
            new BinaryImageConverter(new ImageFormatConverter),
            new ImageStorageDiskResolver,
        ));

        $this->app->singleton(ResultFinalizer::class, fn (Application $app): ResultFinalizer => new ResultFinalizer(
            $app[ArtifactStorageService::class],
            $app['events'],
            new BinaryImageConverter(new ImageFormatConverter),
        ));

        $this->app->singleton(FallbackOrchestrator::class, fn (Application $app): FallbackOrchestrator => new FallbackOrchestrator(
            $app[ProviderRegistry::class],
            $app[ImageRouter::class],
            $app[StateTransitionService::class],
            $app[ResultFinalizer::class],
            new DtoRehydrationHelper,
            new ProviderEventRecorder,
        ));

        $this->app->singleton(OutboundWebhookPayloadFactory::class, fn (): OutboundWebhookPayloadFactory => new OutboundWebhookPayloadFactory);
        $this->app->singleton(ProviderEventRecorder::class, fn (): ProviderEventRecorder => new ProviderEventRecorder);

        $this->app->singleton(ModelCatalogService::class, fn (Application $app): ModelCatalogService => new ModelCatalogService(
            $app[ProviderRegistry::class],
            $app,
        ));
    }

    public function boot(): void
    {
        $registry = $this->app[ProviderRegistry::class];
        $registry->assertUniqueModelCodes();

        $role = config('envai.container_role');

        if (is_string($role) && $role !== '') {
            (new ImageStorageDiskResolver)->assertConfiguredDisks();
        }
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
            new OpenAIProviderDriver($this->app[Factory::class]),
            new BlackForestLabsProviderDriver($this->app[Factory::class]),
            new RecraftProviderDriver($this->app[Factory::class]),
            new BytePlusProviderDriver($this->app[Factory::class]),
        ];
    }
}
