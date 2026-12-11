<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Update ProjectMember endpoint', function (): void {
    it('assigns an accepted company member and is idempotent', function (): void {
        $company = $this->createCompany('Assignments');
        $admin = $this->companyAdmin($company);
        $target = $this->companyUser($company);
        $project = $this->createProject($company);

        $first = $this->actingAs($admin)
            ->putJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey());

        $first->assertOk()
            ->assertJsonPath('data.user_id', $target->getKey())
            ->assertJsonPath('data.project_id', $project->getKey())
            ->assertJsonPath('data.company_id', $company->getKey());

        $assignment = ProjectMembership::query()
            ->where('project_id', $project->getKey())
            ->where('user_id', $target->getKey())
            ->sole();

        $this->actingAs($admin)
            ->putJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertOk()
            ->assertJsonPath('data.id', $assignment->getKey());

        expect(ProjectMembership::query()
            ->where('project_id', $project->getKey())
            ->where('user_id', $target->getKey())
            ->count())->toBe(1);

        $events = AuditEvent::query()->where('action', AuditLogger::ACTION_PROJECT_MEMBER_ASSIGNED)->get();

        expect($events->pluck('metadata')->all())->toBe([
            ['already_assigned' => false],
            ['already_assigned' => true],
        ]);
    });

    it('requires an accepted company membership for the target', function (): void {
        $company = $this->createCompany('Membership');
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $outsider = User::factory()->create();

        $this->actingAs($admin)
            ->putJson('/api/v1/projects/'.$project->getKey().'/members/'.$outsider->getKey())
            ->assertNotFound();

        expect(ProjectMembership::query()->count())->toBe(0);
    });

    it('forbids an assigned company user and hides unassigned or foreign projects', function (): void {
        $company = $this->createCompany('Scoped');
        $user = $this->companyUser($company);
        $target = $this->companyUser($company);
        $assigned = $this->createProject($company, 'Assigned');
        $unassigned = $this->createProject($company, 'Unassigned');
        $this->assignProject($assigned, $user);
        $foreign = $this->createProject($this->createCompany('Foreign'));

        $this->actingAs($user)
            ->putJson('/api/v1/projects/'.$assigned->getKey().'/members/'.$target->getKey())
            ->assertForbidden();

        $this->actingAs($user)
            ->putJson('/api/v1/projects/'.$unassigned->getKey().'/members/'.$target->getKey())
            ->assertNotFound();

        $this->actingAs($user)
            ->putJson('/api/v1/projects/'.$foreign->getKey().'/members/'.$target->getKey())
            ->assertNotFound();
    });

    it('lets a global super admin assign a company member', function (): void {
        $company = $this->createCompany('Global');
        $target = $this->companyUser($company);
        $project = $this->createProject($company);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->putJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertOk();
    });

    it('rejects client-owned assignment fields', function (): void {
        $company = $this->createCompany('Protected');
        $admin = $this->companyAdmin($company);
        $target = $this->companyUser($company);
        $project = $this->createProject($company);

        $this->actingAs($admin)
            ->putJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey(), [
                'company_id' => $company->getKey(),
                'user_id' => $target->getKey(),
            ])
            ->assertStatus(422);
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = $this->companyAdmin($company);
        $unverified->forceFill(['email_verified_at' => null])->save();
        $target = $this->companyUser($company);
        $project = $this->createProject($company);

        $this->putJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertUnauthorized();
        $this->actingAs($unverified)
            ->putJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->putJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertUnauthorized();
    });
});
