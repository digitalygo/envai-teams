<?php

declare(strict_types=1);

namespace App\Providers;

use App\Auth\ApiKeyGuard;
use App\Events\AI\ImageGenerationFinalized;
use App\Listeners\AI\QueueImageGenerationWebhook;
use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\LlmModel;
use App\Models\Team;
use App\Policies\AgentPolicy;
use App\Policies\ApiKeyPolicy;
use App\Policies\LlmModelPolicy;
use App\Policies\TeamPolicy;
use App\Services\Pdf\Contracts\PdfConverter;
use App\Services\Pdf\PandocPdfConverter;
use Illuminate\Contracts\Auth\Authenticatable;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Gate;
use Illuminate\Support\ServiceProvider;

final class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(
            PdfConverter::class,
            fn (): PdfConverter => new PandocPdfConverter,
        );
    }

    public function boot(): void
    {
        Gate::policy(ApiKey::class, ApiKeyPolicy::class);
        Gate::policy(AgentDefinition::class, AgentPolicy::class);
        Gate::policy(LlmModel::class, LlmModelPolicy::class);
        Gate::policy(Team::class, TeamPolicy::class);

        Auth::viaRequest('api-key', fn (Request $request): ?Authenticatable => app(ApiKeyGuard::class)($request));

        Event::listen(
            ImageGenerationFinalized::class,
            QueueImageGenerationWebhook::class,
        );
    }
}
