<?php

declare(strict_types=1);

namespace App\Providers;

use App\Events\AI\ImageGenerationFinalized;
use App\Listeners\AI\QueueImageGenerationWebhook;
use App\Models\AgentDefinition;
use App\Models\LlmModel;
use App\Models\Team;
use App\Policies\AgentPolicy;
use App\Policies\LlmModelPolicy;
use App\Policies\TeamPolicy;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Gate;
use Illuminate\Support\ServiceProvider;

final class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        //
    }

    public function boot(): void
    {
        Gate::policy(AgentDefinition::class, AgentPolicy::class);
        Gate::policy(LlmModel::class, LlmModelPolicy::class);
        Gate::policy(Team::class, TeamPolicy::class);

        Event::listen(
            ImageGenerationFinalized::class,
            QueueImageGenerationWebhook::class,
        );
    }
}
