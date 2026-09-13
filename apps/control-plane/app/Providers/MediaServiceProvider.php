<?php

declare(strict_types=1);

namespace App\Providers;

use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\MediaEncryptionConfiguration;
use App\Services\Media\MediaEncryptionService;
use App\Services\Media\RedisMediaKeyStore;
use Illuminate\Contracts\Foundation\Application;
use Illuminate\Redis\RedisManager;
use Illuminate\Support\ServiceProvider;

final class MediaServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(MediaEncryptionService::class, fn (): MediaEncryptionService => new MediaEncryptionService);

        $this->app->singleton(MediaKeyStore::class, function (Application $app): MediaKeyStore {
            $redis = $app['redis'];
            assert($redis instanceof RedisManager);

            return new RedisMediaKeyStore(
                $redis,
                (string) config('envai.media.key_connection'),
                (string) config('envai.media.key_prefix'),
            );
        });
    }

    public function boot(): void
    {
        if ($this->app->environment('production')) {
            (new MediaEncryptionConfiguration)->assertProductionReady();
        }
    }
}
