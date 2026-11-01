<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Enums\CompanyRole;
use App\Models\AiInvocation;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Models\UsageCostObservation;
use App\Models\User;
use App\Models\Workspace;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Billing\BillingException;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Data\VerifiedTopup;
use App\Services\Billing\TopupPricing;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use RuntimeException;

trait BillingFixtures
{
    protected function billingException(callable $callback): BillingException
    {
        try {
            $callback();
        } catch (BillingException $exception) {
            return $exception;
        }

        throw new RuntimeException('Expected a BillingException.');
    }

    protected function billingAdmin(Company $company): User
    {
        $user = User::factory()->create();
        CompanyMembership::factory()->create([
            'company_id' => $company->getKey(),
            'user_id' => $user->getKey(),
            'role' => CompanyRole::Admin,
        ]);

        return $user;
    }

    protected function billingCompany(): Company
    {
        return Company::factory()->create(['created_by_user_id' => null]);
    }

    protected function billingProject(Company $company, ?User $admin = null): array
    {
        $project = Project::factory()->create(['company_id' => $company->getKey()]);
        $apiKey = ApiKey::factory()->for($project)->create();
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $admin?->getKey(),
        ]);

        return [$project, $apiKey, $workspace];
    }

    protected function billingInvocation(
        Project $project,
        ApiKey $apiKey,
        Workspace $workspace,
        string $turnId,
        array $overrides = [],
    ): AiInvocation {
        $now = now();

        return AiInvocation::query()->create(array_merge([
            'attempt_id' => 'iat_'.(string) Str::ulid(),
            'logical_request_id' => 'lrq_'.(string) Str::ulid(),
            'actor_user_id' => null,
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'workspace_id' => $workspace->getKey(),
            'origin_type' => 'turn',
            'origin_id' => $turnId,
            'phase' => null,
            'purpose' => 'turn',
            'provider' => 'openrouter',
            'provider_account' => 'test',
            'requested_model' => 'test/model',
            'resolved_model' => 'test/model',
            'provider_request_id' => null,
            'status' => 'running',
            'usage' => [],
            'metadata' => [],
            'error_code' => null,
            'started_at' => $now,
            'finished_at' => null,
            'revision' => 1,
            'owner_token' => 'owner_'.(string) Str::ulid(),
            'lease_expires_at' => $now->copy()->addMinutes(5),
        ], $overrides));
    }

    protected function billingObservation(
        AiInvocation $invocation,
        ?string $amount,
        string $currency = 'USD',
        string $provenance = 'provider_reported',
        ?string $observationKey = null,
        ?CarbonImmutable $observedAt = null,
        array $units = [],
    ): UsageCostObservation {
        return UsageCostObservation::query()->create([
            'invocation_id' => $invocation->getKey(),
            'observation_key' => $observationKey ?? 'obs_'.(string) Str::ulid(),
            'payload_hash' => hash('sha256', (string) Str::ulid()),
            'provenance' => $provenance,
            'currency' => $provenance === 'unknown' ? null : $currency,
            'amount' => $provenance === 'unknown' ? null : $amount,
            'tariff_id' => null,
            'tariff_version' => null,
            'units' => $units,
            'formula' => [],
            'reason' => null,
            'observed_at' => $observedAt ?? now(),
        ]);
    }

    protected function billingLongLease(AiInvocation $invocation): void
    {
        $databaseNow = DB::scalar(
            DB::getDriverName() === 'pgsql' ? 'SELECT clock_timestamp()' : 'SELECT CURRENT_TIMESTAMP',
        );

        DB::table('ai_invocations')->where('id', $invocation->getKey())->update([
            'lease_expires_at' => CarbonImmutable::parse($databaseNow)->addMinutes(30),
        ]);

        $invocation->refresh();
    }

    protected function billingContext(
        Company $company,
        Project $project,
        ApiKey $apiKey,
        Workspace $workspace,
        string $turnId,
    ): ReservationContext {
        return new ReservationContext(
            (string) $company->getKey(),
            (string) $project->getKey(),
            (string) $apiKey->getKey(),
            (string) $workspace->getKey(),
            null,
            $turnId,
            'turn',
            $turnId,
        );
    }

    protected function billingSource(AiInvocation $invocation): ReservationSource
    {
        return new ReservationSource(
            'ai_invocation',
            (string) $invocation->getKey(),
            (string) $invocation->owner_token,
            null,
            null,
        );
    }

    protected function verifiedTopup(Company $company, string $creditAmount = '100.00'): VerifiedTopup
    {
        $quote = app(TopupPricing::class)->quote($creditAmount);
        $id = (string) Str::ulid();

        return new VerifiedTopup(
            (string) $company->getKey(),
            'EUR',
            $quote->creditAmount,
            $quote->feeAmount,
            $quote->amountBeforeTax,
            null,
            null,
            $quote->creditMinor,
            $quote->feeMinor,
            $quote->amountBeforeTaxMinor,
            null,
            null,
            (int) config('billing.topup.fee_basis_points'),
            (string) config('billing.topup.fee_policy_version'),
            null,
            'stripe_tax_pending',
            'cs_test_'.$id,
            'pi_test_'.$id,
            null,
            false,
            'topup:'.$id,
            null,
            null,
        );
    }

    protected function mediaRequest(Project $project, ApiKey $apiKey): ImageGenerationRequestRecord
    {
        return ImageGenerationRequestRecord::factory()->create([
            'project_id' => (string) $project->getKey(),
            'api_key_id' => (string) $apiKey->getKey(),
            'status' => GenerationStatus::Accepted,
        ]);
    }

    protected function mediaAttempt(
        ImageGenerationRequestRecord $request,
        ?int $micros,
        ?string $currency,
        int $attemptNumber = 1,
    ): ImageGenerationAttemptRecord {
        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $request->getKey();
        $attempt->attempt_number = $attemptNumber;
        $attempt->provider = 'replicate';
        $attempt->model = 'replicate/test/model';
        $attempt->canonical_model = 'test/model';
        $attempt->callback_token = (string) Str::uuid();
        $attempt->status = GenerationStatus::Succeeded;
        $attempt->request_payload = [];
        $attempt->effective_payload = [];
        $attempt->price_amount_micros = $micros;
        $attempt->price_currency = $currency;
        $attempt->submitted_at = now();
        $attempt->completed_at = now();
        $attempt->save();

        return $attempt;
    }
}
