<?php

declare(strict_types=1);

use App\Models\BillingWallet;
use App\Services\Billing\Payments\CompanyStripeCustomer;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
});

it('creates the first customer once and persists an empty wallet', function (): void {
    $company = $this->billingCompany();
    $companyId = (string) $company->getKey();
    $requests = [];

    Http::fake([
        'api.stripe.com/v1/customers' => function (Request $request) use (&$requests) {
            $requests[] = $request;

            return Http::response(['id' => 'cus_test_first', 'object' => 'customer'], 200);
        },
    ]);

    $customers = app(CompanyStripeCustomer::class);

    expect($customers->ensure($companyId))->toBe('cus_test_first');

    $wallet = BillingWallet::query()->where('company_id', $companyId)->firstOrFail();

    expect($wallet->stripe_customer_id)->toBe('cus_test_first')
        ->and($wallet->balance_amount)->toBe('0.000000000000')
        ->and($wallet->reserved_amount)->toBe('0.000000000000')
        ->and($wallet->revision)->toBe(1)
        ->and($requests)->toHaveCount(1)
        ->and($requests[0]->method())->toBe('POST')
        ->and($requests[0]->url())->toBe('https://api.stripe.com/v1/customers')
        ->and($requests[0]->header('Idempotency-Key'))->toBe(['billing_customer:'.$companyId]);

    expect($customers->ensure($companyId))->toBe('cus_test_first')
        ->and($requests)->toHaveCount(1);
});

it('rejects an invalid customer response without creating a wallet', function (array $payload): void {
    $company = $this->billingCompany();

    Http::fake([
        'api.stripe.com/v1/customers' => Http::response($payload, 200),
    ]);

    $exception = $this->billingException(fn (): mixed => app(CompanyStripeCustomer::class)
        ->ensure((string) $company->getKey()));

    expect($exception->errorCode)->toBe('billing_stripe_invalid_response')
        ->and($exception->status)->toBe(502)
        ->and(BillingWallet::query()->count())->toBe(0);
})->with([
    'missing id' => [[]],
    'null id' => [['id' => null]],
    'empty id' => [['id' => '']],
    'non string id' => [['id' => 123]],
]);

it('matches only a stored non-empty customer identifier', function (): void {
    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company);
    $customers = app(CompanyStripeCustomer::class);

    expect($customers->matches($wallet, (string) $wallet->stripe_customer_id))->toBeTrue()
        ->and($customers->matches($wallet, null))->toBeFalse()
        ->and($customers->matches($wallet, 'cus_test_wrong'))->toBeFalse();

    $wallet->forceFill(['stripe_customer_id' => ''])->save();
    expect($customers->matches($wallet->refresh(), ''))->toBeFalse();

    $wallet->forceFill(['stripe_customer_id' => null])->save();
    expect($customers->matches($wallet->refresh(), 'cus_test_any'))->toBeFalse();
});
