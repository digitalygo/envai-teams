<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Auth\ProjectKeyPrincipal;
use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenancyAccess;
use Closure;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Contracts\Auth\Middleware\AuthenticatesRequests;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Http\Request;
use Illuminate\Validation\ValidationException;
use Symfony\Component\HttpFoundation\Response;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;

final class ResolveProjectContext implements AuthenticatesRequests
{
    public function __construct(
        private readonly ProjectContext $context,
        private readonly TenancyAccess $access,
    ) {}

    public function handle(Request $request, Closure $next, ?string $mode = null): Response
    {
        $principal = $request->user();
        $optional = $mode === 'optional';

        if ($principal instanceof ProjectKeyPrincipal) {
            $this->resolveForKey($request, $principal);

            return $next($request);
        }

        if (! $principal instanceof User) {
            throw new AuthenticationException;
        }

        return $this->resolveForHuman($request, $principal, $optional, $next);
    }

    private function resolveForKey(Request $request, ProjectKeyPrincipal $principal): void
    {
        $header = $request->header('X-Envai-Project-Id');

        if ($header !== null && $header !== '' && $header !== $principal->projectId()) {
            throw new AccessDeniedHttpException('The project header does not match the API key project.');
        }

        $this->context->initializeForProjectKey($principal);
        $this->bindForProject($request, $principal->projectId());
    }

    private function resolveForHuman(Request $request, User $user, bool $optional, Closure $next): Response
    {
        $header = $request->header('X-Envai-Project-Id');

        if ($header !== null && $header !== '') {
            $project = $this->access->visibleProject($user, $header);
            $this->context->initializeForHuman($user, $project->getKey());
            $this->bindForProject($request, $project->getKey());

            return $next($request);
        }

        $project = $this->projectFromRoute($request, $user);
        $workspace = $this->workspaceFromRoute($request, $user, $project);

        if ($workspace !== null) {
            $project = $workspace->project;
            $this->context->initializeForHuman($user, $project->getKey());
            $request->route()?->setParameter('workspace', $workspace);
            $this->bindForProject($request, $project->getKey());

            return $next($request);
        }

        if ($project !== null) {
            $this->context->initializeForHuman($user, $project->getKey());
            $this->bindForProject($request, $project->getKey());

            return $next($request);
        }

        $model = $this->modelFromRoute($request, $user);

        if ($model !== null) {
            $this->context->initializeForHuman($user, $model->project_id);
            $this->bindForProject($request, $model->project_id);

            return $next($request);
        }

        if ($optional) {
            $this->context->initializeForHuman($user, null);

            return $next($request);
        }

        throw ValidationException::withMessages([
            'project_id' => ['The X-Envai-Project-Id header is required.'],
        ]);
    }

    private function projectFromRoute(Request $request, User $user): ?Project
    {
        $value = $request->route()?->parameter('project');

        if (! is_string($value) || $value === '') {
            return null;
        }

        return $this->access->visibleProject($user, $value);
    }

    private function workspaceFromRoute(Request $request, User $user, ?Project $project): ?Workspace
    {
        $value = $request->route()?->parameter('workspace');

        if (! is_string($value) || $value === '') {
            return null;
        }

        if ($project !== null) {
            return $this->access->projectWorkspace($project, $value);
        }

        return $this->access->visibleWorkspace($user, $value);
    }

    private function modelFromRoute(Request $request, User $user): ?Model
    {
        $route = $request->route();

        if ($route === null) {
            return null;
        }

        foreach (['agent' => AgentDefinition::class, 'team' => Team::class, 'tool' => ProjectTool::class, 'apiKey' => ApiKey::class] as $name => $model) {
            $value = $route->parameter($name);

            if (! is_string($value) || $value === '') {
                continue;
            }

            return match ($model) {
                AgentDefinition::class => $this->access->visibleAgent($user, $value),
                Team::class => $this->access->visibleTeam($user, $value),
                ProjectTool::class => $this->access->visibleProjectTool($user, $value),
                ApiKey::class => $this->access->visibleApiKey($user, $value),
            };
        }

        return null;
    }

    private function bindForProject(Request $request, string $projectId): void
    {
        $route = $request->route();

        if ($route === null) {
            return;
        }

        $workspace = $route->parameter('workspace');

        foreach (['project' => Project::class, 'workspace' => Workspace::class, 'chat' => Chat::class, 'agent' => AgentDefinition::class, 'team' => Team::class, 'tool' => ProjectTool::class, 'apiKey' => ApiKey::class] as $name => $model) {
            $value = $route->parameter($name);

            if ($value instanceof Model) {
                if ($name === 'project' && (string) $value->getKey() !== $projectId) {
                    abort(404);
                }

                if ($name !== 'project' && (string) ($value->project_id ?? '') !== $projectId) {
                    abort(404);
                }

                if ($name === 'workspace') {
                    $workspace = $value;
                }

                if ($name === 'chat' && $workspace instanceof Workspace && (string) $value->workspace_id !== (string) $workspace->getKey()) {
                    abort(404);
                }

                continue;
            }

            if (! is_string($value) || $value === '') {
                continue;
            }

            $query = $model::query();

            if ($name === 'project') {
                $query->whereKey($value)->whereKey($projectId);
            } else {
                $query->where($name === 'tool' ? 'name' : 'id', $value)->where('project_id', $projectId);
            }

            if ($name === 'chat') {
                if ($workspace instanceof Workspace) {
                    $query->where('workspace_id', $workspace->getKey());
                } elseif (is_string($workspace) && $workspace !== '') {
                    $query->where('workspace_id', $workspace);
                }
            }

            $resolved = $query->first();

            if ($resolved === null) {
                abort(404);
            }

            $route->setParameter($name, $resolved);

            if ($name === 'workspace') {
                $workspace = $resolved;
            }
        }
    }
}
