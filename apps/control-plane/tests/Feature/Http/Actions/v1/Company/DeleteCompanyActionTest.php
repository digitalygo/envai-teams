<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\Completion;
use App\Models\ContentCleanupIntent;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Delete Company endpoint', function (): void {
    it('cuts every project, revokes every key and preserves company accounting', function (): void {
        $company = $this->createCompany('Company to delete');
        $admin = $this->companyAdmin($company);
        $member = $this->companyUser($company);
        $project = $this->createProject($company);
        $second = $this->createProject($company);
        [$key, $token] = $this->projectKey($project);
        [$secondKey] = $this->projectKey($second);
        $this->assignProject($project, $member);
        [$workspace, , $chat] = $this->conversation($project);
        [$secondWorkspace] = $this->conversation($second);
        $completion = $this->seedCompletion($project, $workspace, $chat, $key);
        $invitation = CompanyInvitation::factory()->create(['company_id' => $company->getKey()]);
        new FakeFilesystemHttpFake(directories: [
            '/workspaces/'.$workspace->getKey(),
            '/workspaces/'.$secondWorkspace->getKey(),
        ]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $response = $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey());

        $response->assertOk()->assertJsonPath('data.resource_type', 'company');

        $intents = collect($response->json('data.cleanup'));
        $rollups = $intents->whereIn('kind', [ContentCleanupIntent::KIND_PROJECT, ContentCleanupIntent::KIND_COMPANY]);

        expect($intents->where('kind', ContentCleanupIntent::KIND_WORKSPACE)->pluck('status')->all())->toBe([ContentCleanupIntent::STATUS_COMPLETED, ContentCleanupIntent::STATUS_COMPLETED])
            ->and($rollups->where('kind', ContentCleanupIntent::KIND_COMPANY))->toHaveCount(1)
            ->and($rollups->where('kind', ContentCleanupIntent::KIND_PROJECT))->toHaveCount(2)
            ->and($rollups->where('status', ContentCleanupIntent::STATUS_PENDING)->whereNull('finished_at'))->toHaveCount(3)
            ->and(Company::query()->whereKey($company->getKey())->exists())->toBeFalse()
            ->and(Company::withTrashed()->findOrFail($company->getKey())->name)->toStartWith('deleted-')
            ->and(Project::query()->whereKey($project->getKey())->exists())->toBeFalse()
            ->and(Project::query()->whereKey($second->getKey())->exists())->toBeFalse()
            ->and(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeFalse()
            ->and(Chat::query()->whereKey($chat->getKey())->exists())->toBeFalse()
            ->and($key->fresh()->revoked_at)->not->toBeNull()
            ->and($secondKey->fresh()->revoked_at)->not->toBeNull()
            ->and(CompanyMembership::query()->where('company_id', $company->getKey())->exists())->toBeFalse()
            ->and(ProjectMembership::query()->where('project_id', $project->getKey())->exists())->toBeFalse()
            ->and(CompanyInvitation::query()->whereKey($invitation->getKey())->exists())->toBeFalse()
            ->and(User::query()->whereKey($member->getKey())->exists())->toBeTrue()
            ->and(Completion::query()->whereKey($completion->getKey())->exists())->toBeTrue();
    });

    it('rejects company deletion before tombstoning a protected cron graph', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        $cron = ChatCron::factory()->forChat($chat)->create(['prompt' => 'company-protected-prompt']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey())
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect(Company::query()->whereKey($company->getKey())->exists())->toBeTrue()
            ->and(Project::query()->whereKey($project->getKey())->exists())->toBeTrue()
            ->and(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeTrue()
            ->and($cron->fresh()->prompt)->toBe('company-protected-prompt')
            ->and(ContentCleanupIntent::query()->count())->toBe(0);
    });

    it('rejects company deletion for a terminal receipt with a running turn without a guard row', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'turn_id' => 'turn-company-delete-active-terminal',
            'dispatch_mode' => 'turn_started',
        ]);
        cronRunningTurn($workspace, $chat, $cron->api_key_id, $occurrence->turn_id);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey())
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect(Company::query()->whereKey($company->getKey())->exists())->toBeTrue()
            ->and(Project::query()->whereKey($project->getKey())->exists())->toBeTrue()
            ->and(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeTrue()
            ->and($chat->fresh()->deleted_at)->toBeNull()
            ->and(ContentCleanupIntent::query()->count())->toBe(0);
    });

    it('lets a global super admin delete a company without deleting other companies or users', function (): void {
        $company = $this->createCompany();
        $other = $this->createCompany();
        $otherAdmin = $this->companyAdmin($other);
        $global = User::factory()->superAdmin()->create();

        $this->actingAs($global)
            ->deleteJson('/api/v1/companies/'.$company->getKey())
            ->assertOk();

        expect(Company::query()->whereKey($company->getKey())->exists())->toBeFalse()
            ->and(Company::query()->whereKey($other->getKey())->exists())->toBeTrue()
            ->and(User::query()->whereKey($otherAdmin->getKey())->exists())->toBeTrue()
            ->and(CompanyMembership::query()->where('company_id', $other->getKey())->exists())->toBeTrue();
    });

    it('forbids a user role and hides the company from another company admin', function (): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $outsider = $this->companyAdmin($this->createCompany());

        $this->actingAs($user)
            ->deleteJson('/api/v1/companies/'.$company->getKey())
            ->assertForbidden();

        $this->actingAs($outsider)
            ->deleteJson('/api/v1/companies/'.$company->getKey())
            ->assertNotFound();

        expect(Company::query()->whereKey($company->getKey())->exists())->toBeTrue();
    });

    it('deletes a company whose sole admin is the actor even though another admin invariant exists elsewhere', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey())
            ->assertOk();

        expect(Company::query()->whereKey($company->getKey())->exists())->toBeFalse()
            ->and(CompanyMembership::query()->where('company_id', $company->getKey())->count())->toBe(0);
    });

    it('leaves project accounting queryable through company usage after archival', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace, $team, $chat] = $this->conversation($project);
        $this->seedInvocation($project, $workspace, $key);
        $project->delete();

        $response = $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage')
            ->assertOk();

        $row = collect($response->json('data'))->firstWhere('date', now()->subDay()->toDateString());

        expect($row['totals'])->toBe([['currency' => 'USD', 'amount' => '1.250000000000']])
            ->and($row['by_project'][0]['project_id'])->toBe($project->getKey());
    });

    it('does not delete memberships of another company when one company is removed', function (): void {
        $first = $this->createCompany();
        $second = $this->createCompany();
        $admin = $this->companyAdmin($first);
        $this->addCompanyMember($second, $admin, CompanyRole::Admin);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$first->getKey())
            ->assertOk();

        expect(DB::table('company_memberships')->where('company_id', $second->getKey())->where('user_id', $admin->getKey())->exists())->toBeTrue();
    });
});
