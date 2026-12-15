<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Http\Requests\v1\Image\GetHistoryImageRequest;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageGenerationSummary;
use App\Models\Project;
use App\Models\User;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\StagedUploadService;
use Carbon\CarbonImmutable;
use Illuminate\Database\Events\TransactionBeginning;
use Illuminate\Database\Events\TransactionCommitted;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake();
});

describe('Image History Detail endpoint', function (): void {
    it('returns {data:{...}} for verified human session, rejects bearer keys, and isolates projects', function (): void {
        config()->set('envai.media.encryption_enabled', true);
        app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);

        $company = Company::factory()->create();
        $projectA = Project::factory()->for($company)->create();
        $projectB = Project::factory()->for($company)->create();
        $user = User::factory()->create();
        CompanyMembership::query()->create([
            'company_id' => (string) $company->getKey(),
            'user_id' => (string) $user->getKey(),
            'role' => CompanyRole::Admin->value,
        ]);

        [$apiKeyA, $tokenA] = $this->projectKey($projectA, $user);
        [$apiKeyB] = $this->projectKey($projectB, $user);

        $now = CarbonImmutable::now()->utc();
        $recordA = new ImageGenerationRequestRecord;
        $recordAId = $recordA->newUniqueId();
        $stagedUploads = app(StagedUploadService::class);
        $stagedUploads->putGenerationKey($recordAId, $stagedUploads->newDataKey(), $now->addHours(2));
        $recordA->id = $recordAId;
        $recordA->forceFill([
            'project_id' => (string) $projectA->getKey(),
            'api_key_id' => (string) $apiKeyA->getKey(),
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
            'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
            'webhook_url' => 'https://example.com/webhook',
            'callback_token' => 'cb-a',
            'status' => GenerationStatus::Succeeded,
            'created_at' => $now,
            'submitted_at' => $now->addSeconds(2),
            'completed_at' => $now->addSeconds(10),
            'expires_at' => $now->addHours(2),
            'price_amount_micros' => 25000,
            'price_currency' => 'USD',
            'billing_contribution_amount' => '0.025000000000',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);
        $recordA->save();

        $recordB = new ImageGenerationRequestRecord;
        $recordBId = $recordB->newUniqueId();
        $stagedUploads->putGenerationKey($recordBId, $stagedUploads->newDataKey(), $now->addHours(2));
        $recordB->id = $recordBId;
        $recordB->forceFill([
            'project_id' => (string) $projectB->getKey(),
            'api_key_id' => (string) $apiKeyB->getKey(),
            'model' => 'google/nano-banana-2',
            'provider' => 'fal',
            'provider_driver' => 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver',
            'model_driver' => 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2',
            'webhook_url' => 'https://example.com/webhook',
            'callback_token' => 'cb-b',
            'status' => GenerationStatus::Accepted,
            'created_at' => $now,
            'expires_at' => $now->addHours(2),
        ]);
        $recordB->save();

        $this->withToken($tokenA)
            ->getJson("/api/v1/images/history/{$recordA->getKey()}", [
                'X-Envai-Project-Id' => (string) $projectA->getKey(),
            ])
            ->assertStatus(401);

        $this->withoutToken();

        $this->actingAs($user, 'web')
            ->getJson("/api/v1/images/history/{$recordB->getKey()}", [
                'X-Envai-Project-Id' => (string) $projectA->getKey(),
            ])
            ->assertStatus(404);

        $response = $this->actingAs($user, 'web')
            ->getJson("/api/v1/images/history/{$recordA->getKey()}", [
                'X-Envai-Project-Id' => (string) $projectA->getKey(),
            ]);

        $response->assertStatus(200)
            ->assertJsonPath('data.id', (string) $recordA->getKey())
            ->assertJsonPath('data.project_id', (string) $projectA->getKey())
            ->assertJsonPath('data.queue_ms', 2000)
            ->assertJsonPath('data.run_ms', 8000)
            ->assertJsonPath('data.total_ms', 10000)
            ->assertJsonPath('data.cost.amount', '0.025000000000')
            ->assertJsonPath('data.cost.currency', 'USD');

        expect($response->headers->get('Cache-Control'))->toContain('private')
            ->toContain('no-store');
    });

    it('keeps summary available after purge with null cost and removes it on company deletion', function (): void {
        config()->set('envai.media.encryption_enabled', true);
        app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);

        $company = Company::factory()->create();
        $project = Project::factory()->for($company)->create();
        $user = User::factory()->create();
        CompanyMembership::query()->create([
            'company_id' => (string) $company->getKey(),
            'user_id' => (string) $user->getKey(),
            'role' => CompanyRole::Admin->value,
        ]);

        [$apiKey] = $this->projectKey($project, $user);

        $old = CarbonImmutable::now()->subDays(35)->utc();
        $record = new ImageGenerationRequestRecord;
        $recordId = $record->newUniqueId();
        $stagedUploads = app(StagedUploadService::class);
        $stagedUploads->putGenerationKey($recordId, $stagedUploads->newDataKey(), $old->addHours(2));

        $record->id = $recordId;
        $record->forceFill([
            'project_id' => (string) $project->getKey(),
            'api_key_id' => (string) $apiKey->getKey(),
            'model' => 'google/nano-banana-2',
            'provider' => '',
            'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
            'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
            'webhook_url' => 'https://example.com/webhook',
            'callback_token' => 'cb-old',
            'status' => GenerationStatus::Accepted,
            'created_at' => $old,
            'expires_at' => $old->addHours(2),
            'price_amount_micros' => 10000,
            'price_currency' => 'USD',
        ]);
        $record->save();

        app(GenerationPurgeService::class)->purgeExpiredRequests(10);

        $afterPurge = $this->actingAs($user, 'web')
            ->getJson("/api/v1/images/history/{$record->getKey()}", [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);

        expect($afterPurge->json('data.provider'))->toBeNull()
            ->and($afterPurge->json('data.status'))->toBe('accepted')
            ->and($afterPurge->json('data.cost'))->toBeNull();

        app(ContentCutService::class)->deleteCompany($user, (string) $company->getKey());

        $this->actingAs($user, 'web')
            ->getJson("/api/v1/images/history/{$record->getKey()}", [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(404);

        app(ContentCleanupService::class)->processDue();
        expect(ImageGenerationSummary::query()->whereKey($record->getKey())->exists())->toBeFalse();
    });

    it('denies access with 404 when tenant deletion or membership revocation commits after context resolution, and holds shared tenant locks through serialization', function (): void {
        $connection = DB::connection();
        $connection->commit();
        config(['database.connections.pgsql_guard' => config('database.connections.pgsql')]);
        DB::purge('pgsql_guard');
        $secondary = DB::connection('pgsql_guard');

        $user = null;
        $company = null;
        $project = null;

        try {
            config()->set('envai.media.encryption_enabled', true);
            app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);

            $user = User::factory()->create();
            $company = Company::factory()->create([
                'created_by_user_id' => $user->getKey(),
            ]);
            $project = Project::factory()->for($company)->create();
            CompanyMembership::query()->create([
                'company_id' => (string) $company->getKey(),
                'user_id' => (string) $user->getKey(),
                'role' => CompanyRole::Admin->value,
            ]);
            $apiKey = ApiKey::factory()->create([
                'project_id' => $project->getKey(),
                'created_by_user_id' => $user->getKey(),
            ]);

            $now = CarbonImmutable::now()->utc();
            $record = new ImageGenerationRequestRecord;
            $recordId = $record->newUniqueId();
            $stagedUploads = app(StagedUploadService::class);
            $stagedUploads->putGenerationKey($recordId, $stagedUploads->newDataKey(), $now->addHours(2));
            $record->id = $recordId;
            $record->forceFill([
                'project_id' => (string) $project->getKey(),
                'api_key_id' => (string) $apiKey->getKey(),
                'model' => 'google/nano-banana-2',
                'provider' => 'replicate',
                'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
                'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
                'webhook_url' => 'https://example.com/webhook',
                'callback_token' => 'cb-lock-history',
                'status' => GenerationStatus::Succeeded,
                'created_at' => $now,
                'expires_at' => $now->addHours(2),
                'billing_contribution_amount' => '0.025000000000',
                'billing_contribution_currency' => 'USD',
                'billing_contribution_provenance' => 'priced',
                'billing_contribution_category' => 'image',
            ]);
            $record->save();

            $timeline = [];
            Event::listen(TransactionBeginning::class, function () use (&$timeline): void {
                $timeline[] = 'tx:begin';
            });
            Event::listen(TransactionCommitted::class, function () use (&$timeline): void {
                $timeline[] = 'tx:commit';
            });
            DB::listen(function ($query) use (&$timeline): void {
                if (str_contains($query->sql, 'FOR SHARE OF p, c')) {
                    $timeline[] = 'lock:shared';
                } elseif (str_contains($query->sql, 'image_generation_summaries')) {
                    $timeline[] = 'read:summary';
                } elseif (str_contains($query->sql, 'image_generation_requests')) {
                    $timeline[] = 'read:cost';
                }
            });

            $this->actingAs($user, 'web')
                ->getJson("/api/v1/images/history/{$record->getKey()}", [
                    'X-Envai-Project-Id' => (string) $project->getKey(),
                ])
                ->assertStatus(200)
                ->assertJsonPath('data.cost.amount', '0.025000000000');

            $beginIdx = array_search('tx:begin', $timeline, true);
            $lockIdx = array_search('lock:shared', $timeline, true);
            $readSummaryIdx = array_search('read:summary', $timeline, true);
            $readCostIdx = array_search('read:cost', $timeline, true);
            $commitIdx = array_search('tx:commit', $timeline, true);

            expect($beginIdx)->not->toBeFalse()
                ->and($lockIdx)->toBeGreaterThan($beginIdx)
                ->and($readSummaryIdx)->toBeGreaterThan($lockIdx)
                ->and($readCostIdx)->toBeGreaterThan($readSummaryIdx)
                ->and($commitIdx)->toBeGreaterThan($readCostIdx);

            $revokedMembership = false;
            app()->resolving(GetHistoryImageRequest::class, function () use (&$revokedMembership, $secondary, $company, $user): void {
                if (! $revokedMembership) {
                    $revokedMembership = true;
                    $secondary->table('company_memberships')
                        ->where('company_id', (string) $company->getKey())
                        ->where('user_id', (string) $user->getKey())
                        ->delete();
                }
            });

            $this->actingAs($user, 'web')
                ->getJson("/api/v1/images/history/{$record->getKey()}", [
                    'X-Envai-Project-Id' => (string) $project->getKey(),
                ])
                ->assertStatus(404);

            $secondary->table('company_memberships')->insert([
                'id' => (new CompanyMembership)->newUniqueId(),
                'company_id' => (string) $company->getKey(),
                'user_id' => (string) $user->getKey(),
                'role' => CompanyRole::Admin->value,
                'created_at' => now(),
                'updated_at' => now(),
            ]);

            $deletedProject = false;
            app()->resolving(GetHistoryImageRequest::class, function () use (&$deletedProject, $secondary, $project): void {
                if (! $deletedProject) {
                    $deletedProject = true;
                    $secondary->table('projects')
                        ->where('id', (string) $project->getKey())
                        ->update(['deleted_at' => now()]);
                }
            });

            $this->actingAs($user, 'web')
                ->getJson("/api/v1/images/history/{$record->getKey()}", [
                    'X-Envai-Project-Id' => (string) $project->getKey(),
                ])
                ->assertStatus(404);
        } finally {
            if ($project !== null) {
                DB::table('image_generation_summaries')->where('project_id', $project->getKey())->delete();
                DB::table('image_generation_requests')->where('project_id', $project->getKey())->delete();
                DB::table('api_keys')->where('project_id', $project->getKey())->delete();
                DB::table('projects')->where('id', $project->getKey())->delete();
            }
            if ($company !== null) {
                DB::table('company_memberships')->where('company_id', $company->getKey())->delete();
                DB::table('companies')->where('id', $company->getKey())->delete();
            }
            if ($user !== null) {
                DB::table('users')->where('id', $user->getKey())->delete();
            }
            DB::purge('pgsql_guard');
            $connection->beginTransaction();
        }
    });
});
