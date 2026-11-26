<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\GetOperationWikiAction;
use App\Auth\ProjectKeyPrincipal;
use App\Enums\CompanyRole;
use App\Http\Resources\v1\Wiki\WikiOperationResource;
use App\Models\CompanyMembership;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\Request;
use Illuminate\Routing\Route;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config(['wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'wiki.service_token' => 'testing-service-token']);
    Storage::fake('wiki-test');
    Queue::fake();
    $this->creator = User::factory()->create();
    $tenant = WikiFixtures::tenant($this->creator);
    $this->company = $tenant['company'];
    $this->project = $tenant['project'];
    $this->workspace = $tenant['workspace'];
    $this->key = $tenant['key'];
    $this->token = $tenant['token'];
    $this->withToken($this->token);
    $this->base = '/api/v1/workspaces/'.$this->workspace->id;
});

it('returns latest operation costs while hiding destination and claim', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $this->getJson($this->base.'/wiki/operations/'.$operation->id)->assertSuccessful()->assertJsonPath('data.status', 'running')->assertJsonPath('data.usage_cost.scope_status', 'open')->assertJsonMissingPath('data.reported_problems')->assertJsonMissingPath('data.webhook_url')->assertJsonMissingPath('data.claim_token');
    $this->getJson($this->base.'/wiki/operations/missing')->assertNotFound();
});

it('returns exact matching report messages only at the top level for the owning workspace', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $reportedSource = WikiFixtures::source($this->workspace);
    $reportedFile = WikiFixtures::assign($operation, $reportedSource);
    $message = "The draft's opening section needs context for José's team.";
    $reportedFile->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => $message]);

    $internalSource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $internalSource)->update(['status' => 'failed', 'error_code' => 'provider_outcome_unknown', 'error_message' => 'private provider response']);
    $emptyReportSource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $emptyReportSource)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => '']);
    $otherPhaseSource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $otherPhaseSource)->update(['phase' => 'outbox', 'status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => 'wrong phase report']);
    $nonFailedSource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $nonFailedSource)->update(['status' => 'completed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => 'non-failed report']);
    $otherWorkspace = Workspace::factory()->create(['project_id' => $this->project->getKey()]);
    $otherOperation = WikiFixtures::operation($otherWorkspace);
    $otherOperationSource = WikiFixtures::source($otherWorkspace);
    WikiFixtures::assign($otherOperation, $otherOperationSource)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => 'another operation report']);
    $operation->update(['phase_results' => ['inbox' => ['snapshot_at' => now()->toISOString(), 'status' => 'running', 'files' => [['file_id' => $reportedSource->id, 'status' => 'failed', 'error_code' => 'managed_inbox_reported_problem']]]]]);

    $this->getJson($this->base.'/wiki/operations/'.$operation->id)
        ->assertSuccessful()
        ->assertJsonPath('data.reported_problems', [['file_id' => $reportedSource->id, 'message' => $message]])
        ->assertJsonMissingPath('data.error_message')
        ->assertJsonMissingPath('data.phases.inbox.reported_problems')
        ->assertJsonMissingPath('data.phases.inbox.files.0.message')
        ->assertJsonMissing(['message' => 'private provider response'])
        ->assertJsonMissing(['message' => 'another operation report'])
        ->assertJsonMissing(['message' => 'wrong phase report'])
        ->assertJsonMissing(['message' => 'non-failed report'])
        ->assertJsonMissingPath('data.claim_token')
        ->assertJsonMissingPath('data.webhook_url');
});

it('returns reports to any valid key of the project without changing operation origin', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $source = WikiFixtures::source($this->workspace);
    $message = 'The reported document needs a clearer introduction.';
    WikiFixtures::assign($operation, $source)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => $message]);
    [$secondKey, $secondToken] = WikiFixtures::secondKey($this->workspace);
    $originKeyId = $operation->api_key_id;

    $this->withToken($secondToken)
        ->getJson($this->base.'/wiki/operations/'.$operation->id)
        ->assertSuccessful()
        ->assertJsonPath('data.reported_problems', [['file_id' => $source->id, 'message' => $message]]);

    expect($secondKey->project_id)->toBe($this->project->getKey())
        ->and($secondKey->getKey())->not->toBe($originKeyId)
        ->and($operation->fresh()->api_key_id)->toBe($originKeyId);
});

it('returns reports to an authorized human session other than the key creator', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $source = WikiFixtures::source($this->workspace);
    $message = 'The report remains available to the project team.';
    WikiFixtures::assign($operation, $source)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => $message]);
    $human = User::factory()->create();
    ProjectMembership::factory()->create([
        'company_id' => $this->company->getKey(),
        'project_id' => $this->project->getKey(),
        'user_id' => $human->getKey(),
    ]);
    $originKeyId = $operation->api_key_id;

    expect($human->getKey())->not->toBe($this->creator->getKey());

    $this->withoutHeader('Authorization')
        ->actingAs($human, 'web')
        ->getJson($this->base.'/wiki/operations/'.$operation->id)
        ->assertSuccessful()
        ->assertJsonPath('data.reported_problems', [['file_id' => $source->id, 'message' => $message]]);

    expect($operation->fresh()->api_key_id)->toBe($originKeyId);
});

