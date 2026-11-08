<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\Project;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Store Project endpoint', function (): void {
    it('creates a project with a required name, optional description, and audit', function (): void {
        $company = $this->createCompany('Projects');
        $admin = $this->companyAdmin($company);

        $response = $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', [
                'name' => 'New Project',
                'description' => 'A description',
            ]);

        $response->assertCreated()
            ->assertJsonPath('data.name', 'New Project')
            ->assertJsonPath('data.description', 'A description')
            ->assertJsonPath('data.company_id', $company->getKey());

        $project = Project::query()->where('name', 'New Project')->sole();

        expect($project->company_id)->toBe($company->getKey());

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_PROJECT_CREATED)->sole();

        expect($event->target_id)->toBe($project->getKey())
            ->and($event->company_id)->toBe($company->getKey())
            ->and($event->project_id)->toBe($project->getKey());
    });

    it('accepts a null description and does not require unique names', function (): void {
        $company = $this->createCompany('Duplicates');
        $admin = $this->companyAdmin($company);

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', ['name' => 'Same'])
            ->assertCreated()
            ->assertJsonPath('data.description', null);
        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', ['name' => 'Same', 'description' => null])
            ->assertCreated();

        expect(Project::query()->where('name', 'Same')->count())->toBe(2);
    });

    it('validates the payload and rejects parent and audit fields', function (array $payload): void {
        $company = $this->createCompany('Validation');
        $admin = $this->companyAdmin($company);

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', $payload)
            ->assertStatus(422);

        expect(Project::query()->count())->toBe(0);
    })->with([
        'missing name' => [['name' => '']],
        'non-string name' => [['name' => 123]],
        'client company' => [['name' => 'Valid', 'company_id' => 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'client creator' => [['name' => 'Valid', 'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'client super admin' => [['name' => 'Valid', 'is_super_admin' => true]],
    ]);

    it('forbids a company user and hides outsiders', function (): void {
        $company = $this->createCompany('Scoped');
        $user = $this->companyUser($company);
        $outsider = User::factory()->create();

        $this->actingAs($user)
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', ['name' => 'Denied'])
            ->assertForbidden();

        $this->actingAs($outsider)
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', ['name' => 'Hidden'])
            ->assertNotFound();

        expect(Project::query()->count())->toBe(0);
    });

    it('lets a global super admin create a project in any company', function (): void {
        $company = $this->createCompany('Global');

        $this->actingAs(User::factory()->superAdmin()->create())
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', ['name' => 'Global Project'])
            ->assertCreated();
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = $this->companyAdmin($company);
        $unverified->forceFill(['email_verified_at' => null])->save();

        $this->postJson('/api/v1/companies/'.$company->getKey().'/projects', ['name' => 'Anon'])
            ->assertUnauthorized();
        $this->actingAs($unverified)
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', ['name' => 'Unverified'])
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->postJson('/api/v1/companies/'.$company->getKey().'/projects', ['name' => 'Bearer'])
            ->assertUnauthorized();
    });
});
