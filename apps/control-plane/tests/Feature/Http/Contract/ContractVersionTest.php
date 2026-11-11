<?php

declare(strict_types=1);

use App\Http\Middleware\NegotiateContractVersion;
use App\Models\AiUsageScope;
use App\Models\Completion;
use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use App\Support\ContractVersion;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Route;

function completionEndpoint(Completion $completion): string
{
    return '/api/v1/workspaces/'.$completion->workspace_id.'/chats/'.$completion->chat_id.'/completions';
}

it('rejects unsupported selectors without running downstream code', function (array|string $values): void {
    $request = Request::create('/');
    $request->headers->set(ContractVersion::HEADER, (array) $values);
    $called = false;
    try {
        (new NegotiateContractVersion)->handle($request, function () use (&$called) {
            $called = true;

            return response()->json([]);
        });
        $this->fail('Expected unsupported contract rejection');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('unsupported_contract_version')->and($error->status)->toBe(400)->and($called)->toBeFalse();
    }
})->with([[''], ['1'], ['4'], ['03'], [' 3'], ['3 '], ['3,3'], ['2,3'], [['3', '3']], [['2', '3']]]);

it('acknowledges negotiated successes and preserves other vary fields', function (string $version): void {
    $request = Request::create('/');
    $request->headers->set(ContractVersion::HEADER, $version);
    $response = (new NegotiateContractVersion)->handle($request, fn () => response()->json([])->header('Vary', 'Accept'));
    expect($response->headers->get(ContractVersion::HEADER))->toBe($version)->and($response->getVary())->toBe(['Accept', ContractVersion::HEADER]);
})->with(['2', '3']);

it('does not claim successful negotiation on a downstream error', function (): void {
    $request = Request::create('/');
    $request->headers->set(ContractVersion::HEADER, '3');
    $response = (new NegotiateContractVersion)->handle($request, fn () => response()->json([], 409));
    expect($response->headers->has(ContractVersion::HEADER))->toBeFalse();
});

it('rejects every public wiki route for absent or legacy selectors before side effects', function (?string $version): void {
    $user = User::factory()->create();
    $project = $this->projectFor($user);
    $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
    $this->actingAs($user)->withHeader('X-Envai-Project-Id', $project->getKey());
    if ($version !== null) {
        $this->withHeader(ContractVersion::HEADER, $version);
    }
    Queue::fake();
    $prefix = '/api/v1/workspaces/'.$workspace->id;
    foreach ([['POST', '/files/sources'], ['GET', '/files/sources/absent'], ['GET', '/files/sources/absent/download'], ['POST', '/wiki/outbox/files'], ['POST', '/wiki/inbox/runs'], ['POST', '/wiki/outbox/runs'], ['POST', '/wiki/syncs'], ['GET', '/wiki/operations/absent'], ['GET', '/wiki/categories'], ['GET', '/wiki/categories/absent/index']] as [$method, $suffix]) {
        $this->json($method, $prefix.$suffix)->assertStatus(426)->assertHeader('X-Envai-Required-Contract-Version', '3')->assertJsonPath('error.code', 'contract_upgrade_required');
    }
    expect(DB::table('wiki_sources')->count())->toBe(0)->and(DB::table('wiki_operations')->count())->toBe(0)->and(DB::table('ai_invocations')->count())->toBe(0);
    Queue::assertNothingPushed();
})->with([null, '2']);

it('keeps internal signatures provider callbacks and public jwks outside sdk negotiation', function (): void {
    $routes = collect(Route::getRoutes()->getRoutes());
    foreach (['api/v1/internal/wiki/dispatch', 'api/v1/wiki/providers/elevenlabs/callback', '.well-known/wiki-webhook-jwks.json'] as $uri) {
        $route = $routes->first(fn ($route) => $route->uri() === $uri);
        expect($route)->not->toBeNull()->and(collect($route->gatherMiddleware())->contains(fn ($middleware) => str_starts_with($middleware, 'contract')))->toBeFalse();
    }
});

it('preserves truthful numeric legacy completion fields without new projections', function (?string $version): void {
    $completion = Completion::factory()->create(['cost_usd' => 0.25]);
    $this->withToken(projectToken(Project::query()->findOrFail($completion->project_id)));
    if ($version !== null) {
        $this->withHeader(ContractVersion::HEADER, $version);
    }
    $this->getJson(completionEndpoint($completion).'/'.$completion->id)->assertOk()->assertHeader(ContractVersion::HEADER, '2')->assertJsonPath('data.cost_usd', 0.25)->assertJsonMissingPath('data.usage_cost')->assertJsonMissingPath('data.billing')->assertJsonMissingPath('data.terminal_snapshot');
})->with([null, '2']);

it('rejects unknown costs for legacy without coercing null to zero', function (): void {
    $completion = Completion::factory()->create(['cost_usd' => null]);
    $this->withToken(projectToken(Project::query()->findOrFail($completion->project_id)));
    $this->getJson(completionEndpoint($completion).'/'.$completion->id)->assertStatus(426)->assertJsonPath('error.code', 'contract_upgrade_required')->assertJsonMissingPath('data');
    $this->withHeader(ContractVersion::HEADER, '3')->getJson(completionEndpoint($completion).'/'.$completion->id)->assertOk()->assertHeader(ContractVersion::HEADER, '3')->assertJsonPath('data.cost_usd', null);
});

