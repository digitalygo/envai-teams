<?php

declare(strict_types=1);

use App\Actions\v1\Image\Generate;
use App\Enums\CompanyRole;
use App\Http\Requests\v1\Image\IndexGenerationsImageRequest;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageGenerationSummary;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\ImageSummaryCostResolver;
use App\Services\Media\MediaBillingAggregateService;
use App\Services\Media\StagedUploadService;
use App\Services\Tenancy\ProjectContext;
use Carbon\CarbonImmutable;
use Illuminate\Database\Events\TransactionBeginning;
use Illuminate\Database\Events\TransactionCommitted;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

function summaryTestMember(bool $verified = true, CompanyRole $role = CompanyRole::Admin): array
{
    $company = Company::factory()->create();
    $project = Project::factory()->for($company)->create();
    $user = User::factory()->create([
        'email_verified_at' => $verified ? now() : null,
    ]);

    CompanyMembership::query()->create([
        'company_id' => (string) $company->getKey(),
        'user_id' => (string) $user->getKey(),
        'role' => $role->value,
    ]);

    if ($role === CompanyRole::User) {
        ProjectMembership::query()->create([
            'company_id' => (string) $company->getKey(),
            'project_id' => (string) $project->getKey(),
            'user_id' => (string) $user->getKey(),
        ]);
    }

    return [$company, $project, $user];
}

function summaryTestRequest(
    Project $project,
    string $apiKeyId,
    array $overrides = [],
): ImageGenerationRequestRecord {
    $createdAt = $overrides['created_at'] ?? CarbonImmutable::now()->utc();
    $expiresAt = $overrides['expires_at'] ?? $createdAt->addHours(2);

    $record = new ImageGenerationRequestRecord;
    $record->id = $overrides['id'] ?? $record->newUniqueId();
    $record->forceFill(array_merge([
        'project_id' => (string) $project->getKey(),
        'api_key_id' => $apiKeyId,
        'model' => 'google/nano-banana-2',
        'provider' => 'replicate',
        'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
        'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
        'webhook_url' => 'https://example.com/webhook',
        'callback_token' => 'tok-'.uniqid(),
        'status' => GenerationStatus::Accepted,
        'created_at' => $createdAt,
        'expires_at' => $expiresAt,
        'updated_at' => $createdAt,
    ], $overrides));
    $record->save();

    return $record;
}

beforeEach(function (): void {
    Http::fake();
    Storage::fake('local');
});

