<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Auth\ApiKeyService;
use Illuminate\Support\Str;

trait InteractsWithTenancy
{
    protected function createCompany(string $name = 'Acme'): Company
    {
        return Company::factory()->create([
            'name' => $name,
            'created_by_user_id' => null,
        ]);
    }

    protected function addCompanyMember(Company $company, User $user, CompanyRole $role = CompanyRole\User): CompanyMembership
    {
        return CompanyMembership::factory()->create([
            'company_id' => $company->getKey(),
            'user_id' => $user->getKey(),
            'role' => $role,
        ]);
    }

    protected function createProject(Company $company, string $name = 'Project', ?string $description = null): Project
    {
        return Project::factory()->create([
            'company_id' => $company->getKey(),
            'name' => $name,
            'description' => $description,
        ]);
    }

    protected function assignProject(Project $project, User $user): ProjectMembership
    {
        return ProjectMembership::factory()->create([
            'company_id' => $project->company_id,
            'project_id' => $project->getKey(),
            'user_id' => $user->getKey(),
        ]);
    }

    protected function projectKey(Project $project, ?User $creator = null, string $name = 'Project key'): array
    {
        return app(ApiKeyService::class)->createForProject($project, $creator, $name, null, 'never');
    }

    protected function projectFor(User $admin, string $name = 'Project'): Project
    {
        $company = $this->createCompany();
        $this->addCompanyMember($company, $admin, CompanyRole::Admin);

        return $this->createProject($company, $name);
    }

    protected function companyAdmin(Company $company): User
    {
        $user = User::factory()->create();
        $this->addCompanyMember($company, $user, CompanyRole::Admin);

        return $user;
    }

    protected function companyUser(Company $company): User
    {
        $user = User::factory()->create();
        $this->addCompanyMember($company, $user, CompanyRole::User);

        return $user;
    }

    protected function pendingInvitation(
        Company $company,
        string $email,
        CompanyRole $role = CompanyRole::User,
        ?User $inviter = null,
    ): array {
        $token = Str::random(64);
        $inviter ??= $this->companyAdmin($company);

        $invitation = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => $email,
            'role' => $role,
            'token_hash' => hash('sha256', $token),
            'expires_at' => now()->addDays(7),
            'status' => CompanyInvitationStatus::Pending,
            'invited_by_user_id' => $inviter->getKey(),
        ]);

        return [$invitation, $token, $inviter];
    }
}
