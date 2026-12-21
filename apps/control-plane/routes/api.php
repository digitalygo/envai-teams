<?php

declare(strict_types=1);

use App\Actions\v1\Agent\DeleteAgentAction;
use App\Actions\v1\Agent\GetAgentAction;
use App\Actions\v1\Agent\IndexAgentAction;
use App\Actions\v1\Agent\StoreAgentAction;
use App\Actions\v1\Agent\UpdateAgentAction;
use App\Actions\v1\ApiKey\DeleteApiKeyAction;
use App\Actions\v1\ApiKey\IndexApiKeyAction;
use App\Actions\v1\ApiKey\StoreApiKeyAction;
use App\Actions\v1\Artifact\Download as ArtifactDownload;
use App\Actions\v1\Auth\CsrfAuthAction;
use App\Actions\v1\Auth\DestroySessionAuthAction;
use App\Actions\v1\Auth\ForgotPasswordAuthAction;
use App\Actions\v1\Auth\LoginAuthAction;
use App\Actions\v1\Auth\MeAuthAction;
use App\Actions\v1\Auth\RegisterAuthAction;
use App\Actions\v1\Auth\RegisterFromInvitationAuthAction;
use App\Actions\v1\Auth\ResetPasswordAuthAction;
use App\Actions\v1\Auth\SendEmailVerificationNotificationAuthAction;
use App\Actions\v1\Auth\VerifyEmailAuthAction;
use App\Actions\v1\Billing\GetApiKeySpendLimitBillingAction;
use App\Actions\v1\Billing\GetProjectSpendLimitBillingAction;
use App\Actions\v1\Billing\GetWalletBillingAction;
use App\Actions\v1\Billing\IndexTransactionBillingAction;
use App\Actions\v1\Billing\QuoteTopupBillingAction;
use App\Actions\v1\Billing\ReceiveStripeWebhookBillingAction;
use App\Actions\v1\Billing\SetupPaymentMethodBillingAction;
use App\Actions\v1\Billing\StoreTopupBillingAction;
use App\Actions\v1\Billing\UpdateApiKeySpendLimitBillingAction;
use App\Actions\v1\Billing\UpdateAutoRechargeBillingAction;
use App\Actions\v1\Billing\UpdateProjectSpendLimitBillingAction;
use App\Actions\v1\Chat\DeleteChatAction;
use App\Actions\v1\Chat\GetChatAction;
use App\Actions\v1\Chat\IndexChatAction;
use App\Actions\v1\Chat\StoreChatAction;
use App\Actions\v1\Chat\UpdateChatAction;
use App\Actions\v1\ChatAttachment\DeleteChatAttachmentAction;
use App\Actions\v1\ChatAttachment\DownloadChatAttachmentAction;
use App\Actions\v1\ChatAttachment\GetChatAttachmentAction;
use App\Actions\v1\ChatAttachment\IndexChatAttachmentAction;
use App\Actions\v1\ChatAttachment\ResolveChatAttachmentAction;
use App\Actions\v1\ChatAttachment\RetryChatAttachmentAction;
use App\Actions\v1\ChatAttachment\UploadChatAttachmentAction;
use App\Actions\v1\ChatCron\DeleteChatCronAction;
use App\Actions\v1\ChatCron\GetChatCronAction;
use App\Actions\v1\ChatCron\IndexChatCronAction;
use App\Actions\v1\ChatCron\UpdateChatCronAction;
use App\Actions\v1\Company\DeleteCompanyAction;
use App\Actions\v1\Company\GetCompanyAction;
use App\Actions\v1\Company\IndexCompanyAction;
use App\Actions\v1\Company\StoreCompanyAction;
use App\Actions\v1\Company\UpdateCompanyAction;
use App\Actions\v1\Company\UsageCompanyAction;
use App\Actions\v1\CompanyInvitation\DeleteCompanyInvitationAction;
use App\Actions\v1\CompanyInvitation\IndexCompanyInvitationAction;
use App\Actions\v1\CompanyInvitation\ResendCompanyInvitationAction;
use App\Actions\v1\CompanyInvitation\StoreCompanyInvitationAction;
use App\Actions\v1\CompanyMember\DeleteCompanyMemberAction;
use App\Actions\v1\CompanyMember\IndexCompanyMemberAction;
use App\Actions\v1\CompanyMember\UpdateCompanyMemberAction;
use App\Actions\v1\Completion\GetCompletionAction;
use App\Actions\v1\Completion\IndexCompletionAction;
use App\Actions\v1\Image\Generate as ImageGenerate;
use App\Actions\v1\Image\Get as ImageGet;
use App\Actions\v1\Image\GetHistoryImageAction;
use App\Actions\v1\Image\IndexGenerationsImageAction;
use App\Actions\v1\Image\Models as ImageModels;
use App\Actions\v1\Image\Upload as ImageUpload;
use App\Actions\v1\Invitation\AcceptInvitationAction;
use App\Actions\v1\Invitation\ResolveInvitationAction;
use App\Actions\v1\Model\GetPublicOpenRouterEndpointsAction;
use App\Actions\v1\Model\IndexModelAction;
use App\Actions\v1\Project\DeleteProjectAction;
use App\Actions\v1\Project\GetProjectAction;
use App\Actions\v1\Project\IndexProjectAction;
use App\Actions\v1\Project\LogsProjectAction;
use App\Actions\v1\Project\ProjectCallsAction;
use App\Actions\v1\Project\RecentCallsProjectAction;
use App\Actions\v1\Project\StoreProjectAction;
use App\Actions\v1\Project\UpdateProjectAction;
use App\Actions\v1\Project\UsageProjectAction;
use App\Actions\v1\ProjectMember\DeleteProjectMemberAction;
use App\Actions\v1\ProjectMember\IndexProjectMemberAction;
use App\Actions\v1\ProjectMember\UpdateProjectMemberAction;
use App\Actions\v1\ProjectSkill\DeleteProjectSkillAction;
use App\Actions\v1\ProjectSkill\GetProjectSkillAction;
use App\Actions\v1\ProjectSkill\IndexProjectSkillAction;
use App\Actions\v1\ProjectSkill\StoreProjectSkillAction;
use App\Actions\v1\ProjectSkill\UpdateProjectSkillAction;
use App\Actions\v1\ProjectTool\DeleteProjectToolAction;
use App\Actions\v1\ProjectTool\GetProjectToolAction;
use App\Actions\v1\ProjectTool\IndexProjectToolAction;
use App\Actions\v1\ProjectTool\StoreProjectToolAction;
use App\Actions\v1\ProjectTool\UpdateProjectToolAction;
use App\Actions\v1\ProviderWebhook\Handle as ProviderWebhookHandle;
use App\Actions\v1\System\UpSystemAction;
use App\Actions\v1\Team\DeleteTeamAction;
use App\Actions\v1\Team\GetTeamAction;
use App\Actions\v1\Team\IndexTeamAction;
use App\Actions\v1\Team\StoreTeamAction;
use App\Actions\v1\Team\UpdateTeamAction;
use App\Actions\v1\Tests\Images\GenerateImageAction;
use App\Actions\v1\User\GetUserAction;
use App\Actions\v1\User\IndexUserAction;
use App\Actions\v1\User\UpdatePlatformRoleUserAction;
use App\Actions\v1\Wiki\DispatchWikiAction;
use App\Actions\v1\Wiki\DownloadSourceWikiAction;
use App\Actions\v1\Wiki\GetCategoryIndexWikiAction;
use App\Actions\v1\Wiki\GetOperationWikiAction;
use App\Actions\v1\Wiki\GetSourceWikiAction;
use App\Actions\v1\Wiki\ListCategoriesWikiAction;
use App\Actions\v1\Wiki\ReceiveElevenLabsCallbackAction;
use App\Actions\v1\Wiki\RunInboxWikiAction;
use App\Actions\v1\Wiki\RunOutboxWikiAction;
use App\Actions\v1\Wiki\StageSourceWikiAction;
use App\Actions\v1\Wiki\SyncWikiAction;
use App\Actions\v1\Wiki\UploadSourceWikiAction;
use App\Actions\v1\Workspace\DeleteWorkspaceAction;
use App\Actions\v1\Workspace\GetWorkspaceAction;
use App\Actions\v1\Workspace\IndexWorkspaceAction;
use App\Actions\v1\Workspace\StoreWorkspaceAction;
use App\Actions\v1\Workspace\UpdateWorkspaceAction;
use App\Actions\v1\WorkspaceFile\ConvertToPdfWorkspaceFileAction;
use App\Actions\v1\WorkspaceFile\CreateWorkspaceFileAction;
use App\Actions\v1\WorkspaceFile\DeleteWorkspaceFileAction;
use App\Actions\v1\WorkspaceFile\DownloadWorkspaceFileAction;
use App\Actions\v1\WorkspaceFile\IndexWorkspaceFileAction;
use App\Actions\v1\WorkspaceFile\UpdateWorkspaceFileAction;
use Illuminate\Support\Facades\Route;

