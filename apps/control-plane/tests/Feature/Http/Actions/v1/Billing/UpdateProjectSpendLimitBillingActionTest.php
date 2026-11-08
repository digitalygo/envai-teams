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

it('sets a project amount and explicit zero without clearing it implicitly', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);

    $this->actingAs($admin)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => '50.00',
            'reset' => null,
        ])
        ->assertOk()
        ->assertJsonPath('data.amount', '50.000000000000')
        ->assertJsonPath('data.period.remaining', '50.000000000000')
        ->assertJsonPath('data.can_manage', true);

    $this->actingAs($admin)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => '0',
            'reset' => null,
        ])
        ->assertOk()
        ->assertJsonPath('data.amount', '0.000000000000')
        ->assertJsonPath('data.period.remaining', '0.000000000000');

    $this->actingAs($admin)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => null,
            'reset' => null,
        ])
        ->assertOk()
        ->assertJsonPath('data.amount', null)
        ->assertJsonPath('data.period', null);
});

it('accepts a calendar reset and rejects a future anchor', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);

    $this->actingAs($admin)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => '25.00',
            'reset' => [
                'unit' => 'day',
                'every' => 1,
                'anchor_at' => now()->subDay()->toIso8601String(),
                'timezone' => 'UTC',
            ],
        ])
        ->assertOk()
        ->assertJsonPath('data.reset.unit', 'day')
        ->assertJsonPath('data.reset.every', 1)
        ->assertJsonPath('data.reset.timezone', 'UTC');

    $this->actingAs($admin)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => '25.00',
            'reset' => [
                'unit' => 'day',
                'every' => 1,
                'anchor_at' => now()->addDay()->toIso8601String(),
                'timezone' => 'UTC',
            ],
        ])
        ->assertStatus(422)
        ->assertJsonPath('error.code', 'billing_limit_invalid');
});

it('forbids an assigned user and a foreign admin from changing the project cap', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);
    $assigned = User::factory()->create();
    ProjectMembership::factory()->create([
        'company_id' => $company->getKey(),
        'project_id' => $project->getKey(),
        'user_id' => $assigned->getKey(),
    ]);
    $foreignAdmin = $this->billingAdmin($this->billingCompany());

    $this->actingAs($assigned)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => '100.00',
            'reset' => null,
        ])
        ->assertForbidden()
        ->assertJsonPath('error.code', 'billing_limit_forbidden');

    $this->actingAs($foreignAdmin)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => '100.00',
            'reset' => null,
        ])
        ->assertNotFound();
});

it('validates the amount and rejects a disabled feature', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);

    $this->actingAs($admin)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => '-1',
            'reset' => null,
        ])
        ->assertStatus(422)
        ->assertJsonPath('error.code', 'billing_limit_invalid');

    config()->set('billing.enabled', false);

    $this->actingAs($admin)
        ->putJson('/api/v1/projects/'.$project->getKey().'/spend-limit', [
            'amount' => '10.00',
            'reset' => null,
        ])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_disabled');
});
