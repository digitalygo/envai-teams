<?php

declare(strict_types=1);

use App\Services\Billing\BillingLedger;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

function billingNoticesContract(): array
{
    $path = null;

    foreach ([
        dirname(base_path(), 2).'/packages/contracts/billing-notices.json',
        '/opt/envai/contracts/billing-notices.json',
    ] as $candidate) {
        if (is_file($candidate)) {
            $path = $candidate;
            break;
        }
    }

    if ($path === null) {
        throw new RuntimeException('The shared billing notices contract is missing: packages/contracts/billing-notices.json');
    }

    $contract = json_decode((string) file_get_contents($path), true, flags: JSON_THROW_ON_ERROR);

    if (! is_array($contract)) {
        throw new RuntimeException('The shared billing notices contract must contain a JSON object.');
    }

    return $contract;
}

it('declares exact public notice keys and allows nonnegative remaining', function (): void {
    $contract = billingNoticesContract();
    $scoped = $contract['schema']['scoped_notice'];
    $company = $contract['schema']['company_notice'];

    expect(array_keys($scoped['properties']))->toBe([
        'id',
        'type',
        'reason',
        'scope',
        'currency',
        'amount',
        'remaining',
        'reset_at',
    ])
        ->and($scoped['required'])->toBe([
            'id',
            'type',
            'reason',
            'scope',
            'currency',
            'amount',
            'remaining',
        ])
        ->and($scoped['additionalProperties'])->toBeFalse()
        ->and($scoped['properties']['remaining']['pattern'])->toBe($contract['nonnegative_decimal_pattern'])
        ->and($scoped['properties']['amount']['pattern'])->toBe($contract['nonnegative_decimal_pattern'])
        ->and(array_keys($company['properties']))->toBe(['id', 'type', 'reason', 'scope', 'currency'])
        ->and($company['additionalProperties'])->toBeFalse();
});

it('matches the shared fixture for a lowered cap denial and actual settlement', function (): void {
    $contract = billingNoticesContract();
    $fixture = $this->billingInternalTurn();
    $admin = $this->billingAdmin($fixture['company']);
    $ledger = app(BillingLedger::class);
    $projectId = (string) $fixture['project']->getKey();
    $apiKeyId = (string) $fixture['api_key']->getKey();

    $ledger->setLimit($projectId, null, '0.010', null, $admin);
    $ledger->setLimit($projectId, $apiKeyId, '0.010', null, $admin);

    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');

    $ledger->setLimit($projectId, null, '0.001', null, $admin);
    $ledger->setLimit($projectId, $apiKeyId, '0.001', null, $admin);

    expect($ledger->getLimit($projectId, null, $admin)->period?->remaining)->toBe('-0.001200000000');

    $deny = $this->signedBillingPost('/internal/v1/billing/admissions/check', [
        'project_id' => $projectId,
        'api_key_id' => $apiKeyId,
        'workspace_id' => (string) $fixture['workspace']->getKey(),
        'chat_id' => (string) $fixture['chat']->getKey(),
    ])->assertStatus($contract['http_deny']['status']);

    $denyBody = json_decode((string) $deny->getContent(), true, flags: JSON_THROW_ON_ERROR);
    $denyBody['error']['details']['notice']['id'] = $contract['http_deny']['body']['error']['details']['notice']['id'];

    expect($denyBody)->toBe($contract['http_deny']['body']);

    $observation = $this->billingObservation($fixture['invocation'], '0.002200000000', 'USD');

    $settle = $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $observation->getKey()],
    )->assertSuccessful();

    $settleBody = json_decode((string) $settle->getContent(), true, flags: JSON_THROW_ON_ERROR);
    $settleBody['data']['reservation_id'] = $contract['settle']['body']['data']['reservation_id'];

    foreach ($settleBody['data']['notices'] as $index => $notice) {
        $settleBody['data']['notices'][$index]['id'] = $contract['settle']['body']['data']['notices'][$index]['id'];
    }

    expect($settleBody)->toBe($contract['settle']['body'])
        ->and($ledger->getLimit($projectId, null, $admin)->period?->remaining)->toBe('-0.001200000000')
        ->and($ledger->getLimit($projectId, $apiKeyId, $admin)->period?->remaining)->toBe('-0.001200000000');
});

it('matches the shared company notice fixture without amounts', function (): void {
    $contract = billingNoticesContract();
    $fixture = $this->billingInternalTurn();
    DB::table('billing_wallets')->where('company_id', $fixture['company']->getKey())
        ->update(['balance_amount' => '0.002200000000']);

    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservationId = $reserve->json('data.reservation_id');
    $observation = $this->billingObservation($fixture['invocation'], '0.002200000000', 'USD');

    $settle = $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $observation->getKey()],
    )->assertSuccessful();

    $settleBody = json_decode((string) $settle->getContent(), true, flags: JSON_THROW_ON_ERROR);
    $settleBody['data']['reservation_id'] = $contract['company_settle']['body']['data']['reservation_id'];
    $settleBody['data']['notices'][0]['id'] = $contract['company_settle']['body']['data']['notices'][0]['id'];

    expect($settleBody)->toBe($contract['company_settle']['body']);
});