it('validates the whole selected legacy page atomically and preserves pagination', function (): void {
    $first = Completion::factory()->create(['cost_usd' => 0.5, 'started_at' => now()]);
    $second = Completion::factory()->create(['workspace_id' => $first->workspace_id, 'project_id' => $first->project_id, 'chat_id' => $first->chat_id, 'api_key_id' => $first->api_key_id, 'team_id' => $first->team_id, 'cost_usd' => null, 'started_at' => now()->subMinute()]);
    $this->withToken(projectToken(Project::query()->findOrFail($first->project_id)));
    $this->getJson(completionEndpoint($first).'?per_page=2')->assertStatus(426)->assertJsonMissingPath('data');
    $this->getJson(completionEndpoint($first).'?per_page=1&page=1')->assertOk()->assertJsonCount(1, 'data')->assertJsonPath('meta.total', 2)->assertJsonPath('data.0.id', $first->id);
    $this->getJson(completionEndpoint($first).'?per_page=1&page=2')->assertStatus(426)->assertJsonMissingPath('data');
    $this->withHeader(ContractVersion::HEADER, '3')->getJson(completionEndpoint($first).'?per_page=2')->assertOk()->assertHeader(ContractVersion::HEADER, '3')->assertJsonCount(2, 'data')->assertJsonPath('data.1.id', $second->id)->assertJsonPath('data.1.cost_usd', null);
});

it('distinguishes a closed empty usage scope from an open unknown scope', function (): void {
    $completion = Completion::factory()->create(['cost_usd' => null]);
    AiUsageScope::query()->create(['project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'actor_user_id' => null, 'workspace_id' => $completion->workspace_id, 'chat_id' => $completion->chat_id, 'origin_type' => 'turn', 'origin_id' => $completion->id]);
    $this->withToken(projectToken(Project::query()->findOrFail($completion->project_id)));
    $this->getJson(completionEndpoint($completion).'/'.$completion->id)->assertStatus(426);
    app(UsageRecorder::class)->closeScope('turn', $completion->id);
    $this->getJson(completionEndpoint($completion).'/'.$completion->id)->assertOk()->assertJsonPath('data.cost_usd', 0);
});

it('rejects nested nullable cost even when the outer legacy subtotal is numeric', function (): void {
    $completion = Completion::factory()->create(['cost_usd' => 0.25, 'usage' => ['agent' => ['cost_usd' => null]]]);
    $this->withToken(projectToken(Project::query()->findOrFail($completion->project_id)))->getJson(completionEndpoint($completion).'/'.$completion->id)->assertStatus(426)->assertJsonMissingPath('data');
});

it('does not expose a priced subtotal or foreign currency as a legacy total', function (string $state, string $currency): void {
    $completion = Completion::factory()->create(['cost_usd' => 9.5]);
    AiUsageScope::query()->create(['project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'actor_user_id' => null, 'workspace_id' => $completion->workspace_id, 'chat_id' => $completion->chat_id, 'origin_type' => 'turn', 'origin_id' => $completion->id]);
    $recorder = app(UsageRecorder::class);
    $invocation = $recorder->prepare(['logical_request_id' => 'contract-cost', 'project_id' => $completion->project_id, 'api_key_id' => $completion->api_key_id, 'actor_user_id' => null, 'workspace_id' => $completion->workspace_id, 'origin_type' => 'turn', 'origin_id' => $completion->id, 'chat_id' => $completion->chat_id, 'purpose' => 'orchestrator', 'provider' => 'openrouter', 'provider_account' => 'default', 'requested_model' => 'model']);
    $recorder->mark($invocation->id, 'completed');
    $recorder->observe($invocation->id, 'reported', ['provenance' => 'provider_reported', 'currency' => $currency, 'amount' => '1.25']);
    if ($state === 'closed') {
        $recorder->closeScope('turn', $completion->id);
    }
    $this->withToken(projectToken(Project::query()->findOrFail($completion->project_id)));
    $this->getJson(completionEndpoint($completion).'/'.$completion->id)->assertStatus(426)->assertJsonMissingPath('data');
    $this->withHeader(ContractVersion::HEADER, '3')->getJson(completionEndpoint($completion).'/'.$completion->id)->assertOk()->assertJsonPath('data.cost_usd', null)->assertJsonPath('data.usage_cost.priced_subtotals.0.currency', $currency)->assertJsonPath('data.usage_cost.priced_subtotals.0.amount', '1.250000000000');
})->with([['open', 'USD'], ['closed', 'EUR']]);

it('rejects invalid numeric cost values recursively', function (mixed $cost): void {
    expect(fn () => ContractVersion::assertNumericCosts(['nested' => ['cost_usd' => $cost]]))->toThrow(WikiException::class);
})->with(['numeric string' => '0', 'negative' => -1, 'boolean' => false, 'nonfinite' => INF, 'nan' => NAN]);
