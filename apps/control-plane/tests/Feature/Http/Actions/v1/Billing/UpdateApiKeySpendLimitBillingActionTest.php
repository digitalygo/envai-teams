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

it('sets a key cap with the parent project header', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);

    $this->actingAs($admin)
        ->putJson('/api/v1/api-keys/'.$apiKey->getKey().'/spend-limit', [
            'amount' => '15.00',
            'reset' => null,
        ], ['X-Envai-Project-Id' => (string) $project->getKey()])
        ->assertOk()
        ->assertJsonPath('data.scope', 'api_key')
        ->assertJsonPath('data.amount', '15.000000000000')
        ->assertJsonPath('data.period.remaining', '15.000000000000')
        ->assertJsonPath('data.can_manage', true);
});

it('requires the parent header and rejects a mismatch', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    [$otherProject] = $this->billingProject($company, $admin);
    $uri = '/api/v1/api-keys/'.$apiKey->getKey().'/spend-limit';

    $this->actingAs($admin)
        ->putJson($uri, ['amount' => '15.00', 'reset' => null])
        ->assertStatus(422)
        ->assertJsonPath('error.code', 'billing_project_header_required');

    $this->actingAs($admin)
        ->putJson($uri, ['amount' => '15.00', 'reset' => null], [
            'X-Envai-Project-Id' => (string) $otherProject->getKey(),
        ])
        ->assertNotFound();
});

it('forbids an assigned user and validates the amount', function (): void {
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

    $this->actingAs($assigned)
        ->putJson($uri, ['amount' => '15.00', 'reset' => null], $header)
        ->assertForbidden()
        ->assertJsonPath('error.code', 'billing_limit_forbidden');

    $this->actingAs($admin)
        ->putJson($uri, ['amount' => '-1', 'reset' => null], $header)
        ->assertStatus(422)
        ->assertJsonPath('error.code', 'billing_limit_invalid');
});

it('rejects a disabled feature', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    config()->set('billing.enabled', false);

    $this->actingAs($admin)
        ->putJson('/api/v1/api-keys/'.$apiKey->getKey().'/spend-limit', [
            'amount' => '15.00',
            'reset' => null,
        ], ['X-Envai-Project-Id' => (string) $project->getKey()])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_disabled');
});
