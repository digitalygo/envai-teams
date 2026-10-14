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
use App\Services\ChatCron\CronServiceClient;
use App\Services\ChatCron\CronServiceSignature;
use Illuminate\Contracts\Auth\Authenticatable;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Gate;
use Illuminate\Support\Facades\URL;
use Illuminate\Support\ServiceProvider;

final class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(CronServiceSignature::class, static fn (): CronServiceSignature => CronServiceSignature::fromConfig());
        $this->app->bind(CronServiceClient::class, static fn (): CronServiceClient => CronServiceClient::fromConfig());
    }

    public function boot(): void
    {
        if ($this->app->environment('production')) {
            URL::forceScheme('https');
        }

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
