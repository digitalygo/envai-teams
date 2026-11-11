<?php

declare(strict_types=1);

use App\Http\Requests\v1\ChatCron\DeleteChatCronRequest;
use App\Http\Requests\v1\ChatCron\GetChatCronRequest;
use App\Models\ChatCron;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Routing\Route;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

function chatCronAuthorizationRequest(
    string $requestClass,
    ?ChatCron $cron,
    ?Workspace $workspace,
    ?User $user,
    string $method = 'GET',
): FormRequest {
    $request = $requestClass::create('/authorization-probe', $method);

    $route = new Route([$method], '/authorization-probe', []);
    $route->bind($request);
    $route->setParameter('cron', $cron);
    $route->setParameter('workspace', $workspace);

    $request->setRouteResolver(static fn (): Route => $route);
    $request->setUserResolver(static fn (): ?User => $user);

    return $request;
}

function chatCronAuthorizationFixture(): array
{
    $actor = new User;
    $actor->id = 'usr_01j5abcdefghjkmnpqrstvwxyz';

    $otherActor = new User;
    $otherActor->id = 'usr_01j5abcdefghjkmnpqrstvwxy0';

    $workspace = new Workspace;
    $workspace->id = 'wsp_01j5abcdefghjkmnpqrstvwxyz';
    $workspace->project_id = 'prj_01j5abcdefghjkmnpqrstvwxyz';

    $cron = new ChatCron;
    $cron->id = 'cron_01j5abcdefghjkmnpqrstvwxyz';
    $cron->project_id = $workspace->project_id;
    $cron->workspace_id = $workspace->getKey();

    return [$actor, $otherActor, $workspace, $cron];
}

describe('chat cron request authorization', function (): void {
    it('fails closed when the bound context is missing', function (string $requestClass): void {
        [$actor, $otherActor, $workspace, $cron] = chatCronAuthorizationFixture();

        expect(chatCronAuthorizationRequest($requestClass, null, $workspace, $actor)->authorize())->toBeFalse()
            ->and(chatCronAuthorizationRequest($requestClass, $cron, null, $actor)->authorize())->toBeFalse()
            ->and(chatCronAuthorizationRequest($requestClass, $cron, $workspace, null)->authorize())->toBeFalse();

        expect($otherActor->getKey())->not->toBe($actor->getKey());
    })->with([[GetChatCronRequest::class], [DeleteChatCronRequest::class]]);

    it('hides a cron from another project and allows a different creator in the same project', function (string $requestClass): void {
        [$actor, $otherActor, $workspace, $cron] = chatCronAuthorizationFixture();
        $context = app(ProjectContext::class);
        $context->initializeForHuman($otherActor, $cron->project_id);
        $this->actingAs($otherActor);

        expect(chatCronAuthorizationRequest($requestClass, $cron, $workspace, $otherActor)->authorize())->toBeTrue();

        $foreignWorkspace = clone $workspace;
        $foreignWorkspace->project_id = 'prj_01j5abcdefghjkmnpqrstvwxy0';
        $context->initializeForHuman($actor, $foreignWorkspace->project_id);
        $foreign = chatCronAuthorizationRequest($requestClass, $cron, $foreignWorkspace, $actor);

        expect(fn () => $foreign->authorize())->toThrow(NotFoundHttpException::class);
    })->with([[GetChatCronRequest::class], [DeleteChatCronRequest::class]]);
});
