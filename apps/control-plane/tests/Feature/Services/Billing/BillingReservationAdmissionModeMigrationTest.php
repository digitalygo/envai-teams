<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Services\Billing\BillingLedger;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('adds durable admission modes with narrow zero constraints and refuses unsafe rollback', function (): void {
    expect(DB::getDriverName())->toBe('pgsql');

    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $turnId = 'turn_'.Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $context = $this->billingContext($company, $project, $apiKey, $workspace, $turnId);
    $source = $this->billingSource($invocation);
    $reservation = $ledger->reserve($context, $source, '0.005');

    expect($this->billingException(fn (): mixed => $ledger->reserve($context, $source, '0'))->errorCode)
        ->toBe('billing_invalid_amount')
        ->and($this->billingException(fn (): mixed => $ledger->reserve($context, $source, '-0.005'))->errorCode)
        ->toBe('billing_invalid_amount');

    expect(array_key_exists('admission_mode', $reservation->toArray()))->toBeFalse()
        ->and(DB::table('billing_reservations')->where('id', $reservation->id)->value('admission_mode'))->toBe(BillingReservation::ADMISSION_MODE_RESERVED);

    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->id)->update(['max_amount' => '0'])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->id)->update(['max_amount' => '-0.005000000000'])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->id)->update(['admission_mode' => 'mistral_ocr_no_hold'])))
        ->toThrow(QueryException::class);

    $columns = ['id', 'company_id', 'project_id', 'api_key_id', 'source_kind', 'source_id', 'currency', 'max_amount', 'status', 'admission_mode'];
    $before = (array) DB::table('billing_reservations')->where('id', $reservation->id)->first($columns);
    $migration = require database_path('migrations/2026_11_05_000001_add_admission_mode_to_billing_reservations.php');
    $migration->down();
    $afterDown = (array) DB::table('billing_reservations')->where('id', $reservation->id)->first(array_values(array_diff($columns, ['admission_mode'])));

    expect(Schema::hasColumn('billing_reservations', 'admission_mode'))->toBeFalse()
        ->and($afterDown)->toBe(array_diff_key($before, ['admission_mode' => true]));

    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $reservation->id)->update(['max_amount' => '0'])))
        ->toThrow(QueryException::class);

    $migration->up();

    expect(Schema::hasColumn('billing_reservations', 'admission_mode'))->toBeTrue()
        ->and(DB::table('billing_reservations')->where('id', $reservation->id)->value('admission_mode'))->toBe('reserved')
        ->and(DB::table('billing_reservations')->where('id', $reservation->id)->value('max_amount'))->toBe('0.005000000000');

    $zeroInvocation = $this->billingInvocation($project, $apiKey, $workspace, 'turn_'.Str::ulid());
    $zeroId = 'bres_'.Str::ulid();
    DB::table('billing_reservations')->insert([
        'id' => $zeroId,
        'company_id' => (string) $company->getKey(),
        'project_id' => (string) $project->getKey(),
        'api_key_id' => (string) $apiKey->getKey(),
        'workspace_id' => (string) $workspace->getKey(),
        'origin_type' => 'upload',
        'origin_id' => 'wsrc_zero',
        'source_kind' => 'ai_invocation',
        'source_id' => (string) $zeroInvocation->getKey(),
        'invocation_id' => (string) $zeroInvocation->getKey(),
        'owner_token' => 'owner_zero',
        'claim_token' => 'claim_zero',
        'fence' => 1,
        'currency' => 'EUR',
        'max_amount' => '0.000000000000',
        'status' => 'held',
        'admission_mode' => 'mistral_ocr_no_hold',
        'media_aggregated_amount' => '0.000000000000',
        'idempotency_key' => 'zero:'.$zeroInvocation->getKey(),
        'held_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $zeroId)->update(['max_amount' => '0.005000000000'])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $zeroId)->update(['owner_token' => null])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $zeroId)->update(['origin_type' => 'turn'])))
        ->toThrow(QueryException::class);
    expect(fn () => DB::transaction(fn () => DB::table('billing_reservations')->where('id', $zeroId)->update(['max_amount' => '-0.005000000000'])))
        ->toThrow(QueryException::class);

    expect(fn (): mixed => $migration->down())->toThrow(RuntimeException::class);

    expect(Schema::hasColumn('billing_reservations', 'admission_mode'))->toBeTrue()
        ->and(DB::table('billing_reservations')->where('id', $zeroId)->value('max_amount'))->toBe('0.000000000000')
        ->and(DB::table('billing_reservations')->where('id', $zeroId)->value('status'))->toBe('held');
});

it('rolls back the admission migration when no reservations exist', function (): void {
    expect(DB::getDriverName())->toBe('pgsql')
        ->and(DB::table('billing_reservations')->count())->toBe(0);

    $migration = require database_path('migrations/2026_11_05_000001_add_admission_mode_to_billing_reservations.php');
    $migration->down();

    expect(Schema::hasColumn('billing_reservations', 'admission_mode'))->toBeFalse();

    $migration->up();

    expect(Schema::hasColumn('billing_reservations', 'admission_mode'))->toBeTrue();
});