describe('Image Generations History List endpoint', function (): void {
    it('enforces verified human session authorization and rejects bearer keys', function (): void {
        [$company, $project, $user] = summaryTestMember(verified: true);
        [$apiKey, $token] = $this->projectKey($project, $user);

        summaryTestRequest($project, (string) $apiKey->getKey());

        $this->getJson('/api/v1/images/generations', [
            'X-Envai-Project-Id' => (string) $project->getKey(),
        ])->assertStatus(401);

        $this->withToken($token)
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(401);

        $this->withoutToken();

        $unverified = User::factory()->create(['email_verified_at' => null]);
        CompanyMembership::query()->create([
            'company_id' => (string) $company->getKey(),
            'user_id' => (string) $unverified->getKey(),
            'role' => CompanyRole::Admin->value,
        ]);

        $this->actingAs($unverified, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(403);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations')
            ->assertStatus(422);

        [, $otherProject] = summaryTestMember(verified: true);
        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $otherProject->getKey(),
            ])
            ->assertStatus(404);

        $response = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ]);

        $response->assertStatus(200);
        expect($response->headers->get('Cache-Control'))->toContain('private')
            ->toContain('no-store');
    });

    it('returns exact row shape and persists summaries beyond 30 days after media expiry and purge', function (): void {
        [, $project, $user] = summaryTestMember(verified: true, role: CompanyRole::User);
        [$apiKey] = $this->projectKey($project, $user);

        $oldCreated = CarbonImmutable::now()->subDays(45)->utc();
        $oldSubmitted = $oldCreated->addSeconds(3);
        $oldCompleted = $oldCreated->addSeconds(15);

        $oldRecord = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'status' => GenerationStatus::Succeeded,
            'model' => 'legacy/retired-model',
            'provider' => 'fal',
            'created_at' => $oldCreated,
            'submitted_at' => $oldSubmitted,
            'completed_at' => $oldCompleted,
            'expires_at' => $oldCreated->addHours(2),
            'price_amount_micros' => 40000,
            'price_currency' => 'USD',
            'billing_contribution_amount' => '0.040000000000',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);

        $purged = app(GenerationPurgeService::class)->purgeExpiredRequests(10);
        expect($purged)->toBe(1);
        expect(ImageGenerationRequestRecord::query()->whereKey($oldRecord->getKey())->exists())->toBeFalse();

        $response = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ]);

        $response->assertStatus(200)
            ->assertJsonPath('meta.next_cursor', null)
            ->assertJsonCount(1, 'data');

        $row = $response->json('data.0');
        expect(array_keys($row))->toBe([
            'id',
            'project_id',
            'model',
            'provider',
            'status',
            'created_at',
            'submitted_at',
            'completed_at',
            'expires_at',
            'queue_ms',
            'run_ms',
            'total_ms',
            'cost',
        ]);

        expect($row['id'])->toBe((string) $oldRecord->getKey())
            ->and($row['project_id'])->toBe((string) $project->getKey())
            ->and($row['model'])->toBe('legacy/retired-model')
            ->and($row['provider'])->toBe('fal')
            ->and($row['status'])->toBe('succeeded')
            ->and($row['queue_ms'])->toBe(3000)
            ->and($row['run_ms'])->toBe(12000)
            ->and($row['total_ms'])->toBe(15000)
            ->and($row['cost'])->toBeNull();

        $this->actingAs($user, 'web')
            ->getJson("/api/v1/images/generations/{$oldRecord->getKey()}", [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(404);
    });

    it('filters by canonical status, derived in_progress vs expired_without_result, model, and RFC3339 date bounds', function (): void {
        [, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $t1 = CarbonImmutable::parse('2026-11-20T10:00:00Z');
        $t2 = CarbonImmutable::parse('2026-11-21T10:00:00Z');
        $t3 = CarbonImmutable::now()->subMinutes(10)->utc();

        $expiredInProgress = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'model' => 'google/nano-banana-2',
            'status' => GenerationStatus::Processing,
            'created_at' => $t1,
            'expires_at' => $t1->addHours(2),
        ]);

        $succeededOld = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'model' => 'retired/model-v1',
            'status' => GenerationStatus::Succeeded,
            'created_at' => $t2,
            'expires_at' => $t2->addHours(2),
        ]);

        $liveInProgress = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'model' => 'google/nano-banana-2',
            'status' => GenerationStatus::Queued,
            'created_at' => $t3,
            'expires_at' => $t3->addHours(2),
        ]);

        $inProgressResp = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?status=in_progress', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);
        expect(collect($inProgressResp->json('data'))->pluck('id')->all())->toBe([(string) $liveInProgress->getKey()]);
        expect($inProgressResp->json('data.0.status'))->toBe('queued');

        $expiredResp = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?status=expired_without_result', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);
        expect(collect($expiredResp->json('data'))->pluck('id')->all())->toBe([(string) $expiredInProgress->getKey()]);
        expect($expiredResp->json('data.0.status'))->toBe('processing');

        $combinedResp = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?status=succeeded&model=retired/model-v1&created_after=2026-11-21T10:00:00Z&created_before=2026-11-22T00:00:00Z', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);
        expect(collect($combinedResp->json('data'))->pluck('id')->all())->toBe([(string) $succeededOld->getKey()]);

        $exclusiveBeforeResp = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?created_before=2026-11-21T10:00:00Z', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);
        expect(collect($exclusiveBeforeResp->json('data'))->pluck('id')->all())->toBe([(string) $expiredInProgress->getKey()]);
    });

    it('rejects invalid query parameters with 422', function (): void {
        [, $project, $user] = summaryTestMember(verified: true);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?status=bogus', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?created_after=not-a-date', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?cursor=invalid-cursor', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);

        $badJsonCursor = rtrim(strtr(base64_encode('{"created_at":"not-a-date","id":"igr_1"}'), '+/', '-_'), '=');
        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?cursor='.$badJsonCursor, [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);

        $missingFieldsCursor = rtrim(strtr(base64_encode('{"foo":"bar"}'), '+/', '-_'), '=');
        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?cursor='.$missingFieldsCursor, [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?per_page=101', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);
    });

    it('paginates deterministically with identical timestamps and isolates cursors per project', function (): void {
        [, $projectA, $userA] = summaryTestMember(verified: true);
        [$apiKeyA] = $this->projectKey($projectA, $userA);

        [, $projectB, $userB] = summaryTestMember(verified: true);
        [$apiKeyB] = $this->projectKey($projectB, $userB);

        $sameTime = CarbonImmutable::parse('2026-11-23T08:00:00Z');
        $r1 = summaryTestRequest($projectA, (string) $apiKeyA->getKey(), [
            'id' => 'igr_01TEST00000000000000000001',
            'created_at' => $sameTime,
            'expires_at' => $sameTime->addHours(2),
        ]);
        $r2 = summaryTestRequest($projectA, (string) $apiKeyA->getKey(), [
            'id' => 'igr_01TEST00000000000000000002',
            'created_at' => $sameTime,
            'expires_at' => $sameTime->addHours(2),
        ]);
        $r3 = summaryTestRequest($projectA, (string) $apiKeyA->getKey(), [
            'id' => 'igr_01TEST00000000000000000003',
            'created_at' => $sameTime,
            'expires_at' => $sameTime->addHours(2),
        ]);
        summaryTestRequest($projectB, (string) $apiKeyB->getKey(), [
            'id' => 'igr_01TEST00000000000000000004',
            'created_at' => $sameTime->subMinute(),
            'expires_at' => $sameTime->subMinute()->addHours(2),
        ]);

        $page1 = $this->actingAs($userA, 'web')
            ->getJson('/api/v1/images/generations?per_page=2', [
                'X-Envai-Project-Id' => (string) $projectA->getKey(),
            ])
            ->assertStatus(200);

        expect(collect($page1->json('data'))->pluck('id')->all())->toBe([
            (string) $r3->getKey(),
            (string) $r2->getKey(),
        ]);
        $cursor = $page1->json('meta.next_cursor');
        expect($cursor)->toBeString()->not->toBeEmpty();

        $page2 = $this->actingAs($userA, 'web')
            ->getJson('/api/v1/images/generations?per_page=2&cursor='.$cursor, [
                'X-Envai-Project-Id' => (string) $projectA->getKey(),
            ])
            ->assertStatus(200);

        expect(collect($page2->json('data'))->pluck('id')->all())->toBe([(string) $r1->getKey()]);
        expect($page2->json('meta.next_cursor'))->toBeNull();

        $crossProjectWithCursor = $this->actingAs($userB, 'web')
            ->getJson('/api/v1/images/generations?per_page=2&cursor='.$cursor, [
                'X-Envai-Project-Id' => (string) $projectB->getKey(),
            ])
            ->assertStatus(200);
        expect(collect($crossProjectWithCursor->json('data'))->pluck('project_id')->unique()->all())->toBe([
            (string) $projectB->getKey(),
        ]);
    });

    it('synchronizes lifecycle transitions, fallback preserving first submission, and pre-submission cancellation', function (): void {
        [, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $createdAt = CarbonImmutable::now()->subSeconds(30)->utc();
        $request = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'provider' => 'replicate',
            'created_at' => $createdAt,
            'expires_at' => $createdAt->addHours(2),
        ]);

        $attempt1 = ImageGenerationAttemptRecord::query()->create([
            'request_id' => (string) $request->getKey(),
            'attempt_number' => 1,
            'provider' => 'replicate',
            'model' => 'google/nano-banana-2',
            'canonical_model' => 'google/nano-banana-2',
            'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
            'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
            'callback_token' => 'cb-1',
            'status' => GenerationStatus::Accepted,
        ]);
        $request->update(['current_attempt_id' => (string) $attempt1->getKey()]);

        $transitions = app(StateTransitionService::class);
        $attempt1 = $transitions->applyAttemptSubmission($attempt1, new ProviderSubmissionResultData(
            status: GenerationStatus::Queued,
            providerRequestId: 'req-1',
            providerJobId: 'job-1',
        ));
        $transitions->projectAttemptToRequest($request->fresh(), $attempt1);

        $firstSummary = ImageGenerationSummary::query()->findOrFail($request->getKey());
        $firstSubmittedAt = $firstSummary->submitted_at;
        expect($firstSubmittedAt)->not->toBeNull()
            ->and($firstSummary->status)->toBe('queued');

        $attempt2 = ImageGenerationAttemptRecord::query()->create([
            'request_id' => (string) $request->getKey(),
            'attempt_number' => 2,
            'provider' => 'fal',
            'model' => 'fal-ai/nano-banana-2',
            'canonical_model' => 'google/nano-banana-2',
            'provider_driver' => 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver',
            'model_driver' => 'App\\Services\\AI\\Providers\\Fal\\Images\\NanoBanana2',
            'callback_token' => 'cb-2',
            'status' => GenerationStatus::Accepted,
        ]);
        $request->update([
            'current_attempt_id' => (string) $attempt2->getKey(),
            'provider' => 'fal',
        ]);

        $this->travel(5)->seconds();
        $attempt2 = $transitions->applyAttemptSubmission($attempt2, new ProviderSubmissionResultData(
            status: GenerationStatus::Processing,
            providerRequestId: 'req-2',
            providerJobId: 'job-2',
        ));
        $transitions->projectAttemptToRequest($request->fresh(), $attempt2);

        $finalizer = app(ResultFinalizer::class);
        $attempt2 = $finalizer->finalizeAttempt($attempt2, new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                provider: 'fal',
                model: 'google/nano-banana-2',
                prompt: 'sunset',
                images: [new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: 'image/png',
                    binaryPayload: 'pngdata',
                    sourceUrl: null,
                )],
            ),
            price: new PriceData(amountMicros: 40000, currency: 'USD', source: 'provider'),
        ));
        $finalizer->finalizeRequestFromAttempt($request->fresh(), $attempt2);

        $finalSummary = ImageGenerationSummary::query()->findOrFail($request->getKey());
        expect($finalSummary->provider)->toBe('fal')
            ->and($finalSummary->status)->toBe('succeeded')
            ->and($finalSummary->submitted_at?->toIso8601String())->toBe($firstSubmittedAt?->toIso8601String())
            ->and($finalSummary->completed_at)->not->toBeNull()
            ->and($finalSummary->queue_ms)->not->toBeNull()
            ->and($finalSummary->run_ms)->not->toBeNull()
            ->and($finalSummary->total_ms)->not->toBeNull();

        $cancelledReq = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'created_at' => CarbonImmutable::now()->subSeconds(10)->utc(),
        ]);
        $cancelledAttempt = ImageGenerationAttemptRecord::query()->create([
            'request_id' => (string) $cancelledReq->getKey(),
            'attempt_number' => 1,
            'provider' => 'replicate',
            'model' => 'google/nano-banana-2',
            'canonical_model' => 'google/nano-banana-2',
            'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
            'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
            'callback_token' => 'cb-cancel',
            'status' => GenerationStatus::Accepted,
        ]);
        $cancelledReq->update(['current_attempt_id' => (string) $cancelledAttempt->getKey()]);

        $finalizer->finalizePreSubmissionCancellation(
            $cancelledReq->fresh(),
            $cancelledAttempt,
            new NormalizedFailureData(code: 'provider_not_configured', message: 'Not configured'),
        );

        $cancelledSummary = ImageGenerationSummary::query()->findOrFail($cancelledReq->getKey());
        expect($cancelledSummary->status)->toBe('cancelled')
            ->and($cancelledSummary->submitted_at)->toBeNull()
            ->and($cancelledSummary->completed_at)->not->toBeNull()
            ->and($cancelledSummary->queue_ms)->toBeNull()
            ->and($cancelledSummary->run_ms)->toBeNull()
            ->and($cancelledSummary->total_ms)->not->toBeNull();
    });

    it('reads live cost only while active and key-available, returning null on key-loss or expiry without altering billing aggregates', function (): void {
        config()->set('envai.media.encryption_enabled', true);
        app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);

        [, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $stagedUploads = app(StagedUploadService::class);
        $now = CarbonImmutable::now()->utc();
        $liveId = (new ImageGenerationRequestRecord)->newUniqueId();
        $stagedUploads->putGenerationKey($liveId, $stagedUploads->newDataKey(), $now->addHours(2));
        $live = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'id' => $liveId,
            'status' => GenerationStatus::Succeeded,
            'created_at' => $now,
            'expires_at' => $now->addHours(2),
            'price_amount_micros' => 50000,
            'price_currency' => 'USD',
            'billing_contribution_amount' => '0.050000000000',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);

        $expiredId = (new ImageGenerationRequestRecord)->newUniqueId();
        $stagedUploads->putGenerationKey($expiredId, $stagedUploads->newDataKey(), $now->subHour());
        $expired = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'id' => $expiredId,
            'status' => GenerationStatus::Succeeded,
            'created_at' => $now->subHours(3),
            'expires_at' => $now->subHour(),
            'price_amount_micros' => 70000,
            'price_currency' => 'USD',
            'billing_contribution_amount' => '0.070000000000',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);

        $unknownId = (new ImageGenerationRequestRecord)->newUniqueId();
        $stagedUploads->putGenerationKey($unknownId, $stagedUploads->newDataKey(), $now->addHours(2));
        $unknownCost = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'id' => $unknownId,
            'status' => GenerationStatus::Submitted,
            'created_at' => $now->subMinute(),
            'expires_at' => $now->subMinute()->addHours(2),
            'billing_contribution_amount' => null,
            'billing_contribution_currency' => MediaBillingAggregateService::UNKNOWN_CURRENCY,
            'billing_contribution_provenance' => 'unknown',
            'billing_contribution_category' => 'image',
        ]);

        $microsOnlyId = (new ImageGenerationRequestRecord)->newUniqueId();
        $stagedUploads->putGenerationKey($microsOnlyId, $stagedUploads->newDataKey(), $now->addHours(2));
        $microsOnly = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'id' => $microsOnlyId,
            'status' => GenerationStatus::Succeeded,
            'created_at' => $now->subSeconds(30),
            'expires_at' => $now->subSeconds(30)->addHours(2),
            'price_amount_micros' => 30000,
            'price_currency' => 'USD',
        ]);

        $respLive = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);

        $byId = collect($respLive->json('data'))->keyBy('id');
        expect($byId[(string) $live->getKey()]['cost'])->toBe([
            'amount' => '0.050000000000',
            'currency' => 'USD',
        ]);
        expect($byId[(string) $microsOnly->getKey()]['cost'])->toBeNull();
        expect($byId[(string) $unknownCost->getKey()]['cost'])->toBeNull();
        expect($byId[(string) $expired->getKey()]['cost'])->toBeNull();

        $stagedUploads->deleteGenerationKey((string) $live->getKey());

        $respKeyLost = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);

        $byIdAfterKeyLoss = collect($respKeyLost->json('data'))->keyBy('id');
        expect($byIdAfterKeyLoss[(string) $live->getKey()]['cost'])->toBeNull();
        expect(DB::table('billing_media_aggregates')->count())->toBe(0);
        expect(MediaBillingAggregateService::decimalFromMicros(50000))->toBe('0.050000000000');
    });

    it('cuts access immediately on project deletion, cleans up summaries independent of S3, and prevents resurrection', function (): void {
        $company = null;
        [$company, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $expiredAt = CarbonImmutable::now()->subHour()->utc();
        $record = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'created_at' => $expiredAt->subHours(2),
            'expires_at' => $expiredAt,
        ]);
        MediaStorageObject::query()->create([
            'object_kind' => 'generated_artifact',
            'scope_id' => (string) $record->getKey(),
            'request_id' => (string) $record->getKey(),
            'disk' => 's3_missing',
            'object_key' => 'generated/missing.png',
            'delete_state' => 'written',
        ]);
        expect(ImageGenerationSummary::query()->whereKey($record->getKey())->exists())->toBeTrue();

        app(ContentCutService::class)->deleteProject($user, (string) $project->getKey());

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(404);

        app(ContentCleanupService::class)->processDue();

        expect(ImageGenerationSummary::query()->where('project_id', (string) $project->getKey())->count())->toBe(0);

        $record->update(['status' => GenerationStatus::Succeeded->value]);
        expect(ImageGenerationSummary::query()->whereKey($record->getKey())->exists())->toBeFalse();

        $rolledBackId = 'igr_01ROLLBACK0000000000000001';
        try {
            DB::transaction(function () use ($project, $apiKey, $rolledBackId): void {
                summaryTestRequest($project, (string) $apiKey->getKey(), ['id' => $rolledBackId]);
                throw new RuntimeException('abort');
            });
        } catch (RuntimeException) {
        }
        expect(ImageGenerationSummary::query()->whereKey($rolledBackId)->exists())->toBeFalse();
    });

    it('creates one summary on admission, avoids duplicates on idempotency replay, and ignores malformed tenant scope', function (): void {
        Bus::fake();
        config()->set('services.replicate.api_token', 'test-replicate-key');
        config()->set('services.replicate.webhook_secret', 'test-replicate-secret');
        config()->set('services.fal.api_key', 'test-fal-key');
        config()->set('services.fal.webhook.expected_user_id', 'test-fal-user');
        config()->set('services.vertex.api_key', 'test-vertex-key');
        config()->set('app.url', 'https://envai.test');

        [, $project, $user] = summaryTestMember(verified: true);
        [, $token] = $this->projectKey($project, $user);

        $payload = [
            'model' => 'google/nano-banana-2',
            'prompt' => 'A quiet mountain lake',
            'webhook_url' => 'https://example.com/webhook',
        ];

        $first = $this->withToken($token)
            ->withHeader('Idempotency-Key', 'idem-summary-1')
            ->postJson('/api/v1/images/generations', $payload)
            ->assertStatus(202);

        $second = $this->withToken($token)
            ->withHeader('Idempotency-Key', 'idem-summary-1')
            ->postJson('/api/v1/images/generations', $payload)
            ->assertStatus(202);

        $generationId = $first->json('data.id');
        expect($second->json('data.id'))->toBe($generationId)
            ->and(ImageGenerationSummary::query()->where('project_id', (string) $project->getKey())->count())->toBe(1);

        $deletedProject = Project::factory()->create(['deleted_at' => now()]);
        [$deletedKey] = $this->projectKey($deletedProject, $user);
        $deletedReq = summaryTestRequest($deletedProject, (string) $deletedKey->getKey());
        expect(ImageGenerationSummary::query()->whereKey($deletedReq->getKey())->exists())->toBeFalse();
    });

    it('rejects rollover, naive, inverted, and equal RFC3339 date ranges with 422', function (): void {
        [, $project, $user] = summaryTestMember(verified: true);

        foreach ([
            'created_after=2026-02-31T10:00:00Z',
            'created_after=2026-02-29T10:00:00Z',
            'created_after=2026-11-23T24:00:00Z',
            'created_after=2026-11-23T08:00:60Z',
            'created_after=2026-11-23T08:00:00.1234567Z',
            'created_after=2026-11-23T08:00:00',
            'created_after=2026-11-23 08:00:00Z',
            'created_after=2026-11-23T08:00:00-00:00',
            'created_before=2026-13-01T08:00:00Z',
        ] as $query) {
            $this->actingAs($user, 'web')
                ->getJson('/api/v1/images/generations?'.$query, [
                    'X-Envai-Project-Id' => (string) $project->getKey(),
                ])
                ->assertStatus(422);
        }

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?created_after=2026-11-23T10:00:00Z&created_before=2026-11-23T10:00:00Z', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?created_after=2026-11-23T11:00:00Z&created_before=2026-11-23T10:00:00Z', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?created_after=2026-11-23T08:00:00.123456%2B02:00&created_before=2026-11-23T09:00:00Z', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);
    });

    it('rejects non-canonical cursors and per_page above 50 with 422', function (): void {
        [, $project, $user] = summaryTestMember(verified: true);

        $validId = 'igr_01TEST00000000000000000001';
        $canonical = rtrim(strtr(base64_encode(json_encode(['created_at' => '2026-11-23T08:00:00+00:00', 'id' => $validId])), '+/', '-_'), '=');

        $nonCanonicalCreatedAt = rtrim(strtr(base64_encode(json_encode(['created_at' => '2026-11-23T08:00:00Z', 'id' => $validId])), '+/', '-_'), '=');

        $extraField = rtrim(strtr(base64_encode(json_encode(['created_at' => '2026-11-23T08:00:00+00:00', 'id' => $validId, 'extra' => 'x'])), '+/', '-_'), '=');

        $badId = rtrim(strtr(base64_encode(json_encode(['created_at' => '2026-11-23T08:00:00+00:00', 'id' => 'igr_1'])), '+/', '-_'), '=');

        $lowercaseId = rtrim(strtr(base64_encode(json_encode(['created_at' => '2026-11-23T08:00:00+00:00', 'id' => strtolower($validId)])), '+/', '-_'), '=');

        foreach ([$canonical.'=', $nonCanonicalCreatedAt, $extraField, $badId, $lowercaseId, 'not base64url!'] as $cursor) {
            $this->actingAs($user, 'web')
                ->getJson('/api/v1/images/generations?cursor='.urlencode($cursor), [
                    'X-Envai-Project-Id' => (string) $project->getKey(),
                ])
                ->assertStatus(422);
        }

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?cursor='.urlencode($canonical), [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?per_page=51', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(422);

        $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations?per_page=50', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);
    });

    it('exposes the exact priced aggregate amount when key-enabled even when the last attempt price differs', function (): void {
        config()->set('envai.media.encryption_enabled', true);
        app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);

        [, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $stagedUploads = app(StagedUploadService::class);
        $now = CarbonImmutable::now()->utc();
        $recordId = (new ImageGenerationRequestRecord)->newUniqueId();
        $stagedUploads->putGenerationKey($recordId, $stagedUploads->newDataKey(), $now->addHours(2));
        $record = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'id' => $recordId,
            'status' => GenerationStatus::Succeeded,
            'created_at' => $now,
            'expires_at' => $now->addHours(2),
            'price_amount_micros' => 999999,
            'price_currency' => 'USD',
            'billing_contribution_amount' => '0.123456789012',
            'billing_contribution_currency' => 'EUR',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);

        $invalidCurrencyId = (new ImageGenerationRequestRecord)->newUniqueId();
        $stagedUploads->putGenerationKey($invalidCurrencyId, $stagedUploads->newDataKey(), $now->subMinute()->addHours(2));
        $invalidCurrency = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'id' => $invalidCurrencyId,
            'status' => GenerationStatus::Succeeded,
            'created_at' => $now->subMinute(),
            'expires_at' => $now->subMinute()->addHours(2),
            'price_amount_micros' => 12345,
            'price_currency' => 'USD',
            'billing_contribution_amount' => '0.012345000000',
            'billing_contribution_currency' => 'XXX',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);

        $response = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);

        $byId = collect($response->json('data'))->keyBy('id');
        expect($byId[(string) $record->getKey()]['cost'])->toBe([
            'amount' => '0.123456789012',
            'currency' => 'EUR',
        ]);
        expect($byId[(string) $invalidCurrency->getKey()]['cost'])->toBeNull();
    });

    it('returns null cost when media encryption is disabled even for unexpired priced records', function (): void {
        config()->set('envai.media.encryption_enabled', false);

        [, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $now = CarbonImmutable::now()->utc();
        $record = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'status' => GenerationStatus::Succeeded,
            'created_at' => $now,
            'expires_at' => $now->addHours(2),
            'billing_contribution_amount' => '0.123456789012',
            'billing_contribution_currency' => 'EUR',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);

        $listResponse = $this->actingAs($user, 'web')
            ->getJson('/api/v1/images/generations', [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);

        expect(collect($listResponse->json('data'))->keyBy('id')[(string) $record->getKey()]['cost'])->toBeNull();

        $detailResponse = $this->actingAs($user, 'web')
            ->getJson("/api/v1/images/history/{$record->getKey()}", [
                'X-Envai-Project-Id' => (string) $project->getKey(),
            ])
            ->assertStatus(200);

        expect($detailResponse->json('data.cost'))->toBeNull();
    });

    it('does not backfill submission from the finalizer when projection never observed it, and ignores post-expiry updates', function (): void {
        [, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $createdAt = CarbonImmutable::now()->subSeconds(30)->utc();
        $request = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'created_at' => $createdAt,
            'expires_at' => $createdAt->addHours(2),
        ]);

        $attempt = ImageGenerationAttemptRecord::query()->create([
            'request_id' => (string) $request->getKey(),
            'attempt_number' => 1,
            'provider' => 'replicate',
            'model' => 'google/nano-banana-2',
            'canonical_model' => 'google/nano-banana-2',
            'provider_driver' => 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver',
            'model_driver' => 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2',
            'callback_token' => 'cb-finalizer-only',
            'status' => GenerationStatus::Succeeded,
            'submitted_at' => $createdAt->addSeconds(5),
        ]);
        $request->update(['current_attempt_id' => (string) $attempt->getKey()]);

        app(ResultFinalizer::class)->finalizeRequestFromAttempt($request->fresh(), $attempt->fresh());

        $summary = ImageGenerationSummary::query()->findOrFail($request->getKey());
        expect($summary->status)->toBe('succeeded')
            ->and($summary->submitted_at)->toBeNull()
            ->and($summary->queue_ms)->toBeNull()
            ->and($summary->run_ms)->toBeNull()
            ->and($summary->completed_at)->not->toBeNull();

        $expiredAt = CarbonImmutable::now()->subHour()->utc();
        $expired = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'created_at' => $expiredAt->subHours(2),
            'expires_at' => $expiredAt,
            'status' => GenerationStatus::Accepted,
        ]);
        $expired->update(['status' => GenerationStatus::Succeeded->value, 'completed_at' => CarbonImmutable::now()->utc()]);
        expect(ImageGenerationSummary::query()->findOrFail($expired->getKey())->status)->toBe('accepted')
            ->and(ImageGenerationSummary::query()->findOrFail($expired->getKey())->completed_at)->toBeNull();
    });

    it('acquires the tenant lock before inserting a generation on admission', function (): void {
        Bus::fake();
        config()->set('services.replicate.api_token', 'test-replicate-key');
        config()->set('services.replicate.webhook_secret', 'test-replicate-secret');
        config()->set('services.fal.api_key', 'test-fal-key');
        config()->set('services.fal.webhook.expected_user_id', 'test-fal-user');
        config()->set('services.vertex.api_key', 'test-vertex-key');
        config()->set('app.url', 'https://envai.test');

        [$company, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $queries = [];
        DB::listen(function ($query) use (&$queries): void {
            $queries[] = [strtolower(str_replace('"', '', $query->sql)), $query->bindings];
        });

        $record = app(Generate::class)->handle(
            new ImageGenerationRequestData(
                model: 'google/nano-banana-2',
                prompt: 'A quiet mountain lake',
                webhookUrl: 'https://example.com/webhook',
            ),
            [
                'model' => 'google/nano-banana-2',
                'prompt' => 'A quiet mountain lake',
                'webhook_url' => 'https://example.com/webhook',
            ],
            ProjectContext::forJob((string) $project->getKey(), (string) $apiKey->getKey(), (string) $user->getKey()),
        );

        expect(ImageGenerationSummary::query()->whereKey($record->getKey())->exists())->toBeTrue();

        $companyLockIndex = null;
        $projectLockIndex = null;
        $insertIndex = null;
        foreach ($queries as $index => [$sql, $bindings]) {
            if (str_starts_with($sql, 'insert into image_generation_requests ')) {
                $insertIndex = $index;
                break;
            }
            if (str_contains($sql, 'from companies where id = ? and deleted_at is null')
                && str_ends_with($sql, 'for share') && $bindings === [$company->getKey()]) {
                $companyLockIndex ??= $index;
            }
            if (str_contains($sql, 'from projects where id = ? and company_id = ? and deleted_at is null')
                && str_ends_with($sql, 'for share') && $bindings === [$project->getKey(), $company->getKey()]) {
                $projectLockIndex ??= $index;
            }
        }

        expect($companyLockIndex)->not->toBeNull()
            ->and($projectLockIndex)->not->toBeNull()
            ->and($insertIndex)->not->toBeNull()
            ->and($companyLockIndex)->toBeLessThan($projectLockIndex)
            ->and($projectLockIndex)->toBeLessThan($insertIndex);
    });

    it('fails closed in the cost resolver for invalid priced markers and expired final-clock reads', function (): void {
        $resolver = app(ImageSummaryCostResolver::class);
        $extract = new ReflectionMethod($resolver, 'extractPricedCost');
        $extract->setAccessible(true);

        $recordWith = function (array $attributes): ImageGenerationRequestRecord {
            $record = new ImageGenerationRequestRecord;
            $record->forceFill($attributes);
            $record->setRawAttributes(array_merge($record->getAttributes(), $attributes), true);

            return $record;
        };

        expect($extract->invoke($resolver, $recordWith([
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_currency' => null,
            'billing_contribution_amount' => '1.000000000000',
        ])))->toBeNull();

        expect($extract->invoke($resolver, $recordWith([
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_amount' => null,
        ])))->toBeNull();

        expect($extract->invoke($resolver, $recordWith([
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_amount' => '-1.000000000000',
        ])))->toBeNull();

        expect($extract->invoke($resolver, $recordWith([
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_currency' => 'US',
            'billing_contribution_amount' => '1.000000000000',
        ])))->toBeNull();

        expect($extract->invoke($resolver, $recordWith([
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_currency' => 'usd',
            'billing_contribution_amount' => '0.000000000000',
        ])))->toBe(['amount' => '0.000000000000', 'currency' => 'USD']);

        $mapCosts = new ReflectionMethod($resolver, 'mapCosts');
        $mapCosts->setAccessible(true);
        $expired = $recordWith([
            'id' => 'igr_01TEST00000000000000000009',
            'expires_at' => CarbonImmutable::now()->utc()->subMinute(),
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_amount' => '1.000000000000',
        ]);
        $expired->id = 'igr_01TEST00000000000000000009';

        $mapped = $mapCosts->invoke($resolver, collect(['igr_01TEST00000000000000000009' => $expired]), CarbonImmutable::now()->utc());
        expect($mapped)->toBe(['igr_01TEST00000000000000000009' => null]);
    });

    it('samples authoritative database clock after all Redis key lookups and nulls entries expired by that sample', function (): void {
        config()->set('envai.media.encryption_enabled', true);

        $events = new ArrayObject;
        $innerStore = new InMemoryMediaKeyStore;
        $recordingStore = new class($innerStore, $events) implements MediaKeyStore
        {
            public function __construct(
                private readonly InMemoryMediaKeyStore $inner,
                private readonly ArrayObject $events,
            ) {}

            public function put(string $keyId, string $plaintextKey, DateTimeInterface $expiresAt): void
            {
                $this->inner->put($keyId, $plaintextKey, $expiresAt);
            }

            public function get(string $keyId): string
            {
                $this->events->append('redis:get:'.$keyId);

                return $this->inner->get($keyId);
            }

            public function delete(string $keyId): void
            {
                $this->inner->delete($keyId);
            }
        };
        app()->instance(MediaKeyStore::class, $recordingStore);

        [, $project, $user] = summaryTestMember(verified: true);
        [$apiKey] = $this->projectKey($project, $user);

        $stagedUploads = app(StagedUploadService::class);
        $now = CarbonImmutable::now()->utc();
        $recordId = (new ImageGenerationRequestRecord)->newUniqueId();
        $stagedUploads->putGenerationKey($recordId, $stagedUploads->newDataKey(), $now->addHours(2));
        $record = summaryTestRequest($project, (string) $apiKey->getKey(), [
            'id' => $recordId,
            'status' => GenerationStatus::Succeeded,
            'created_at' => $now,
            'expires_at' => $now->addHours(2),
            'billing_contribution_amount' => '0.050000000000',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);

        DB::listen(function ($query) use ($events): void {
            if (str_contains($query->sql, 'SELECT clock_timestamp()')) {
                $events->append('db:clock_timestamp');
            }
        });

        $costs = app(ImageSummaryCostResolver::class)->resolveForProject(
            (string) $project->getKey(),
            [(string) $record->getKey()],
        );

        expect($costs[(string) $record->getKey()])->toBe([
            'amount' => '0.050000000000',
            'currency' => 'USD',
        ]);

        $eventList = $events->getArrayCopy();
        $redisIdx = array_search('redis:get:generation:'.$recordId, $eventList, true);
        $clockIdx = array_search('db:clock_timestamp', $eventList, true);
        expect($redisIdx)->not->toBeFalse()
            ->and($clockIdx)->not->toBeFalse()
            ->and($clockIdx)->toBeGreaterThan($redisIdx);

        $expiringId = (new ImageGenerationRequestRecord)->newUniqueId();
        $expiringAt = CarbonImmutable::now()->addMilliseconds(200)->utc();
        $stagedUploads->putGenerationKey($expiringId, $stagedUploads->newDataKey(), $expiringAt->addHour());
        summaryTestRequest($project, (string) $apiKey->getKey(), [
            'id' => $expiringId,
            'status' => GenerationStatus::Succeeded,
            'created_at' => $expiringAt->subHours(2),
            'expires_at' => $expiringAt,
            'billing_contribution_amount' => '0.050000000000',
            'billing_contribution_currency' => 'USD',
            'billing_contribution_provenance' => 'priced',
            'billing_contribution_category' => 'image',
        ]);

        $expiringStore = new class($innerStore) implements MediaKeyStore
        {
            public function __construct(
                private readonly InMemoryMediaKeyStore $inner,
            ) {}

            public function put(string $keyId, string $plaintextKey, DateTimeInterface $expiresAt): void
            {
                $this->inner->put($keyId, $plaintextKey, $expiresAt);
            }

            public function get(string $keyId): string
            {
                usleep(300000);

                return $this->inner->get($keyId);
            }

            public function delete(string $keyId): void
            {
                $this->inner->delete($keyId);
            }
        };

        app()->instance(MediaKeyStore::class, $expiringStore);

        $expiredDuringKeyCheck = app(ImageSummaryCostResolver::class)->resolveForProject(
            (string) $project->getKey(),
            [$expiringId],
        );

        expect($expiredDuringKeyCheck[$expiringId])->toBeNull();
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

            $user = User::factory()->create([
                'email_verified_at' => now(),
            ]);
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
            $recordId = (new ImageGenerationRequestRecord)->newUniqueId();
            $stagedUploads = app(StagedUploadService::class);
            $stagedUploads->putGenerationKey($recordId, $stagedUploads->newDataKey(), $now->addHours(2));
            summaryTestRequest($project, (string) $apiKey->getKey(), [
                'id' => $recordId,
                'status' => GenerationStatus::Succeeded,
                'created_at' => $now,
                'expires_at' => $now->addHours(2),
                'billing_contribution_amount' => '0.030000000000',
                'billing_contribution_currency' => 'USD',
                'billing_contribution_provenance' => 'priced',
                'billing_contribution_category' => 'image',
            ]);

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
                    $timeline[] = 'read:summaries';
                } elseif (str_contains($query->sql, 'image_generation_requests')) {
                    $timeline[] = 'read:costs';
                }
            });

            $this->actingAs($user, 'web')
                ->getJson('/api/v1/images/generations', [
                    'X-Envai-Project-Id' => (string) $project->getKey(),
                ])
                ->assertStatus(200)
                ->assertJsonPath('data.0.cost.amount', '0.030000000000');

            $beginIdx = array_search('tx:begin', $timeline, true);
            $lockIdx = array_search('lock:shared', $timeline, true);
            $readSummariesIdx = array_search('read:summaries', $timeline, true);
            $readCostsIdx = array_search('read:costs', $timeline, true);
            $commitIdx = array_search('tx:commit', $timeline, true);

            expect($beginIdx)->not->toBeFalse()
                ->and($lockIdx)->toBeGreaterThan($beginIdx)
                ->and($readSummariesIdx)->toBeGreaterThan($lockIdx)
                ->and($readCostsIdx)->toBeGreaterThan($readSummariesIdx)
                ->and($commitIdx)->toBeGreaterThan($readCostsIdx);

            $revokedMembership = false;
            app()->resolving(IndexGenerationsImageRequest::class, function () use (&$revokedMembership, $secondary, $company, $user): void {
                if (! $revokedMembership) {
                    $revokedMembership = true;
                    $secondary->table('company_memberships')
                        ->where('company_id', (string) $company->getKey())
                        ->where('user_id', (string) $user->getKey())
                        ->delete();
                }
            });

            $this->actingAs($user, 'web')
                ->getJson('/api/v1/images/generations', [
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
            app()->resolving(IndexGenerationsImageRequest::class, function () use (&$deletedProject, $secondary, $project): void {
                if (! $deletedProject) {
                    $deletedProject = true;
                    $secondary->table('projects')
                        ->where('id', (string) $project->getKey())
                        ->update(['deleted_at' => now()]);
                }
            });

            $this->actingAs($user, 'web')
                ->getJson('/api/v1/images/generations', [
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
