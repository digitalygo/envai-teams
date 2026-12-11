<?php

declare(strict_types=1);

use App\Actions\v1\Billing\GetApiKeySpendLimitBillingAction;
use App\Http\Requests\v1\Billing\GetApiKeySpendLimitBillingRequest;
use App\Models\ApiKey;
use App\Models\ProjectMembership;
use App\Models\User;
use Illuminate\Routing\Route;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('returns the key limit only with the parent project header', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    $assigned = User::factory()->create();
    ProjectMembership::factory()->create([
        'company_id' => $company->getKey(),
        'project_id' => $project->getKey(),
        'user_id' => $assigned->getKey(),
    ]);
    $uri = '/api/v1/api-keys/'.$apiKey->getKey().'/spend-limit';
    $header = ['X-Envai-Project-Id' => (string) $project->getKey()];

    $this->actingAs($admin)
        ->getJson($uri, $header)
        ->assertOk()
        ->assertJsonPath('data.scope', 'api_key')
        ->assertJsonPath('data.scope_id', (string) $apiKey->getKey())
        ->assertJsonPath('data.project_id', (string) $project->getKey())
        ->assertJsonPath('data.can_manage', true);

    $this->actingAs($assigned)
        ->getJson($uri, $header)
        ->assertOk()
        ->assertJsonPath('data.can_manage', false);

    $this->actingAs($admin)
        ->getJson($uri)
        ->assertStatus(422)
        ->assertJsonPath('error.code', 'billing_project_header_required');
});

it('rejects a parent mismatch and hides a foreign key', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    [$otherProject] = $this->billingProject($company, $admin);
    $foreignCompany = $this->billingCompany();
    [$foreignProject, $foreignKey] = $this->billingProject($foreignCompany, $this->billingAdmin($foreignCompany));
    $uri = '/api/v1/api-keys/'.$apiKey->getKey().'/spend-limit';

    $this->actingAs($admin)
        ->getJson($uri, ['X-Envai-Project-Id' => (string) $otherProject->getKey()])
        ->assertNotFound();

    $this->actingAs($admin)
        ->getJson('/api/v1/api-keys/'.$foreignKey->getKey().'/spend-limit', [
            'X-Envai-Project-Id' => (string) $project->getKey(),
        ])
        ->assertNotFound();

    $this->actingAs($admin)
        ->getJson($uri, ['X-Envai-Project-Id' => (string) $foreignProject->getKey()])
        ->assertNotFound();
});

it('rejects a bearer and a disabled feature', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    $uri = '/api/v1/api-keys/'.$apiKey->getKey().'/spend-limit';
    $header = ['X-Envai-Project-Id' => (string) $project->getKey()];

    $this->withToken('envai_sk_invalid')
        ->getJson($uri, $header)
        ->assertUnauthorized();

    $this->flushHeaders();

    config()->set('billing.enabled', false);

    $this->actingAs($admin)
        ->getJson($uri, $header)
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_disabled');
});

it('rejects a mismatched parent header when the action receives a bound key', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    [$otherProject] = $this->billingProject($company, $admin);

    $request = apiKeySpendLimitRequestFor($apiKey, $admin, (string) $otherProject->getKey(), true);
    $response = app(GetApiKeySpendLimitBillingAction::class)->asController($request);

    expect($response->getStatusCode())->toBe(404)
        ->and($response->getData(true)['error']['code'])->toBe('billing_project_mismatch');
});

it('resolves a key identifier directly and requires the parent header', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);

    $request = apiKeySpendLimitRequestFor($apiKey, $admin, null);
    $response = app(GetApiKeySpendLimitBillingAction::class)->asController($request);

    expect($response->getStatusCode())->toBe(422)
        ->and($response->getData(true)['error']['code'])->toBe('billing_project_header_required');
});

it('resolves a key identifier directly with the matching parent header', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);

    $request = apiKeySpendLimitRequestFor($apiKey, $admin, (string) $project->getKey());
    $response = app(GetApiKeySpendLimitBillingAction::class)->asController($request);
    $payload = $response->getData(true);

    expect($response->getStatusCode())->toBe(200)
        ->and($payload['data']['scope'])->toBe('api_key')
        ->and($payload['data']['scope_id'])->toBe((string) $apiKey->getKey())
        ->and($payload['data']['project_id'])->toBe((string) $project->getKey())
        ->and($payload['data']['can_manage'])->toBeTrue();
});

function apiKeySpendLimitRequestFor(ApiKey $apiKey, User $user, ?string $projectHeader, bool $bindModel = false): GetApiKeySpendLimitBillingRequest
{
    $request = GetApiKeySpendLimitBillingRequest::create('/api/v1/api-keys/'.$apiKey->getKey().'/spend-limit', 'GET');
    $request->setUserResolver(static fn (): User => $user);

    if ($projectHeader !== null) {
        $request->headers->set('X-Envai-Project-Id', $projectHeader);
    }

    $route = new Route('GET', '/api/v1/api-keys/{apiKey}/spend-limit', static fn () => null);
    $route->bind($request);
    $route->setParameter('apiKey', $bindModel ? $apiKey : (string) $apiKey->getKey());
    $request->setRouteResolver(static fn (): Route => $route);

    return $request;
}
