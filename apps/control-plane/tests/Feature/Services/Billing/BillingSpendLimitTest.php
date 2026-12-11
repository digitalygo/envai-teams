<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\BillingSpendLimit;
use App\Models\BillingSpendPeriod;
use App\Models\CompanyMembership;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ResetSchedule;
use App\Services\Billing\FinancialPolicy;
use Carbon\CarbonImmutable;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('distinguishes a zero cap from an absent cap', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $zero = $ledger->setLimit((string) $project->getKey(), null, '0', null, $admin);
    $turnOne = 'turn_'.(string) Str::ulid();
    $first = $this->billingInvocation($project, $apiKey, $workspace, $turnOne);

    expect($zero->amount)->toBe('0.000000000000')
        ->and($this->billingException(fn (): mixed => $ledger->reserve(
            $this->billingContext($company, $project, $apiKey, $workspace, $turnOne),
            $this->billingSource($first),
            '0.005',
        ))->errorCode)->toBe('billing_project_limit_reached');

    $absent = $ledger->setLimit((string) $project->getKey(), null, null, null, $admin);
    $turnTwo = 'turn_'.(string) Str::ulid();
    $second = $this->billingInvocation($project, $apiKey, $workspace, $turnTwo);

    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnTwo),
        $this->billingSource($second),
        '0.005',
    );

    expect($absent->amount)->toBeNull()
        ->and($absent->period)->toBeNull()
        ->and($reservation->projectPeriodId)->toBeNull();
});

it('applies the project cap and the key cap together', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $ledger->setLimit((string) $project->getKey(), null, '0.005', null, $admin);
    $turnOne = 'turn_'.(string) Str::ulid();
    $first = $this->billingInvocation($project, $apiKey, $workspace, $turnOne);

    expect($this->billingException(fn (): mixed => $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnOne),
        $this->billingSource($first),
        '0.006',
    ))->errorCode)->toBe('billing_project_limit_reached');

    $ledger->setLimit((string) $project->getKey(), null, null, null, $admin);
    $ledger->setLimit((string) $project->getKey(), (string) $apiKey->getKey(), '0.005', null, $admin);
    $turnTwo = 'turn_'.(string) Str::ulid();
    $second = $this->billingInvocation($project, $apiKey, $workspace, $turnTwo);

    expect($this->billingException(fn (): mixed => $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnTwo),
        $this->billingSource($second),
        '0.006',
    ))->errorCode)->toBe('billing_api_key_limit_reached');
});

it('keeps spent when the amount changes', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $ledger->setLimit((string) $project->getKey(), null, '0.010', null, $admin);

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        $this->billingSource($invocation),
        '0.004',
    );
    $observation = $this->billingObservation($invocation, '0.004', 'USD');
    $ledger->settle($reservation->id, null, null, (string) $observation->getKey());

    $changed = $ledger->setLimit((string) $project->getKey(), null, '0.020', null, $admin);

    expect($changed->period?->spent)->toBe('0.004000000000')
        ->and($changed->period?->remaining)->toBe('0.016000000000');
});

it('lowering a cap below held spend blocks new reservations without cancelling the old one', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $ledger->setLimit((string) $project->getKey(), null, '0.010', null, $admin);

    $turnOne = 'turn_'.(string) Str::ulid();
    $first = $this->billingInvocation($project, $apiKey, $workspace, $turnOne);
    $held = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnOne),
        $this->billingSource($first),
        '0.006',
    );

    $lowered = $ledger->setLimit((string) $project->getKey(), null, '0.004', null, $admin);
    $turnTwo = 'turn_'.(string) Str::ulid();
    $second = $this->billingInvocation($project, $apiKey, $workspace, $turnTwo);

    expect($lowered->period?->reserved)->toBe('0.006000000000')
        ->and($lowered->period?->remaining)->toBe('-0.002000000000')
        ->and($held->maxAmount)->toBe('0.006000000000');

    expect($this->billingException(fn (): mixed => $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnTwo),
        $this->billingSource($second),
        '0.001',
    ))->errorCode)->toBe('billing_project_limit_reached');
});

it('keeps a late settlement in the original period', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $this->travelTo(CarbonImmutable::parse('2026-01-01 00:00:00', 'UTC'));
    $anchor = new DateTimeImmutable('2026-01-01 00:00:00', new DateTimeZone('UTC'));
    $ledger->setLimit((string) $project->getKey(), null, '0.010', new ResetSchedule('day', 1, $anchor, 'UTC'), $admin);

    $this->travelTo(CarbonImmutable::parse('2026-01-01 10:00:00', 'UTC'));
    $turnOne = 'turn_'.(string) Str::ulid();
    $first = $this->billingInvocation($project, $apiKey, $workspace, $turnOne);
    $this->billingLongLease($first);
    $firstReservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnOne),
        $this->billingSource($first),
        '0.004',
    );
    $firstObservation = $this->billingObservation($first, '0.004', 'USD');
    $ledger->settle($firstReservation->id, null, null, (string) $firstObservation->getKey());

    $turnTwo = 'turn_'.(string) Str::ulid();
    $second = $this->billingInvocation($project, $apiKey, $workspace, $turnTwo);
    $this->billingLongLease($second);
    $lateReservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnTwo),
        $this->billingSource($second),
        '0.002',
    );

    $this->travelTo(CarbonImmutable::parse('2026-01-02 12:00:00', 'UTC'));
    $turnThree = 'turn_'.(string) Str::ulid();
    $third = $this->billingInvocation($project, $apiKey, $workspace, $turnThree);
    $this->billingLongLease($third);
    $thirdReservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnThree),
        $this->billingSource($third),
        '0.003',
    );
    $thirdObservation = $this->billingObservation($third, '0.003', 'USD');
    $ledger->settle($thirdReservation->id, null, null, (string) $thirdObservation->getKey());

    $lateObservation = $this->billingObservation($second, '0.001', 'USD');
    $ledger->settle($lateReservation->id, null, null, (string) $lateObservation->getKey());

    $limit = BillingSpendLimit::query()->where('project_id', $project->getKey())->whereNull('api_key_id')->firstOrFail();
    $periods = BillingSpendPeriod::query()->where('spend_limit_id', $limit->getKey())->orderBy('starts_at')->get();

    expect($periods)->toHaveCount(2)
        ->and($periods[0]->spent_amount)->toBe('0.005000000000')
        ->and($periods[1]->spent_amount)->toBe('0.003000000000')
        ->and($ledger->getLimit((string) $project->getKey(), null, $admin)->period?->spent)->toBe('0.003000000000');
});

