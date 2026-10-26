<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenantMutationGuard;
use Closure;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpFoundation\Response;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Throwable;

final class GuardProjectContent
{
    private const array DELETE_TARGETS = ['agent', 'team', 'tool', 'apiKey'];

    public function __construct(
        private readonly ProjectContext $context,
        private readonly TenantMutationGuard $guard,
    ) {}

    public function handle(Request $request, Closure $next): Response
    {
        if ($request->isMethodSafe() || ! $this->context->isResolved() || $this->context->projectIdOrNull() === null) {
            return $next($request);
        }

        DB::beginTransaction();

        try {
            try {
                $this->lockBoundContent($request);
            } catch (ModelNotFoundException) {
                throw new NotFoundHttpException;
            }

            $response = $next($request);
            DB::commit();

            return $response;
        } catch (Throwable $exception) {
            DB::rollBack();

            throw $exception;
        }
    }

    private function lockBoundContent(Request $request): void
    {
        $projectId = $this->context->projectId();
        $deleteTarget = $request->isMethod('DELETE') ? $this->deleteTarget($request) : null;

        $this->guard->lockProject($projectId);

        $workspaceId = $this->routeId($request, 'workspace');
        $chatId = $this->routeId($request, 'chat');

        if ($workspaceId !== null) {
            $this->guard->lockWorkspace($projectId, $workspaceId, $deleteTarget !== 'workspace');
        }

        if ($chatId !== null) {
            $this->guard->lockChat($projectId, $workspaceId ?? $this->chatWorkspaceId($request), $chatId, $deleteTarget !== 'chat');
        }

        $agentId = $this->routeId($request, 'agent');

        if ($agentId !== null) {
            $this->guard->lockAgent($projectId, $agentId, $deleteTarget !== 'agent');
        }

        $teamId = $this->routeId($request, 'team');

        if ($teamId !== null) {
            $this->guard->lockTeam($projectId, $teamId, $deleteTarget !== 'team');
        }

        $toolName = $this->routeToolName($request);

        if ($toolName !== null) {
            $this->guard->lockProjectTool($projectId, $toolName, $deleteTarget !== 'tool');
        }

        $apiKeyId = $this->routeId($request, 'apiKey');

        if ($apiKeyId !== null) {
            $this->guard->lockApiKey($projectId, $apiKeyId, $deleteTarget !== 'apiKey');
        }
    }

    private function deleteTarget(Request $request): ?string
    {
        foreach (self::DELETE_TARGETS as $name) {
            if ($request->route()?->parameter($name) !== null) {
                return $name;
            }
        }

        return null;
    }

    private function routeId(Request $request, string $name): ?string
    {
        $value = $request->route()?->parameter($name);

        if ($value instanceof Model) {
            return (string) $value->getKey();
        }

        return is_string($value) && $value !== '' ? $value : null;
    }

    private function routeToolName(Request $request): ?string
    {
        $value = $request->route()?->parameter('tool');

        if (is_object($value) && isset($value->name)) {
            return (string) $value->name;
        }

        return is_string($value) && $value !== '' ? $value : null;
    }

    private function chatWorkspaceId(Request $request): string
    {
        $chat = $request->route()?->parameter('chat');

        if ($chat instanceof Model) {
            return (string) $chat->getAttribute('workspace_id');
        }

        return '';
    }
}
