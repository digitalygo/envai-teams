<?php

declare(strict_types=1);

namespace App\Providers;

use App\Auth\ApiKeyGuard;
use App\Events\AI\ImageGenerationFinalized;
use App\Listeners\AI\QueueImageGenerationWebhook;
use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\ChatCron;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\LlmModel;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\User;
use App\Policies\AgentPolicy;
use App\Policies\ApiKeyPolicy;
use App\Policies\ChatCronPolicy;
use App\Policies\CompanyInvitationPolicy;
use App\Policies\CompanyMembershipPolicy;
use App\Policies\CompanyPolicy;
use App\Policies\LlmModelPolicy;
use App\Policies\ProjectPolicy;
use App\Policies\ProjectSkillPolicy;
use App\Policies\ProjectToolPolicy;
use App\Policies\TeamPolicy;
use App\Policies\UserPolicy;
use App\Services\Auth\HumanSessionPasswordFingerprint;
use App\Services\ChatCron\CronServiceClient;
use App\Services\ChatCron\CronServiceSignature;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\ManagedWorkspaceFileReader;
use Illuminate\Auth\Events\Login;
use Illuminate\Auth\Notifications\ResetPassword;
use Illuminate\Auth\Notifications\VerifyEmail;
use Illuminate\Contracts\Auth\Authenticatable;
use Illuminate\Http\Request;
use Illuminate\Notifications\Messages\MailMessage;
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
        $this->app->bind(FakeFilesystemClient::class, static fn (): FakeFilesystemClient => FakeFilesystemClient::fromConfig());
        $this->app->bind(WorkspaceFileService::class, static fn ($app): WorkspaceFileService => new WorkspaceFileService($app->make(FakeFilesystemClient::class), $app->make(ManagedWorkspaceFileReader::class)));
        $this->app->scoped(ProjectContext::class);
    }

    public function boot(): void
    {
        if ($this->app->environment('production')) {
            URL::forceScheme('https');
        }

        Gate::policy(ApiKey::class, ApiKeyPolicy::class);
        Gate::policy(ChatCron::class, ChatCronPolicy::class);
        Gate::policy(AgentDefinition::class, AgentPolicy::class);
        Gate::policy(LlmModel::class, LlmModelPolicy::class);
        Gate::policy(Team::class, TeamPolicy::class);
        Gate::policy(Company::class, CompanyPolicy::class);
        Gate::policy(Project::class, ProjectPolicy::class);
        Gate::policy(ProjectSkill::class, ProjectSkillPolicy::class);
        Gate::policy(ProjectTool::class, ProjectToolPolicy::class);
        Gate::policy(CompanyInvitation::class, CompanyInvitationPolicy::class);
        Gate::policy(CompanyMembership::class, CompanyMembershipPolicy::class);
        Gate::policy(User::class, UserPolicy::class);

        Auth::viaRequest('api-key', fn (Request $request): ?Authenticatable => app(ApiKeyGuard::class)($request));

        Event::listen(
            ImageGenerationFinalized::class,
            QueueImageGenerationWebhook::class,
        );

        Event::listen(Login::class, function (Login $event): void {
            if ($event->guard === 'web' && $event->user instanceof User) {
                app(HumanSessionPasswordFingerprint::class)->capture($event->user, 'web');
            }
        });

        VerifyEmail::createUrlUsing(static fn (User $user): string => url('/console/verify-email/').'#verification_url='.rawurlencode(URL::temporarySignedRoute(
            'verification.verify',
            now()->addMinutes((int) config('auth.verification.expire', 60)),
            [
                'id' => $user->getKey(),
                'hash' => sha1($user->getEmailForVerification()),
            ],
        )));

        VerifyEmail::toMailUsing(static fn (User $user, string $verificationUrl): MailMessage => (new MailMessage)
            ->subject('Verify your email for Envai Teams')
            ->from((string) config('mail.from.address'), 'Envai Teams')
            ->view('emails.auth.verify-email', ['verificationUrl' => $verificationUrl])
            ->text('emails.auth.verify-email-text', ['verificationUrl' => $verificationUrl]));

        ResetPassword::createUrlUsing(static function (User $user, string $token): string {
            $baseUrl = (string) (config('envai.auth.password_reset_url') ?: url('/reset-password'));

            return $baseUrl.'#token='.rawurlencode($token).'&email='.rawurlencode((string) $user->getEmailForPasswordReset());
        });
    }
}
