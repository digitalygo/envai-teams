<?php

declare(strict_types=1);

namespace App\Providers;

use App\Events\AI\ImageGenerationFinalized;
use App\Listeners\AI\QueueImageGenerationWebhook;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\ServiceProvider;

final class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        //
    }

    public function boot(): void
    {
        Event::listen(
            ImageGenerationFinalized::class,
            QueueImageGenerationWebhook::class,
        );
    }
}
