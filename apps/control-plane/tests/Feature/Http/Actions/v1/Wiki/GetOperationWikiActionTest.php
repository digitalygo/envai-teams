<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\GetOperationWikiAction;
use App\Http\Resources\v1\Wiki\WikiOperationResource;
use App\Models\User;
use App\Models\Workspace;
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
    $this->workspace = Workspace::factory()->create();
    $this->actingAs($this->workspace->owner);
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
    $otherWorkspace = Workspace::factory()->create(['user_id' => $this->workspace->user_id]);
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
        ->assertJsonMissingPath('data.claim_token')
        ->assertJsonMissingPath('data.webhook_url');
});

it('does not return an operation through another workspace or to a different owner', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $reportedSource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $reportedSource)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => 'private report']);
    $anotherOwnedWorkspace = Workspace::factory()->create(['user_id' => $this->workspace->user_id]);

    $this->getJson('/api/v1/workspaces/'.$anotherOwnedWorkspace->id.'/wiki/operations/'.$operation->id)->assertNotFound();

    $otherOwnerWorkspace = Workspace::factory()->create();
    $this->actingAs($otherOwnerWorkspace->owner);
    $this->getJson($this->base.'/wiki/operations/'.$operation->id)->assertForbidden();
});

it('omits reported problems for requests outside the owning GET workspace', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $source = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($operation, $source)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => 'private report']);
    $otherOwnerWorkspace = Workspace::factory()->create();
    $sameOwnerWorkspace = Workspace::factory()->create(['user_id' => $this->workspace->user_id]);

    $render = static function (string $method, mixed $workspace, ?User $user) use ($operation): array {
        $request = Request::create('/api/v1/workspaces/'.$operation->workspace_id.'/wiki/operations/'.$operation->id, $method);
        $route = new Route(['GET', 'POST'], '/api/v1/workspaces/{workspace}/wiki/operations/{operation_id}', ['uses' => static fn (): null => null]);
        $route->bind($request);
        $route->setParameter('workspace', $workspace);
        $request->setRouteResolver(static fn (): Route => $route);
        $request->setUserResolver(static fn (): ?User => $user);

        return (new WikiOperationResource($operation))->toArray($request);
    };

    foreach ([
        ['POST', $this->workspace, $this->workspace->owner],
        ['GET', $this->workspace, $otherOwnerWorkspace->owner],
        ['GET', $this->workspace, null],
        ['GET', null, $this->workspace->owner],
        ['GET', $otherOwnerWorkspace, $this->workspace->owner],
        ['GET', $sameOwnerWorkspace, $this->workspace->owner],
    ] as [$method, $workspace, $user]) {
        expect($render($method, $workspace, $user))->not->toHaveKey('reported_problems');
    }
});

it('runs scoped operation lookup without an HTTP request', function (): void {
    auth()->logout();
    $operation = WikiFixtures::operation($this->workspace);

    expect(GetOperationWikiAction::run(collect(), $this->workspace, $operation->id)->is($operation))->toBeTrue()
        ->and(fn () => GetOperationWikiAction::run(collect(), Workspace::factory()->create(), $operation->id))->toThrow(ModelNotFoundException::class);
});
