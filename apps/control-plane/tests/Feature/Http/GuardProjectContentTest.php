<?php

declare(strict_types=1);

use App\Enums\PrincipalKind;
use App\Http\Middleware\GuardProjectContent;
use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Tenancy\TenantMutationGuard;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\Request;
use Illuminate\Routing\Route;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpFoundation\Response;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Guard project content', function (): void {
    it('rejects cached agent, team and tool bindings deleted after resolution', function (): void {
        $connection = DB::connection();
        $connection->commit();
        config(['database.connections.pgsql_guard' => config('database.connections.pgsql')]);
        DB::purge('pgsql_guard');
        $secondary = DB::connection('pgsql_guard');
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $agent = AgentDefinition::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'project_id' => $project->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $tool = ProjectTool::factory()->create(['project_id' => $project->getKey(), 'name' => 'guard_tool']);
        app(ProjectContext::class)->initialize(PrincipalKind::User, $project->getKey(), null, null);

        try {
            $secondary->table('workspaces')->where('id', $workspace->getKey())->update(['deleted_at' => now()]);
            $secondary->table('agent_definitions')->where('id', $agent->getKey())->update(['deleted_at' => now()]);
            $secondary->table('teams')->where('id', $team->getKey())->update(['deleted_at' => now()]);
            $secondary->table('chats')->where('id', $chat->getKey())->update(['deleted_at' => now()]);
            $secondary->table('api_keys')->where('id', $apiKey->getKey())->delete();
            $secondary->table('project_tools')->where('id', $tool->getKey())->update(['deleted_at' => now()]);

            foreach ([['workspace', $workspace], ['agent', $agent], ['team', $team], ['tool', $tool], ['chat', $chat], ['apiKey', $apiKey]] as [$parameter, $model]) {
                $called = false;
                $request = Request::create('/api/v1/'.$parameter, 'PUT');
                $route = new Route(['PUT'], '/api/v1/'.$parameter, []);
                $route->bind($request);
                $route->setParameter($parameter, $model);
                $request->setRouteResolver(static fn (): Route => $route);

                expect(fn () => app(GuardProjectContent::class)->handle(
                    $request,
                    function () use (&$called): Response {
                        $called = true;

                        return new Response('ok', 200);
                    },
                ))->toThrow(NotFoundHttpException::class);

                expect($called)->toBeFalse();
            }

            expect(fn () => app(TenantMutationGuard::class)->lockWorkspace($project->getKey(), $workspace->getKey(), false))
                ->toThrow(ModelNotFoundException::class);
        } finally {
            DB::table('project_tools')->where('project_id', $project->getKey())->delete();
            DB::table('chats')->where('workspace_id', $workspace->getKey())->delete();
            DB::table('api_keys')->where('project_id', $project->getKey())->delete();
            DB::table('teams')->where('project_id', $project->getKey())->delete();
            DB::table('agent_definitions')->where('project_id', $project->getKey())->delete();
            DB::table('workspaces')->where('id', $workspace->getKey())->delete();
            DB::table('projects')->where('id', $project->getKey())->delete();
            DB::table('company_memberships')->where('company_id', $company->getKey())->delete();
            DB::table('companies')->where('id', $company->getKey())->delete();
            DB::purge('pgsql_guard');
            $connection->beginTransaction();
        }
    });

    it('locks live chat and api key bindings and accepts routes without delete targets', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'project_id' => $project->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $team->getKey(),
        ]);
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $stringTool = ProjectTool::factory()->create(['project_id' => $project->getKey(), 'name' => 'guard_string_tool']);
        app(ProjectContext::class)->initialize(PrincipalKind::User, $project->getKey(), null, null);

        try {
            foreach ([
                ['GET', '/chats', ['chat' => $chat]],
                ['GET', '/api-keys', ['apiKey' => $apiKey]],
                ['DELETE', '/workspaces', ['project' => $project->getKey()]],
                ['DELETE', '/chats', ['chat' => $chat]],
                ['DELETE', '/api-keys', ['apiKey' => $apiKey]],
                ['DELETE', '/workspaces', ['workspace' => $workspace]],
                ['GET', '/tools', ['tool' => $stringTool->name]],
            ] as [$method, $uri, $parameters]) {
                $called = false;
                $request = Request::create('/api/v1'.$uri, $method);
                $route = new Route([$method], '/api/v1'.$uri, []);
                $route->bind($request);

                foreach ($parameters as $parameter => $value) {
                    $route->setParameter($parameter, $value);
                }

                $request->setRouteResolver(static fn (): Route => $route);

                app(GuardProjectContent::class)->handle(
                    $request,
                    function () use (&$called): Response {
                        $called = true;

                        return new Response('ok', 200);
                    },
                );

                expect($called)->toBeTrue();
            }
        } finally {
            DB::table('chat_contexts')->where('chat_id', $chat->getKey())->delete();
            DB::table('chats')->where('id', $chat->getKey())->delete();
            DB::table('api_keys')->where('id', $apiKey->getKey())->delete();
            DB::table('project_tools')->where('id', $stringTool->getKey())->delete();
            DB::table('teams')->where('id', $team->getKey())->delete();
            DB::table('agent_definitions')->where('project_id', $project->getKey())->delete();
            DB::table('workspaces')->where('id', $workspace->getKey())->delete();
            DB::table('projects')->where('id', $project->getKey())->delete();
            DB::table('company_memberships')->where('company_id', $company->getKey())->delete();
            DB::table('companies')->where('id', $company->getKey())->delete();
            $connection->beginTransaction();
        }
    });
});
