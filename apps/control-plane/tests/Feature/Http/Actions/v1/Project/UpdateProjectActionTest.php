<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Update Project endpoint', function (): void {
    it('updates the name and description without changing the parent company', function (): void {
        $company = $this->createCompany('Projects');
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company, 'Old', 'Old description');

        $this->actingAs($admin)
            ->putJson('/api/v1/projects/'.$project->getKey(), [
                'name' => 'New',
                'description' => null,
            ])
            ->assertOk()
            ->assertJsonPath('data.name', 'New')
            ->assertJsonPath('data.description', null)
            ->assertJsonPath('data.company_id', $company->getKey());

        expect($project->fresh()->company_id)->toBe($company->getKey());

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_PROJECT_UPDATED)->sole();

        expect($event->target_id)->toBe($project->getKey())
            ->and($event->project_id)->toBe($project->getKey());
    });

    it('forbids an assigned company user and hides unassigned or foreign projects', function (): void {
        $company = $this->createCompany('Scoped');
        $user = $this->companyUser($company);
        $assigned = $this->createProject($company, 'Assigned');
        $unassigned = $this->createProject($company, 'Unassigned');
        $this->assignProject($assigned, $user);
        $foreign = $this->createProject($this->createCompany('Foreign'));

        $this->actingAs($user)
            ->putJson('/api/v1/projects/'.$assigned->getKey(), ['name' => 'Denied'])
            ->assertForbidden();

        $this->actingAs($user)
            ->putJson('/api/v1/projects/'.$unassigned->getKey(), ['name' => 'Hidden'])
            ->assertNotFound();

        $this->actingAs($user)
            ->putJson('/api/v1/projects/'.$foreign->getKey(), ['name' => 'Hidden'])
            ->assertNotFound();

        expect($assigned->fresh()->name)->toBe('Assigned');
    });

    it('lets a global super admin update any project', function (): void {
        $project = $this->createProject($this->createCompany('Global'), 'Before');

        $this->actingAs(User::factory()->superAdmin()->create())
            ->putJson('/api/v1/projects/'.$project->getKey(), ['name' => 'After'])
            ->assertOk()
            ->assertJsonPath('data.name', 'After');
    });

    it('validates the payload and rejects parent and audit fields', function (array $payload): void {
        $company = $this->createCompany('Validation');
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company, 'Stable');

        $this->actingAs($admin)
            ->putJson('/api/v1/projects/'.$project->getKey(), $payload)
            ->assertStatus(422);
    })->with([
        'missing name' => [['name' => '']],
        'client company' => [['name' => 'Valid', 'company_id' => 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'client id' => [['name' => 'Valid', 'id' => 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'client creator' => [['name' => 'Valid', 'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
    ]);

    it('returns 404 for a deleted project', function (): void {
        $company = $this->createCompany('Deleted');
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company, 'Deleted');
        $project->delete();

        $this->actingAs($admin)
            ->putJson('/api/v1/projects/'.$project->getKey(), ['name' => 'Restore'])
            ->assertNotFound();
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = $this->companyAdmin($company);
        $unverified->forceFill(['email_verified_at' => null])->save();
        $project = $this->createProject($company, 'Protected');

        $this->putJson('/api/v1/projects/'.$project->getKey(), ['name' => 'Anon'])->assertUnauthorized();
        $this->actingAs($unverified)
            ->putJson('/api/v1/projects/'.$project->getKey(), ['name' => 'Unverified'])
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->putJson('/api/v1/projects/'.$project->getKey(), ['name' => 'Bearer'])
            ->assertUnauthorized();
    });
});