Route::get('/', function () {
    return [];
});

Route::group(['prefix' => 'v1'], function () {
    Route::get('/up', UpSystemAction::class);

    Route::group(['prefix' => 'auth', 'middleware' => 'human.bearer'], function (): void {
        Route::group(['middleware' => 'web'], function (): void {
            Route::get('/csrf', CsrfAuthAction::class);
            Route::post('/register', RegisterAuthAction::class);
            Route::post('/register-from-invitation', RegisterFromInvitationAuthAction::class);
            Route::post('/login', LoginAuthAction::class);
            Route::post('/password/forgot', ForgotPasswordAuthAction::class);
            Route::post('/password/reset', ResetPasswordAuthAction::class);

            Route::get('/email/verify/{id}/{hash}', VerifyEmailAuthAction::class)
                ->middleware('signed')
                ->name('verification.verify');

            Route::group(['middleware' => ['auth:web', 'auth.session']], function (): void {
                Route::delete('/session', DestroySessionAuthAction::class);
                Route::get('/me', MeAuthAction::class);
                Route::post('/email/verification-notification', SendEmailVerificationNotificationAuthAction::class);
            });
        });
    });

    Route::group(['prefix' => 'tests'], function () {
        Route::post('/images/generate', GenerateImageAction::class)->middleware(['throttle:10,1', 'env.local_testing']);
    });

    Route::group(['prefix' => 'images', 'middleware' => ['human.session', 'human.bearer', 'auth:web', 'human.session.integrity', 'verified.human', 'human.csrf', 'project.context', 'project.live']], function () {
        Route::get('/generations', IndexGenerationsImageAction::class);
        Route::get('/history/{record}', GetHistoryImageAction::class);
    });

    Route::group(['prefix' => 'images', 'middleware' => ['human.session.bearer_stateless', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context', 'project.live', 'verified.human']], function () {
        Route::post('/generations', ImageGenerate::class)->middleware(['throttle:30,1', 'project.paid']);
    });

    Route::group(['prefix' => 'images', 'middleware' => ['human.session', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context', 'project.live', 'verified.human']], function () {
        Route::get('/generations/{record}', ImageGet::class);
        Route::post('/uploads', ImageUpload::class)->middleware(['throttle:20,1', 'project.paid']);
        Route::get('/models', ImageModels::class);
    });

    Route::group(['prefix' => 'invitations', 'middleware' => ['human.bearer', 'web']], function (): void {
        Route::post('/resolve', ResolveInvitationAction::class);
    });

    Route::group(['prefix' => 'invitations', 'middleware' => ['human.bearer', 'web', 'auth:web', 'auth.session']], function (): void {
        Route::post('/accept', AcceptInvitationAction::class);
    });

    Route::group(['middleware' => ['human.bearer', 'web', 'auth:web', 'auth.session', 'verified.human']], function (): void {
        Route::group(['prefix' => 'companies'], function (): void {
            Route::get('/', IndexCompanyAction::class);
            Route::post('/', StoreCompanyAction::class);

            Route::group(['prefix' => '{company}'], function (): void {
                Route::get('/', GetCompanyAction::class);
                Route::put('/', UpdateCompanyAction::class)->middleware('company.live');
                Route::delete('/', DeleteCompanyAction::class);
                Route::get('/usage', UsageCompanyAction::class);
                Route::get('/billing/wallet', GetWalletBillingAction::class);
                Route::get('/billing/transactions', IndexTransactionBillingAction::class);
                Route::post('/billing/top-up-quotes', QuoteTopupBillingAction::class);
                Route::post('/billing/top-ups', StoreTopupBillingAction::class);
                Route::post('/billing/payment-methods/setup', SetupPaymentMethodBillingAction::class);
                Route::put('/billing/auto-recharge', UpdateAutoRechargeBillingAction::class);

                Route::group(['prefix' => 'members'], function (): void {
                    Route::get('/', IndexCompanyMemberAction::class);
                    Route::put('/{user}', UpdateCompanyMemberAction::class)->middleware('company.live');
                    Route::delete('/{user}', DeleteCompanyMemberAction::class)->middleware('company.live');
                });

                Route::group(['prefix' => 'invitations'], function (): void {
                    Route::get('/', IndexCompanyInvitationAction::class);
                    Route::post('/', StoreCompanyInvitationAction::class)->middleware('company.live');
                    Route::delete('/{invitation}', DeleteCompanyInvitationAction::class)->middleware('company.live');
                    Route::post('/{invitation}/resend', ResendCompanyInvitationAction::class)->middleware('company.live');
                });

                Route::group(['prefix' => 'projects'], function (): void {
                    Route::get('/', IndexProjectAction::class);
                    Route::post('/', StoreProjectAction::class)->middleware('company.live');
                });
            });
        });

        Route::group(['prefix' => 'projects'], function (): void {
            Route::group(['prefix' => '{project}'], function (): void {
                Route::get('/', GetProjectAction::class);
                Route::put('/', UpdateProjectAction::class);
                Route::delete('/', DeleteProjectAction::class);

                Route::group(['prefix' => 'members'], function (): void {
                    Route::get('/', IndexProjectMemberAction::class);
                    Route::put('/{user}', UpdateProjectMemberAction::class);
                    Route::delete('/{user}', DeleteProjectMemberAction::class);
                });
            });
        });

        Route::group(['prefix' => 'users'], function (): void {
            Route::get('/', IndexUserAction::class);
            Route::get('/{user}', GetUserAction::class);
            Route::put('/{user}/platform-role', UpdatePlatformRoleUserAction::class);
        });
    });

    Route::get('/artifacts/download', ArtifactDownload::class)
        ->name('artifacts.download');

    Route::group(['prefix' => 'webhooks/providers', 'middleware' => 'throttle:120,1'], function () {
        Route::post('/{provider}', ProviderWebhookHandle::class);
    });

    Route::post('/billing/webhooks/stripe', ReceiveStripeWebhookBillingAction::class)
        ->middleware('throttle:120,1');

    Route::group(['prefix' => 'workspaces', 'middleware' => ['human.session', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context', 'verified.human']], function () {
        Route::post('/', StoreWorkspaceAction::class)->middleware('project.live');
        Route::get('/', IndexWorkspaceAction::class);

        Route::group(['prefix' => '{workspace}'], function () {
            Route::get('/', GetWorkspaceAction::class);
            Route::put('/', UpdateWorkspaceAction::class)->middleware('project.live');
            Route::delete('/', DeleteWorkspaceAction::class);

            Route::group(['prefix' => 'files', 'middleware' => 'project.live'], function () {
                Route::post('/sources', UploadSourceWikiAction::class)->middleware(['contract:3', 'project.paid']);
                Route::get('/sources/{file_id}', GetSourceWikiAction::class)->middleware('contract:3');
                Route::get('/sources/{file_id}/download', DownloadSourceWikiAction::class)->middleware('contract:3');
                Route::get('/', IndexWorkspaceFileAction::class);
                Route::get('/download', DownloadWorkspaceFileAction::class);
                Route::post('/convert-to-pdf', ConvertToPdfWorkspaceFileAction::class)->middleware(['throttle:10,1', 'project.paid']);
                Route::post('/', CreateWorkspaceFileAction::class);
                Route::put('/', UpdateWorkspaceFileAction::class);
                Route::delete('/', DeleteWorkspaceFileAction::class);
            });

            Route::group(['prefix' => 'wiki', 'middleware' => ['contract:3', 'project.live']], function () {
                Route::post('/outbox/files', StageSourceWikiAction::class)->middleware('project.paid');
                Route::post('/inbox/runs', RunInboxWikiAction::class)->middleware('project.paid');
                Route::post('/outbox/runs', RunOutboxWikiAction::class)->middleware('project.paid');
                Route::post('/syncs', SyncWikiAction::class)->middleware('project.paid');
                Route::get('/operations/{operation_id}', GetOperationWikiAction::class);
                Route::get('/categories', ListCategoriesWikiAction::class);
                Route::get('/categories/{category_id}/index', GetCategoryIndexWikiAction::class);
            });

            Route::group(['prefix' => 'chats'], function () {
                Route::post('/', StoreChatAction::class)->middleware('project.live');
                Route::get('/', IndexChatAction::class);
                Route::group(['prefix' => '{chat}/attachments', 'middleware' => ['contract:3', 'project.live']], function (): void {
                    Route::post('/', UploadChatAttachmentAction::class)->middleware('project.paid');
                    Route::get('/', IndexChatAttachmentAction::class);
                    Route::get('/{attachment_id}', GetChatAttachmentAction::class);
                    Route::get('/{attachment_id}/download', DownloadChatAttachmentAction::class);
                    Route::post('/{attachment_id}/retry', RetryChatAttachmentAction::class)->middleware('project.paid');
                    Route::delete('/{attachment_id}', DeleteChatAttachmentAction::class);
                });
                Route::put('/{chat}', UpdateChatAction::class)->scopeBindings()->middleware('project.live');
                Route::delete('/{chat}', DeleteChatAction::class)->scopeBindings();
                Route::get('/{chat}', GetChatAction::class)->scopeBindings();
                Route::get('/{chat}/completions', IndexCompletionAction::class)->scopeBindings()->middleware('contract');
                Route::get('/{chat}/completions/{completion}', GetCompletionAction::class)->scopeBindings()->middleware('contract');
            });

            Route::group(['prefix' => 'crons'], function () {
                Route::get('/', IndexChatCronAction::class);
                Route::get('/{cron}', GetChatCronAction::class);
                Route::patch('/{cron}', UpdateChatCronAction::class);
                Route::delete('/{cron}', DeleteChatCronAction::class);
            });
        });
    });

    Route::group(['prefix' => 'agents', 'middleware' => ['human.session', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context', 'project.live', 'verified.human']], function () {
        Route::post('/', StoreAgentAction::class);
        Route::get('/', IndexAgentAction::class);

        Route::group(['prefix' => '{agent}'], function () {
            Route::get('/', GetAgentAction::class);
            Route::put('/', UpdateAgentAction::class);
            Route::delete('/', DeleteAgentAction::class);
        });
    });

    Route::group(['prefix' => 'teams', 'middleware' => ['human.session', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context', 'project.live', 'verified.human']], function () {
        Route::post('/', StoreTeamAction::class);
        Route::get('/', IndexTeamAction::class);

        Route::group(['prefix' => '{team}'], function () {
            Route::get('/', GetTeamAction::class);
            Route::put('/', UpdateTeamAction::class);
            Route::delete('/', DeleteTeamAction::class);
        });
    });

    Route::group(['prefix' => 'models', 'middleware' => ['human.session', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context:optional', 'verified.human']], function () {
        Route::get('/', IndexModelAction::class);
        Route::get('/{author}/{slug}/endpoints', GetPublicOpenRouterEndpointsAction::class)
            ->where(['author' => '[a-zA-Z0-9_.-]+', 'slug' => '[a-zA-Z0-9_.-]+'])
            ->middleware('throttle:30,1');
    });

    Route::group(['prefix' => 'api-keys', 'middleware' => ['human.session', 'human.bearer', 'auth:web', 'human.session.integrity', 'verified.human', 'human.csrf', 'project.context', 'project.live']], function () {
        Route::post('/', StoreApiKeyAction::class);
        Route::get('/', IndexApiKeyAction::class);

        Route::group(['prefix' => '{apiKey}'], function () {
            Route::get('/spend-limit', GetApiKeySpendLimitBillingAction::class);
            Route::put('/spend-limit', UpdateApiKeySpendLimitBillingAction::class);
            Route::delete('/', DeleteApiKeyAction::class);
        });
    });

    Route::group(['prefix' => 'projects', 'middleware' => ['human.session', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context', 'verified.human']], function () {
        Route::group(['prefix' => '{project}'], function () {
            Route::get('/usage', UsageProjectAction::class);
            Route::get('/logs', LogsProjectAction::class);
            Route::get('/calls', ProjectCallsAction::class)->middleware('human.bearer');
            Route::get('/recent-calls', RecentCallsProjectAction::class)->middleware('human.bearer');
        });
    });

    Route::group(['prefix' => 'tools', 'middleware' => ['human.session', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context', 'project.live', 'verified.human']], function () {
        Route::post('/', StoreProjectToolAction::class);
        Route::get('/', IndexProjectToolAction::class);
        Route::get('/{tool}', GetProjectToolAction::class);
        Route::put('/{tool}', UpdateProjectToolAction::class);
        Route::delete('/{tool}', DeleteProjectToolAction::class);
    });

    Route::group(['prefix' => 'projects', 'middleware' => ['human.session', 'auth.principal', 'human.session.integrity', 'human.csrf', 'project.context', 'project.live', 'verified.human']], function (): void {
        Route::group(['prefix' => '{project}'], function (): void {
            Route::get('/spend-limit', GetProjectSpendLimitBillingAction::class);
            Route::put('/spend-limit', UpdateProjectSpendLimitBillingAction::class);
            Route::get('/skills', IndexProjectSkillAction::class);
            Route::post('/skills', StoreProjectSkillAction::class);
            Route::group(['prefix' => 'skills'], function (): void {
                Route::get('/{skill_id}', GetProjectSkillAction::class);
                Route::put('/{skill_id}', UpdateProjectSkillAction::class);
                Route::delete('/{skill_id}', DeleteProjectSkillAction::class);
            });
        });
    });
});

Route::post('/v1/internal/wiki/dispatch', DispatchWikiAction::class);

Route::post('/v1/wiki/providers/elevenlabs/callback', ReceiveElevenLabsCallbackAction::class);

Route::post('/v1/internal/chat-attachments/resolve', ResolveChatAttachmentAction::class);