it('adopts a new calendar at the next boundary without clearing current spend', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $this->travelTo(CarbonImmutable::parse('2026-01-01 00:00:00', 'UTC'));
    $ledger->setLimit((string) $project->getKey(), null, '0.010', null, $admin);

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $this->billingLongLease($invocation);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        $this->billingSource($invocation),
        '0.004',
    );
    $observation = $this->billingObservation($invocation, '0.004', 'USD');
    $ledger->settle($reservation->id, null, null, (string) $observation->getKey());

    $anchor = new DateTimeImmutable('2026-01-01 00:00:00', new DateTimeZone('UTC'));
    $edited = $ledger->setLimit((string) $project->getKey(), null, '0.010', new ResetSchedule('day', 1, $anchor, 'UTC'), $admin);

    expect($edited->period?->startsAt->toIso8601String())->toBe('2026-01-01T00:00:00+00:00')
        ->and($edited->period?->endsAt->toIso8601String())->toBe('2026-01-02T00:00:00+00:00')
        ->and($edited->period?->spent)->toBe('0.004000000000');

    $this->travelTo(CarbonImmutable::parse('2026-01-02 00:30:00', 'UTC'));
    $next = $ledger->getLimit((string) $project->getKey(), null, $admin);

    expect($next->period?->startsAt->toIso8601String())->toBe('2026-01-02T00:00:00+00:00')
        ->and($next->period?->spent)->toBe('0.000000000000');
});

it('computes a 23 hour future period across the spring DST boundary', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);

    $this->travelTo(CarbonImmutable::parse('2026-03-28 12:00:00', 'UTC'));
    $anchor = new DateTimeImmutable('2026-03-28 01:30:00', new DateTimeZone('UTC'));
    $ledger->setLimit((string) $project->getKey(), null, '0.010', new ResetSchedule('day', 1, $anchor, 'Europe/Rome'), $admin);

    $this->travelTo(CarbonImmutable::parse('2026-03-29 12:00:00', 'UTC'));
    $snapshot = $ledger->getLimit((string) $project->getKey(), null, $admin);

    expect($snapshot->period?->startsAt->toIso8601String())->toBe('2026-03-29T01:30:00+00:00')
        ->and($snapshot->period?->endsAt->toIso8601String())->toBe('2026-03-30T00:30:00+00:00')
        ->and((float) (($snapshot->period?->endsAt->getTimestamp() - $snapshot->period?->startsAt->getTimestamp()) / 3600))->toBe(23.0);
});

it('lets assigned users read but not raise their project cap', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);
    $assigned = User::factory()->create();
    CompanyMembership::factory()->create([
        'company_id' => $company->getKey(),
        'user_id' => $assigned->getKey(),
        'role' => CompanyRole::User,
    ]);
    ProjectMembership::factory()->create([
        'company_id' => $company->getKey(),
        'project_id' => $project->getKey(),
        'user_id' => $assigned->getKey(),
    ]);

    $ledger = app(BillingLedger::class);
    $ledger->setLimit((string) $project->getKey(), null, '0.010', null, $admin);
    $read = $ledger->getLimit((string) $project->getKey(), null, $assigned);

    expect($read->amount)->toBe('0.010000000000')
        ->and($read->canManage)->toBeFalse()
        ->and($this->billingException(fn (): mixed => $ledger->setLimit((string) $project->getKey(), null, '0.100', null, $assigned))->errorCode)
        ->toBe('billing_limit_forbidden');

    $policy = app(FinancialPolicy::class);

    expect($policy->canViewWallet($assigned, $company))->toBeFalse()
        ->and($policy->canViewWallet($admin, $company))->toBeTrue()
        ->and($policy->canViewProjectLimit($assigned, $project))->toBeTrue();
});

it('lets a super admin manage any company cap', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);
    $superAdmin = User::factory()->superAdmin()->create();
    $ledger = app(BillingLedger::class);

    $snapshot = $ledger->setLimit((string) $project->getKey(), null, '0.020', null, $superAdmin);

    expect($snapshot->amount)->toBe('0.020000000000')
        ->and($snapshot->canManage)->toBeTrue();
});
