<?php

declare(strict_types=1);

use App\Http\Requests\v1\Project\LogsProjectRequest;
use App\Http\Requests\v1\Project\UsageProjectRequest;
use App\Models\Project;
use App\Services\Tenancy\ProjectContext;

function routeWithProject(?Project $project): object
{
    return new class($project)
    {
        public function __construct(private readonly ?Project $project) {}

        public function parameter(string $name): ?Project
        {
            return $this->project;
        }
    };
}

it('denies usage without a bound project', function (): void {
    $request = UsageProjectRequest::create('/api/v1/projects/missing/usage', 'GET');
    $request->setRouteResolver(fn (): object => routeWithProject(null));

    expect($request->authorize())->toBeFalse();
});

it('denies logs without a bound project', function (): void {
    $request = LogsProjectRequest::create('/api/v1/projects/missing/logs', 'GET');
    $request->setRouteResolver(fn (): object => routeWithProject(null));

    expect($request->authorize())->toBeFalse();
});

it('denies usage before the project context is resolved', function (): void {
    $project = Project::factory()->create();
    $request = UsageProjectRequest::create('/api/v1/projects/'.$project->getKey().'/usage', 'GET');
    $request->setRouteResolver(fn (): object => routeWithProject($project));

    expect(app(ProjectContext::class)->isResolved())->toBeFalse()
        ->and($request->authorize())->toBeFalse();
});

it('denies logs before the project context is resolved', function (): void {
    $project = Project::factory()->create();
    $request = LogsProjectRequest::create('/api/v1/projects/'.$project->getKey().'/logs', 'GET');
    $request->setRouteResolver(fn (): object => routeWithProject($project));

    expect(app(ProjectContext::class)->isResolved())->toBeFalse()
        ->and($request->authorize())->toBeFalse();
});

it('denies analytics before project authorization is resolved', function (): void {
    $project = Project::factory()->create();
    $request = LogsProjectRequest::create('/api/v1/projects/'.$project->getKey().'/logs?view=analytics', 'GET');
    $request->setRouteResolver(fn (): object => routeWithProject($project));

    expect($request->authorize())->toBeFalse();
});
