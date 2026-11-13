<?php

declare(strict_types=1);

namespace App\Providers;

use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Filesystem\S3PrivateAclMiddleware;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\AI\Helpers\DnsPinner;
use App\Services\AI\Helpers\DnsResolver;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\HostDnsPinner;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\Helpers\NativeDnsResolver;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\ArtifactStorageService;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\Lifecycle\ImageStorageDiskResolver;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ModelCatalogService;
use App\Services\AI\ProviderDispatcher;
use App\Services\AI\ProviderReadinessService;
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
use App\Services\Media\MediaClock;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\StagedUploadService;
use App\Services\Media\UploadContentReader;
use Illuminate\Contracts\Foundation\Application;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Filesystem\FilesystemAdapter;
use Illuminate\Filesystem\FilesystemManager;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\ServiceProvider;

final class AiServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->registerPrivateS3Driver();

        $this->app->bind(DnsPinner::class, HostDnsPinner::class);
        $this->app->bind(DnsResolver::class, NativeDnsResolver::class);

        $this->app->singleton(Factory::class, Factory::class);

        $this->app->singleton(ProviderRegistry::class, function (Application $app): ProviderRegistry {
            return new ProviderRegistry($this->registeredProviders());
        });

        $this->app->singleton(ProviderReadinessService::class, fn (): ProviderReadinessService => new ProviderReadinessService);

        $this->app->singleton(ProviderDispatcher::class, fn (Application $app): ProviderDispatcher => new ProviderDispatcher(
            $app[ProviderRegistry::class],
            $app[ProviderReadinessService::class],
        ));

        $this->app->singleton(ProviderScorer::class, fn (): ProviderScorer => new ProviderScorer);

        $this->app->singleton(RoutingSnapshotService::class, fn (): RoutingSnapshotService => new RoutingSnapshotService);

        $this->app->singleton(ImageRouter::class, fn (Application $app): ImageRouter => new ImageRouter(
            $app[ProviderRegistry::class],
            $app[RoutingSnapshotService::class],
            $app[ProviderScorer::class],
        ));

        $this->app->singleton(StateTransitionService::class, fn (Application $app): StateTransitionService => new StateTransitionService(
            $app[GenerationRetentionGuard::class],
        ));
        $this->app->singleton(ArtifactStorageService::class, fn (Application $app): ArtifactStorageService => new ArtifactStorageService(
            $app[ProviderRegistry::class],
            new BinaryImageConverter(new ImageFormatConverter),
            new ImageStorageDiskResolver,
            $app[MediaEncryptionService::class],
            $app[MediaObjectJournal::class],
            $app[StagedUploadService::class],
            $app[GenerationRetentionGuard::class],
            new MediaClock,
        ));

        $this->app->singleton(ResultFinalizer::class, fn (Application $app): ResultFinalizer => new ResultFinalizer(
            $app[ArtifactStorageService::class],
            $app['events'],
            new BinaryImageConverter(new ImageFormatConverter),
            new MediaClock,
        ));

        $this->app->singleton(DtoRehydrationHelper::class, fn (Application $app): DtoRehydrationHelper => new DtoRehydrationHelper(
            $app[UploadContentReader::class],
            $app[StagedUploadService::class],
        ));

        $this->app->singleton(FallbackOrchestrator::class, fn (Application $app): FallbackOrchestrator => new FallbackOrchestrator(
            $app[ImageRouter::class],
            $app[DtoRehydrationHelper::class],
            $app[GenerationRetentionGuard::class],
            new MediaClock,
            $app[ProviderReadinessService::class],
        ));

        $this->app->singleton(OutboundWebhookPayloadFactory::class, fn (): OutboundWebhookPayloadFactory => new OutboundWebhookPayloadFactory);
        $this->app->singleton(ProviderEventRecorder::class, fn (Application $app): ProviderEventRecorder => new ProviderEventRecorder(
            $app[GenerationRetentionGuard::class],
            $app[StagedUploadService::class],
        ));

        $this->app->singleton(ModelCatalogService::class, fn (Application $app): ModelCatalogService => new ModelCatalogService(
            $app[ProviderRegistry::class],
            $app,
        ));
    }

    public function boot(): void
    {
        $registry = $this->app[ProviderRegistry::class];
        $registry->assertUniqueModelCodes();

        if ($this->app->environment('production')) {
            (new ImageStorageDiskResolver)->assertConfigured();
        }
    }

    private function registerPrivateS3Driver(): void
    {
        $filesystem = $this->app->make('filesystem');
        assert($filesystem instanceof FilesystemManager);

        $filesystem->extend('s3', function (Application $app, array $config) use ($filesystem): FilesystemAdapter {
            $disk = $filesystem->createS3Driver($config);
            assert($disk instanceof AwsS3V3Adapter);

            $disk->getClient()->getHandlerList()->appendInit(new S3PrivateAclMiddleware, 'envai-s3-private-object');

            return $disk;
        });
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
