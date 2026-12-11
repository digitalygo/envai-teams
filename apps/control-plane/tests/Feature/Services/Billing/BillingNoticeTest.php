<?php

declare(strict_types=1);

use App\Models\BillingNotice;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\NoticeRequest;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('records a durable limit notice with sanitized public data and wallet revision', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '100.00'));

    $request = new NoticeRequest(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        null,
        null,
        'billing.limit_reached',
        'project_limit_reached',
        'project',
        'dedupe:limit:1',
        [
            'scope' => 'project',
            'currency' => 'EUR',
            'reset_at' => null,
            'amount' => '100.000000000000',
            'remaining' => '0.000000000000',
            'internal_secret' => 'must-not-persist',
        ],
    );

    $notice = app(BillingLedger::class)->recordNotice($request);
    $duplicate = app(BillingLedger::class)->recordNotice($request);

    expect($notice->eventId)->toStartWith('evt_')
        ->and($notice->status)->toBe('pending')
        ->and($notice->walletRevision)->toBe(2)
        ->and($notice->publicData)->toHaveKeys(['scope', 'currency', 'reset_at', 'amount', 'remaining'])
        ->and($notice->publicData)->not->toHaveKey('internal_secret')
        ->and($duplicate->eventId)->toBe($notice->eventId)
        ->and(BillingNotice::query()->count())->toBe(1);
});

it('does not persist amounts for a company credit exhaustion notice', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);

    $notice = app(BillingLedger::class)->recordNotice(new NoticeRequest(
        (string) $company->getKey(),
        (string) $project->getKey(),
        null,
        null,
        null,
        'billing.credit_exhausted',
        'credit_insufficient_for_next_step',
        'company',
        'dedupe:credit:1',
        ['scope' => 'company', 'amount' => '1.000000000000', 'remaining' => '0.000000000000'],
    ));

    expect($notice->publicData)->toBe(['scope' => 'company'])
        ->and($notice->walletRevision)->toBe(0);
});

it('marks notices dispatched or failed without changing the decision payload', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);

    $first = $ledger->recordNotice(new NoticeRequest(
        (string) $company->getKey(),
        (string) $project->getKey(),
        null,
        null,
        'turn_1',
        'billing.limit_reached',
        'project_limit_reached',
        'project',
        'dedupe:limit:2',
    ));
    $second = $ledger->recordNotice(new NoticeRequest(
        (string) $company->getKey(),
        (string) $project->getKey(),
        null,
        null,
        null,
        'billing.limit_reached',
        'project_limit_reached',
        'project',
        'dedupe:limit:3',
    ));

    $dispatched = $ledger->markNoticeDispatched($first->eventId);
    $failed = $ledger->markNoticeFailed($second->eventId, 'event_transport_failed');

    expect($dispatched->status)->toBe('dispatched')
        ->and($dispatched->dispatchedAt)->not->toBeNull()
        ->and($failed->status)->toBe('failed')
        ->and(BillingNotice::query()->whereKey($second->eventId)->value('last_error_code'))->toBe('event_transport_failed');
});
