<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\CompanyMembership;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Delete ProjectMember endpoint', function (): void {
    it('removes only the assignment and keeps the company membership and account', function (): void {
        $company = $this->createCompany('Assignments');
        $admin = $this->companyAdmin($company);
        $target = $this->companyUser($company);
        $project = $this->createProject($company);
        $assignment = $this->assignProject($project, $target);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertNoContent();

        expect(ProjectMembership::query()->whereKey($assignment->getKey())->exists())->toBeFalse()
            ->and(CompanyMembership::query()
                ->where('company_id', $company->getKey())
                ->where('user_id', $target->getKey())
                ->exists())->toBeTrue()
            ->and(User::query()->whereKey($target->getKey())->exists())->toBeTrue();

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_PROJECT_MEMBER_REMOVED)->sole();

        expect($event->target_id)->toBe($assignment->getKey())
            ->and($event->project_id)->toBe($project->getKey());
    });

    it('returns 404 when the assignment does not exist', function (): void {
        $company = $this->createCompany('Missing');
        $admin = $this->companyAdmin($company);
        $target = $this->companyUser($company);
        $project = $this->createProject($company);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertNotFound();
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
            ->deleteJson('/api/v1/projects/'.$assigned->getKey().'/members/'.$target->getKey())
            ->assertForbidden();

        $this->actingAs($user)
            ->deleteJson('/api/v1/projects/'.$unassigned->getKey().'/members/'.$target->getKey())
            ->assertNotFound();

        $this->actingAs($user)
            ->deleteJson('/api/v1/projects/'.$foreign->getKey().'/members/'.$target->getKey())
            ->assertNotFound();
    });

    it('lets a global super admin remove an assignment', function (): void {
        $company = $this->createCompany('Global');
        $target = $this->companyUser($company);
        $project = $this->createProject($company);
        $assignment = $this->assignProject($project, $target);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->deleteJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertNoContent();

        expect(ProjectMembership::query()->whereKey($assignment->getKey())->exists())->toBeFalse();
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = $this->companyAdmin($company);
        $unverified->forceFill(['email_verified_at' => null])->save();
        $target = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $target);

        $this->deleteJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertUnauthorized();
        $this->actingAs($unverified)
            ->deleteJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->deleteJson('/api/v1/projects/'.$project->getKey().'/members/'.$target->getKey())
            ->assertUnauthorized();
    });
});
