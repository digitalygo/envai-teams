<?php

declare(strict_types=1);

use App\Http\Requests\v1\ChatCron\DeleteChatCronRequest;
use App\Http\Requests\v1\ChatCron\GetChatCronRequest;
use App\Models\ChatCron;
use App\Models\User;
use App\Models\Workspace;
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
    $owner = new User;
    $owner->id = 'usr_01j5abcdefghjkmnpqrstvwxyz';

    $intruder = new User;
    $intruder->id = 'usr_01j5abcdefghjkmnpqrstvwxy0';

    $workspace = new Workspace;
    $workspace->id = 'wsp_01j5abcdefghjkmnpqrstvwxyz';
    $workspace->user_id = $owner->getKey();

    $cron = new ChatCron;
    $cron->id = 'cron_01j5abcdefghjkmnpqrstvwxyz';
    $cron->user_id = $owner->getKey();
    $cron->workspace_id = $workspace->getKey();

    return [$owner, $intruder, $workspace, $cron];
}

describe('chat cron request authorization', function (): void {
    it('fails closed when the bound context is missing', function (string $requestClass): void {
        [$owner, $intruder, $workspace, $cron] = chatCronAuthorizationFixture();

        expect(chatCronAuthorizationRequest($requestClass, null, $workspace, $owner)->authorize())->toBeFalse()
            ->and(chatCronAuthorizationRequest($requestClass, $cron, null, $owner)->authorize())->toBeFalse()
            ->and(chatCronAuthorizationRequest($requestClass, $cron, $workspace, null)->authorize())->toBeFalse();

        expect($intruder->getKey())->not->toBe($owner->getKey());
    })->with([[GetChatCronRequest::class], [DeleteChatCronRequest::class]]);

    it('hides a foreign owner behind a not found and allows the owner', function (string $requestClass): void {
        [$owner, $intruder, $workspace, $cron] = chatCronAuthorizationFixture();

        $foreign = chatCronAuthorizationRequest($requestClass, $cron, $workspace, $intruder);

        expect(fn () => $foreign->authorize())->toThrow(NotFoundHttpException::class);

        $this->actingAs($owner);

        expect(chatCronAuthorizationRequest($requestClass, $cron, $workspace, $owner)->authorize())->toBeTrue();
    })->with([[GetChatCronRequest::class], [DeleteChatCronRequest::class]]);
});
