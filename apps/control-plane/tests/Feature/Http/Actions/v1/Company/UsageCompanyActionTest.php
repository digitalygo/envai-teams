<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Company usage endpoint', function (): void {
    it('includes archived projects and separates currency and unknown observations', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $this->seedInvocation($project, $workspace, $key, 'USD', '3.000000000000');
        $this->seedCompletion($project, $workspace, $chat, $key);
        $day = now()->subDay()->toDateString();
        DB::table('media_billing_aggregates')->insert([
            'id' => 'mba_'.Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'admission_day' => $day,
            'currency' => 'EUR',
            'cost_category' => 'image_generation',
            'priced_total' => '1.000000000000',
            'priced_observations' => 1,
            'unknown_observations' => 2,
            'created_at' => now(),
            'updated_at' => now(),
        ]);
        $project->delete();

        $response = $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage?from='.now()->subDays(2)->toDateString().'&to='.now()->toDateString());

        $response->assertOk();

        $row = collect($response->json('data'))->firstWhere('date', $day);

        expect($row['totals'])->toBe([['currency' => 'USD', 'amount' => '3.000000000000']])
            ->and($row['unknown_invocations'])->toBe(0)
            ->and($row['completion_count'])->toBe(1)
            ->and($row['media']['totals'])->toBe([['currency' => 'EUR', 'amount' => '1.000000000000']])
            ->and($row['media']['unknown_observations'])->toBe(2)
            ->and($row['by_project'][0]['project_id'])->toBe($project->getKey());
    });

    it('filters by project and key inside the company and hides foreign identifiers', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $otherProject = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$otherKey] = $this->projectKey($otherProject);
        [$workspace] = $this->conversation($project);
        $this->seedInvocation($project, $workspace, $key);
        $foreignCompany = $this->createCompany();
        $foreignProject = $this->createProject($foreignCompany);
        [$foreignKey] = $this->projectKey($foreignProject);

        $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage?project_id='.$project->getKey().'&api_key_id='.$key->getKey())
            ->assertOk();

        $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage?project_id='.$foreignProject->getKey())
            ->assertNotFound();

        $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage?api_key_id='.$foreignKey->getKey())
            ->assertNotFound();

        $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage?api_key_id='.$otherKey->getKey())
            ->assertOk();
    });

    it('reserves company usage for admins and global super admins', function (): void {
        $company = $this->createCompany();
        $user = $this->companyUser($company);
        $outsider = $this->companyAdmin($this->createCompany());

        $this->actingAs($user)
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage')
            ->assertForbidden();

        $this->actingAs($outsider)
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage')
            ->assertNotFound();

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/companies/'.$company->getKey().'/usage')
            ->assertOk();
    });

    it('rejects a range longer than the configured maximum', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);

        $url = '/api/v1/companies/'.$company->getKey().'/usage?from=2025-01-01';
        $this->actingAs($admin)->getJson($url.'&to=2025-12-31')->assertOk();
        $this->getJson($url.'&to=2026-01-01')->assertUnprocessable();
    });
});
