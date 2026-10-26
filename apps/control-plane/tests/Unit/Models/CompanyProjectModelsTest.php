<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('company and project models', function (): void {
    it('uses prefixed identifiers and soft deletes companies and projects', function (): void {
        $company = Company::factory()->create();
        $project = Project::factory()->create([
            'company_id' => $company->getKey(),
            'description' => null,
        ]);

        expect($company->getKey())->toStartWith('cmp_')
            ->and(strlen($company->getKey()))->toBe(30)
            ->and($project->getKey())->toStartWith('prj_')
            ->and(strlen($project->getKey()))->toBe(30)
            ->and($project->description)->toBeNull();

        $company->delete();
        $project->delete();

        expect($company->trashed())->toBeTrue()
            ->and($project->trashed())->toBeTrue()
            ->and(Company::query()->find($company->getKey()))->toBeNull()
            ->and(Project::query()->find($project->getKey()))->toBeNull()
            ->and(DB::table('companies')->where('id', $company->getKey())->exists())->toBeTrue()
            ->and(DB::table('projects')->where('id', $project->getKey())->exists())->toBeTrue();

        expect($company->fresh()->restore())->toBeTrue()
            ->and($project->fresh()->restore())->toBeTrue();
    });

    it('keeps a company when its audit creator is deleted', function (): void {
        $creator = User::factory()->create();
        $company = Company::factory()->create([
            'created_by_user_id' => $creator->getKey(),
        ]);

        $creator->delete();

        expect($company->fresh()->created_by_user_id)->toBeNull()
            ->and($company->fresh()->creator)->toBeNull()
            ->and(Company::query()->find($company->getKey()))->not->toBeNull();
    });

    it('casts company membership roles and exposes company and user relationships', function (): void {
        $company = Company::factory()->create();
        $user = User::factory()->create();

        $membership = CompanyMembership::factory()->create([
            'company_id' => $company->getKey(),
            'user_id' => $user->getKey(),
            'role' => CompanyRole::Admin,
        ]);

        expect($membership->getKey())->toStartWith('cmb_')
            ->and(strlen($membership->getKey()))->toBe(30)
            ->and($membership->role)->toBe(CompanyRole::Admin)
            ->and($membership->company->getKey())->toBe($company->getKey())
            ->and($membership->user->getKey())->toBe($user->getKey())
            ->and($company->memberships()->count())->toBe(1)
            ->and($company->members()->sole()->getKey())->toBe($user->getKey())
            ->and($company->members()->sole()->pivot->role)->toBe(CompanyRole::Admin)
            ->and($user->companyMemberships()->count())->toBe(1)
            ->and($user->companies()->sole()->getKey())->toBe($company->getKey());
    });

    it('rejects duplicate and invalid company memberships', function (): void {
        $company = Company::factory()->create();
        $user = User::factory()->create();

        CompanyMembership::factory()->create([
            'company_id' => $company->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect(fn () => DB::transaction(fn () => CompanyMembership::factory()->create([
            'company_id' => $company->getKey(),
            'user_id' => $user->getKey(),
        ])))->toThrow(QueryException::class);

        $other = User::factory()->create();

        expect(fn () => DB::transaction(fn () => DB::table('company_memberships')->insert([
            'id' => 'cmb_'.(string) Str::ulid(),
            'company_id' => $company->getKey(),
            'user_id' => $other->getKey(),
            'role' => 'owner',
            'created_at' => now(),
            'updated_at' => now(),
        ])))->toThrow(QueryException::class);
    });

    it('restricts company hard deletion while memberships exist and cascades memberships from users only', function (): void {
        $company = Company::factory()->create();
        $user = User::factory()->create();

        CompanyMembership::factory()->create([
            'company_id' => $company->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect(fn (): int => DB::transaction(fn (): int => DB::table('companies')->where('id', $company->getKey())->delete()))
            ->toThrow(QueryException::class);

        $user->delete();

        expect(DB::table('company_memberships')->where('company_id', $company->getKey())->count())->toBe(0)
            ->and(Company::query()->find($company->getKey()))->not->toBeNull();
    });

    it('creates project memberships only through an existing company membership', function (): void {
        $membership = ProjectMembership::factory()->create();
        $project = $membership->project;
        $user = $membership->user;

        expect($membership->getKey())->toStartWith('pmb_')
            ->and(strlen($membership->getKey()))->toBe(30)
            ->and($membership->company_id)->toBe($project->company_id)
            ->and($membership->company->getKey())->toBe($project->company_id)
            ->and($project->members()->sole()->getKey())->toBe($user->getKey())
            ->and($project->memberships()->sole()->getKey())->toBe($membership->getKey())
            ->and($project->members()->sole()->pivot->company_id)->toBe($project->company_id)
            ->and($user->projectMemberships()->count())->toBe(1)
            ->and($user->projects()->sole()->getKey())->toBe($project->getKey())
            ->and(DB::table('company_memberships')->where('company_id', $project->company_id)->where('user_id', $user->getKey())->exists())->toBeTrue();
    });

    it('attaches company and project members through the prefixed pivot models', function (): void {
        $company = Company::factory()->create();
        $user = User::factory()->create();

        $company->members()->attach($user->getKey(), ['role' => CompanyRole::Admin]);

        $project = Project::factory()->create(['company_id' => $company->getKey()]);
        $project->members()->attach($user->getKey(), ['company_id' => $company->getKey()]);

        expect(CompanyMembership::query()->sole()->getKey())->toStartWith('cmb_')
            ->and(ProjectMembership::query()->sole()->getKey())->toStartWith('pmb_')
            ->and($company->members()->sole()->getKey())->toBe($user->getKey())
            ->and($project->members()->sole()->getKey())->toBe($user->getKey());
    });

    it('rejects duplicate project memberships and project company mismatches', function (): void {
        $membership = ProjectMembership::factory()->create();
        $project = $membership->project;
        $user = $membership->user;

        expect(fn () => DB::transaction(fn () => ProjectMembership::factory()->create([
            'company_id' => $project->company_id,
            'project_id' => $project->getKey(),
            'user_id' => $user->getKey(),
        ])))->toThrow(QueryException::class);

        $otherCompany = Company::factory()->create();
        $otherProject = Project::factory()->create(['company_id' => $otherCompany->getKey()]);

        expect(fn () => DB::transaction(fn () => ProjectMembership::factory()->create([
            'company_id' => $project->company_id,
            'project_id' => $otherProject->getKey(),
            'user_id' => $user->getKey(),
        ])))->toThrow(QueryException::class);
    });

    it('rejects a project membership without a company membership for the same user', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();

        expect(fn () => DB::transaction(fn () => DB::table('project_memberships')->insert([
            'id' => 'pmb_'.(string) Str::ulid(),
            'company_id' => $project->company_id,
            'project_id' => $project->getKey(),
            'user_id' => $user->getKey(),
            'created_at' => now(),
            'updated_at' => now(),
        ])))->toThrow(QueryException::class);
    });

    it('cascades project memberships from project deletion and company membership removal', function (): void {
        $first = ProjectMembership::factory()->create();
        $firstProject = $first->project;

        DB::table('projects')->where('id', $firstProject->getKey())->delete();

        expect(ProjectMembership::query()->find($first->getKey()))->toBeNull()
            ->and($firstProject->fresh())->toBeNull();

        $second = ProjectMembership::factory()->create();
        $companyMembership = CompanyMembership::query()
            ->where('company_id', $second->company_id)
            ->where('user_id', $second->user_id)
            ->sole();

        $companyMembership->delete();

        expect(ProjectMembership::query()->find($second->getKey()))->toBeNull()
            ->and(Project::query()->find($second->project_id))->not->toBeNull();
    });

    it('requires a project name and keeps the company relation', function (): void {
        $company = Company::factory()->create();
        $project = Project::factory()->create(['company_id' => $company->getKey()]);

        expect($project->company->getKey())->toBe($company->getKey())
            ->and($company->projects()->sole()->getKey())->toBe($project->getKey());

        expect(fn () => DB::transaction(fn () => Project::factory()->create([
            'company_id' => $company->getKey(),
            'name' => null,
        ])))->toThrow(QueryException::class);
    });
});
