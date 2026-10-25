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
use App\Actions\v1\Chat\GetChatAction;
use App\Actions\v1\Chat\IndexChatAction;
use App\Actions\v1\Chat\StoreChatAction;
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
use App\Actions\v1\Completion\GetCompletionAction;
use App\Actions\v1\Completion\IndexCompletionAction;
use App\Actions\v1\Image\Generate as ImageGenerate;
use App\Actions\v1\Image\Get as ImageGet;
use App\Actions\v1\Image\Models as ImageModels;
use App\Actions\v1\Image\Upload as ImageUpload;
use App\Actions\v1\Model\IndexModelAction;
use App\Actions\v1\ProviderWebhook\Handle as ProviderWebhookHandle;
use App\Actions\v1\System\UpSystemAction;
use App\Actions\v1\Team\DeleteTeamAction;
use App\Actions\v1\Team\GetTeamAction;
use App\Actions\v1\Team\IndexTeamAction;
use App\Actions\v1\Team\StoreTeamAction;
use App\Actions\v1\Team\UpdateTeamAction;
use App\Actions\v1\Tests\Images\GenerateImageAction;
use App\Actions\v1\UserTool\DeleteUserToolAction;
use App\Actions\v1\UserTool\GetUserToolAction;
use App\Actions\v1\UserTool\IndexUserToolAction;
use App\Actions\v1\UserTool\StoreUserToolAction;
use App\Actions\v1\UserTool\UpdateUserToolAction;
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

    Route::group(['prefix' => 'tests'], function () {
        Route::post('/images/generate', GenerateImageAction::class)->middleware(['throttle:10,1', 'env.local_testing']);
    });

    Route::group(['prefix' => 'images', 'middleware' => 'auth:web,api-key'], function () {
        Route::post('/generations', ImageGenerate::class)->middleware('throttle:30,1');
        Route::get('/generations/{record}', ImageGet::class);
        Route::post('/uploads', ImageUpload::class)->middleware('throttle:20,1');
        Route::get('/models', ImageModels::class);
    });

    Route::get('/artifacts/download', ArtifactDownload::class)
        ->name('artifacts.download');

    Route::group(['prefix' => 'webhooks/providers', 'middleware' => 'throttle:120,1'], function () {
        Route::post('/{provider}', ProviderWebhookHandle::class);
    });

    Route::group(['prefix' => 'workspaces', 'middleware' => 'auth:web,api-key'], function () {
        Route::post('/', StoreWorkspaceAction::class);
        Route::get('/', IndexWorkspaceAction::class);

        Route::group(['prefix' => '{workspace}'], function () {
            Route::get('/', GetWorkspaceAction::class);
            Route::put('/', UpdateWorkspaceAction::class);

            Route::group(['prefix' => 'files'], function () {
                Route::post('/sources', UploadSourceWikiAction::class)->middleware('contract:3');
                Route::get('/sources/{file_id}', GetSourceWikiAction::class)->middleware('contract:3');
                Route::get('/sources/{file_id}/download', DownloadSourceWikiAction::class)->middleware('contract:3');
                Route::get('/', IndexWorkspaceFileAction::class);
                Route::get('/download', DownloadWorkspaceFileAction::class);
                Route::post('/convert-to-pdf', ConvertToPdfWorkspaceFileAction::class)->middleware('throttle:10,1');
                Route::post('/', CreateWorkspaceFileAction::class);
                Route::put('/', UpdateWorkspaceFileAction::class);
                Route::delete('/', DeleteWorkspaceFileAction::class);
            });

            Route::group(['prefix' => 'wiki', 'middleware' => 'contract:3'], function () {
                Route::post('/outbox/files', StageSourceWikiAction::class);
                Route::post('/inbox/runs', RunInboxWikiAction::class);
                Route::post('/outbox/runs', RunOutboxWikiAction::class);
                Route::post('/syncs', SyncWikiAction::class);
                Route::get('/operations/{operation_id}', GetOperationWikiAction::class);
                Route::get('/categories', ListCategoriesWikiAction::class);
                Route::get('/categories/{category_id}/index', GetCategoryIndexWikiAction::class);
            });

            Route::group(['prefix' => 'chats'], function () {
                Route::post('/', StoreChatAction::class);
                Route::get('/', IndexChatAction::class);
                Route::group(['prefix' => '{chat}/attachments', 'middleware' => 'contract:3'], function (): void {
                    Route::post('/', UploadChatAttachmentAction::class);
                    Route::get('/', IndexChatAttachmentAction::class);
                    Route::get('/{attachment_id}', GetChatAttachmentAction::class);
                    Route::get('/{attachment_id}/download', DownloadChatAttachmentAction::class);
                    Route::post('/{attachment_id}/retry', RetryChatAttachmentAction::class);
                    Route::delete('/{attachment_id}', DeleteChatAttachmentAction::class);
                });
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

    Route::group(['prefix' => 'agents', 'middleware' => 'auth:web,api-key'], function () {
        Route::post('/', StoreAgentAction::class);
        Route::get('/', IndexAgentAction::class);

        Route::group(['prefix' => '{agent}'], function () {
            Route::get('/', GetAgentAction::class);
            Route::put('/', UpdateAgentAction::class);
            Route::delete('/', DeleteAgentAction::class);
        });
    });

    Route::group(['prefix' => 'teams', 'middleware' => 'auth:web,api-key'], function () {
        Route::post('/', StoreTeamAction::class);
        Route::get('/', IndexTeamAction::class);

        Route::group(['prefix' => '{team}'], function () {
            Route::get('/', GetTeamAction::class);
            Route::put('/', UpdateTeamAction::class);
            Route::delete('/', DeleteTeamAction::class);
        });
    });

    Route::group(['prefix' => 'models', 'middleware' => 'auth:web,api-key'], function () {
        Route::get('/', IndexModelAction::class);
    });

    Route::group(['prefix' => 'api-keys', 'middleware' => 'auth:web,api-key'], function () {
        Route::post('/', StoreApiKeyAction::class);
        Route::get('/', IndexApiKeyAction::class);

        Route::group(['prefix' => '{apiKey}'], function () {
            Route::delete('/', DeleteApiKeyAction::class);
        });
    });

    Route::group(['prefix' => 'tools', 'middleware' => 'auth:web,api-key'], function () {
        Route::post('/', StoreUserToolAction::class);
        Route::get('/', IndexUserToolAction::class);
        Route::get('/{tool}', GetUserToolAction::class);
        Route::put('/{tool}', UpdateUserToolAction::class);
        Route::delete('/{tool}', DeleteUserToolAction::class);
    });
});

Route::post('/v1/internal/wiki/dispatch', DispatchWikiAction::class);

Route::post('/v1/wiki/providers/elevenlabs/callback', ReceiveElevenLabsCallbackAction::class);

Route::post('/v1/internal/chat-attachments/resolve', ResolveChatAttachmentAction::class);
