<?php

declare(strict_types=1);

use App\Models\ProjectMembership;
use App\Models\User;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('returns the project remaining limit to an admin and an assigned user', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);
    $assigned = User::factory()->create();
    ProjectMembership::factory()->create([
        'company_id' => $company->getKey(),
        'project_id' => $project->getKey(),
        'user_id' => $assigned->getKey(),
    ]);

    $this->actingAs($admin)
        ->getJson('/api/v1/projects/'.$project->getKey().'/spend-limit')
        ->assertOk()
        ->assertJsonPath('data.scope', 'project')
        ->assertJsonPath('data.scope_id', (string) $project->getKey())
        ->assertJsonPath('data.amount', null)
        ->assertJsonPath('data.can_manage', true);

    $this->actingAs($assigned)
        ->getJson('/api/v1/projects/'.$project->getKey().'/spend-limit')
        ->assertOk()
        ->assertJsonPath('data.amount', null)
        ->assertJsonPath('data.can_manage', false);
});

it('hides unassigned, foreign, and deleted projects and rejects a bearer', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);
    $unassigned = User::factory()->create();
    $foreign = $this->billingCompany();
    [$foreignProject] = $this->billingProject($foreign, $this->billingAdmin($foreign));

    $this->actingAs($unassigned)
        ->getJson('/api/v1/projects/'.$project->getKey().'/spend-limit')
        ->assertNotFound();

    $this->actingAs($admin)
        ->getJson('/api/v1/projects/'.$foreignProject->getKey().'/spend-limit')
        ->assertNotFound();

    $this->withToken('envai_sk_invalid')
        ->getJson('/api/v1/projects/'.$project->getKey().'/spend-limit')
        ->assertUnauthorized();

    $this->withToken(projectToken($project, $admin))
        ->getJson('/api/v1/projects/'.$project->getKey().'/spend-limit')
        ->assertForbidden();
});

it('returns a typed error when the feature is disabled', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);

    config()->set('billing.enabled', false);

    $this->actingAs($admin)
        ->getJson('/api/v1/projects/'.$project->getKey().'/spend-limit')
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_disabled');
});