it('does not return an operation through another workspace or to an unauthorized project member', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $reportedSource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $reportedSource)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => 'private report']);
    $sameProjectWorkspace = Workspace::factory()->create(['project_id' => $this->project->getKey()]);
    $otherProjectWorkspace = WikiFixtures::tenant()['workspace'];

    $this->getJson('/api/v1/workspaces/'.$sameProjectWorkspace->id.'/wiki/operations/'.$operation->id)->assertNotFound();
    $this->getJson('/api/v1/workspaces/'.$otherProjectWorkspace->id.'/wiki/operations/'.$operation->id)->assertNotFound();

    $unassignedUser = User::factory()->create();
    CompanyMembership::factory()->create([
        'company_id' => $this->company->getKey(),
        'user_id' => $unassignedUser->getKey(),
        'role' => CompanyRole::User,
    ]);

    $this->withoutHeader('Authorization')
        ->actingAs($unassignedUser, 'web')
        ->getJson($this->base.'/wiki/operations/'.$operation->id)
        ->assertNotFound();
});

it('omits reported problems outside an authenticated matching GET workspace context', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $source = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $source)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => 'private report']);
    $otherProjectWorkspace = WikiFixtures::tenant()['workspace'];
    $sameProjectWorkspace = Workspace::factory()->create(['project_id' => $this->project->getKey()]);
    $human = User::factory()->create();
    $otherHuman = User::factory()->create();
    $projectId = (string) $this->project->getKey();
    $humanContext = ProjectContext::forJob($projectId, null, (string) $human->getKey());
    $otherHumanContext = ProjectContext::forJob($projectId, null, (string) $otherHuman->getKey());
    $keyPrincipal = new ProjectKeyPrincipal($projectId, (string) $this->key->getKey());
    $keyContext = ProjectContext::forJob($projectId, (string) $this->key->getKey(), null);
    $otherProjectContext = ProjectContext::forJob((string) $otherProjectWorkspace->project_id, null, (string) $human->getKey());
    $wrongKeyPrincipal = new ProjectKeyPrincipal($projectId, 'key_unmatched');

    $render = static function (string $method, mixed $workspace, mixed $principal, ProjectContext $context, bool $hasRoute = true) use ($operation): array {
        $request = Request::create('/api/v1/workspaces/'.$operation->workspace_id.'/wiki/operations/'.$operation->id, $method);

        if ($hasRoute) {
            $route = new Route(['GET', 'POST'], '/api/v1/workspaces/{workspace}/wiki/operations/{operation_id}', ['uses' => static fn (): null => null]);
            $route->bind($request);
            $route->setParameter('workspace', $workspace);
            $request->setRouteResolver(static fn (): Route => $route);
        }

        $request->setUserResolver(static fn () => $principal);
        app()->instance(ProjectContext::class, $context);

        return (new WikiOperationResource($operation))->toArray($request);
    };

    expect($render('GET', $this->workspace, $keyPrincipal, $keyContext)['reported_problems'])
        ->toBe([['file_id' => $source->id, 'message' => 'private report']]);

    foreach ([
        ['POST', $this->workspace, $human, $humanContext, true],
        ['GET', $this->workspace, $human, $otherHumanContext, true],
        ['GET', $this->workspace, null, $keyContext, true],
        ['GET', null, $human, $humanContext, true],
        ['GET', $otherProjectWorkspace, $human, $humanContext, true],
        ['GET', $sameProjectWorkspace, $human, $humanContext, true],
        ['GET', $this->workspace, $human, new ProjectContext, true],
        ['GET', $this->workspace, $human, $otherProjectContext, true],
        ['GET', $this->workspace, $wrongKeyPrincipal, $keyContext, true],
        ['GET', $this->workspace, $human, $humanContext, false],
    ] as [$method, $workspace, $principal, $context, $hasRoute]) {
        expect($render($method, $workspace, $principal, $context, $hasRoute))->not->toHaveKey('reported_problems');
    }
});

it('runs scoped operation lookup without an HTTP request', function (): void {
    auth()->logout();
    $operation = WikiFixtures::operation($this->workspace);

    expect(GetOperationWikiAction::run(collect(), $this->workspace, $operation->id)->is($operation))->toBeTrue()
        ->and(fn () => GetOperationWikiAction::run(collect(), Workspace::factory()->create(), $operation->id))->toThrow(ModelNotFoundException::class);
});
