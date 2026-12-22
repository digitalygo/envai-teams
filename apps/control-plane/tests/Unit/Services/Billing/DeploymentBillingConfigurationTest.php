<?php

declare(strict_types=1);

use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\Payments\BillingPaymentsConfig;
use Symfony\Component\Yaml\Yaml;

function deploymentBillingEnvironmentNames(): array
{
    return [
        'APP_URL',
        'BILLING_ENABLED',
        'BILLING_PAYMENTS_ENABLED',
        'BILLING_STRIPE_LIVEMODE',
        'BILLING_STRIPE_TAX_CODE',
        'BILLING_CHECKOUT_SUCCESS_URL',
        'BILLING_CHECKOUT_CANCEL_URL',
        'BILLING_SETUP_SUCCESS_URL',
        'BILLING_SETUP_CANCEL_URL',
        'STRIPE_SECRET',
        'STRIPE_WEBHOOK_SECRET',
        'ENVAI_BILLING_SERVICE_SECRET',
    ];
}

function withDeploymentBillingEnvironment(array $values, Closure $callback): mixed
{
    $previous = [];

    foreach (deploymentBillingEnvironmentNames() as $name) {
        $previous[$name] = [getenv($name), $_ENV[$name] ?? null, $_SERVER[$name] ?? null];
        putenv($name);
        unset($_ENV[$name], $_SERVER[$name]);
    }

    foreach ($values as $name => $value) {
        putenv($name.'='.$value);
        $_ENV[$name] = $value;
        $_SERVER[$name] = $value;
    }

    $originalBilling = config('billing');
    $originalPayments = config('billing_payments');

    try {
        $billing = require config_path('billing.php');
        $payments = require config_path('billing_payments.php');

        config()->set('billing', $billing);
        config()->set('billing_payments', $payments);

        return $callback($billing, $payments);
    } finally {
        config()->set('billing', $originalBilling);
        config()->set('billing_payments', $originalPayments);

        foreach ($previous as $name => [$putenvValue, $envValue, $serverValue]) {
            if ($putenvValue === false) {
                putenv($name);
            } else {
                putenv($name.'='.$putenvValue);
            }

            if ($envValue === null) {
                unset($_ENV[$name]);
            } else {
                $_ENV[$name] = $envValue;
            }

            if ($serverValue === null) {
                unset($_SERVER[$name]);
            } else {
                $_SERVER[$name] = $serverValue;
            }
        }
    }
}

function deploymentBillingComposePath(): string
{
    $candidates = [
        dirname(base_path(), 2).'/compose.yaml',
        '/opt/envai/compose.yaml',
    ];

    foreach ($candidates as $candidate) {
        if (is_file($candidate)) {
            return $candidate;
        }
    }

    return $candidates[0];
}

it('keeps both deployment gates off and every activation input unset by default', function (): void {
    withDeploymentBillingEnvironment([], function (array $billing, array $payments): void {
        expect($billing['enabled'])->toBeFalse()
            ->and($payments['enabled'])->toBeFalse()
            ->and($payments['stripe']['tax_code'])->toBeNull()
            ->and($payments['checkout']['success_url'])->toBeNull()
            ->and($payments['checkout']['cancel_url'])->toBeNull()
            ->and($payments['setup']['success_url'])->toBeNull()
            ->and($payments['setup']['cancel_url'])->toBeNull()
            ->and($billing['stripe']['secret'])->toBeNull()
            ->and($billing['stripe']['webhook_secret'])->toBeNull()
            ->and($billing['internal_channel']['secret'])->toBeNull()
            ->and($billing['stripe']['livemode'])->toBeFalse()
            ->and(app(BillingConfig::class)->enabled())->toBeFalse()
            ->and(app(BillingConfig::class)->paymentsConfigured())->toBeFalse()
            ->and(app(BillingPaymentsConfig::class)->enabled())->toBeFalse();
    });
});

it('activates the gates only from explicit boolean environment values and leaks nothing', function (): void {
    $previousBillingEnabled = getenv('BILLING_ENABLED');
    $previousPaymentsEnabled = getenv('BILLING_PAYMENTS_ENABLED');
    $originalBillingEnabled = config('billing.enabled');
    $originalPaymentsEnabled = config('billing_payments.enabled');

    withDeploymentBillingEnvironment([
        'BILLING_ENABLED' => 'true',
        'BILLING_PAYMENTS_ENABLED' => 'true',
    ], function (array $billing, array $payments): void {
        expect($billing['enabled'])->toBeTrue()
            ->and($payments['enabled'])->toBeTrue()
            ->and(app(BillingConfig::class)->enabled())->toBeTrue()
            ->and(app(BillingPaymentsConfig::class)->enabled())->toBeTrue();
    });

    withDeploymentBillingEnvironment([
        'BILLING_ENABLED' => 'false',
        'BILLING_PAYMENTS_ENABLED' => 'false',
    ], function (array $billing, array $payments): void {
        expect($billing['enabled'])->toBeFalse()
            ->and($payments['enabled'])->toBeFalse()
            ->and(app(BillingConfig::class)->enabled())->toBeFalse();
    });

    withDeploymentBillingEnvironment([], function (array $billing, array $payments): void {
        expect($billing['enabled'])->toBeFalse()
            ->and($payments['enabled'])->toBeFalse();
    });

    expect(getenv('BILLING_ENABLED'))->toBe($previousBillingEnabled)
        ->and(getenv('BILLING_PAYMENTS_ENABLED'))->toBe($previousPaymentsEnabled)
        ->and(config('billing.enabled'))->toBe($originalBillingEnabled)
        ->and(config('billing_payments.enabled'))->toBe($originalPaymentsEnabled);
});

it('uses the company billing route when the public URL is HTTPS and keeps explicit return overrides', function (): void {
    withDeploymentBillingEnvironment([
        'APP_URL' => 'https://teams.example.test/',
        'BILLING_ENABLED' => 'true',
        'BILLING_PAYMENTS_ENABLED' => 'true',
        'BILLING_STRIPE_TAX_CODE' => 'txcd_12345678',
        'STRIPE_SECRET' => 'sk_test_deployment',
        'STRIPE_WEBHOOK_SECRET' => 'whsec_deployment',
        'BILLING_CHECKOUT_SUCCESS_URL' => '',
        'BILLING_SETUP_CANCEL_URL' => 'https://console.example.test/{company}/billing',
    ], function (): void {
        $config = app(BillingPaymentsConfig::class);
        $url = 'https://teams.example.test/console/settings/company/billing/?company=cmp_01';

        $config->assertPaymentConfigured();
        $config->assertSetupConfigured();

        expect($config->paymentsConfigured())->toBeTrue()
            ->and($config->checkoutSuccessUrl('cmp_01'))->toBe($url)
            ->and($config->checkoutCancelUrl('cmp_01'))->toBe($url)
            ->and($config->setupSuccessUrl('cmp_01'))->toBe($url)
            ->and($config->setupCancelUrl('cmp_01'))->toBe('https://console.example.test/cmp_01/billing');
    });
});

it('does not derive payment returns from local or malformed URLs', function (string $url): void {
    withDeploymentBillingEnvironment(['APP_URL' => $url], function (array $billing, array $payments): void {
        expect($payments['checkout']['success_url'])->toBeNull()
            ->and($payments['setup']['cancel_url'])->toBeNull();
    });
})->with([
    'http://localhost',
    'https://user@teams.example.test',
    'https://teams.example.test/?destination=elsewhere',
    'https://teams.example.test/#fragment',
    '/not-absolute',
]);

it('reads the tax code and return urls only when the deployment opts in', function (): void {
    $urls = [
        'BILLING_STRIPE_TAX_CODE' => 'txcd_12345678',
        'BILLING_CHECKOUT_SUCCESS_URL' => 'https://console.test/companies/{company}/billing?topup={CHECKOUT_SESSION_ID}',
        'BILLING_CHECKOUT_CANCEL_URL' => 'https://console.test/companies/{company}/billing',
        'BILLING_SETUP_SUCCESS_URL' => 'https://console.test/companies/{company}/billing?setup={CHECKOUT_SESSION_ID}',
        'BILLING_SETUP_CANCEL_URL' => 'https://console.test/companies/{company}/billing',
    ];

    withDeploymentBillingEnvironment([
        'BILLING_ENABLED' => 'true',
        'BILLING_PAYMENTS_ENABLED' => 'true',
        ...$urls,
    ], function (array $billing, array $payments): void {
        $paymentsConfig = app(BillingPaymentsConfig::class);

        expect($payments['stripe']['tax_code'])->toBe('txcd_12345678')
            ->and($paymentsConfig->taxCode())->toBe('txcd_12345678')
            ->and($paymentsConfig->checkoutSuccessUrl('cmp_01'))->toBe('https://console.test/companies/cmp_01/billing?topup={CHECKOUT_SESSION_ID}')
            ->and($paymentsConfig->checkoutCancelUrl('cmp_01'))->toBe('https://console.test/companies/cmp_01/billing')
            ->and($paymentsConfig->setupSuccessUrl('cmp_01'))->toBe('https://console.test/companies/cmp_01/billing?setup={CHECKOUT_SESSION_ID}')
            ->and($paymentsConfig->setupCancelUrl('cmp_01'))->toBe('https://console.test/companies/cmp_01/billing')
            ->and(app(BillingConfig::class)->paymentsConfigured())->toBeFalse();
    });

    withDeploymentBillingEnvironment([
        'BILLING_ENABLED' => 'true',
        'BILLING_PAYMENTS_ENABLED' => 'true',
        ...$urls,
        'STRIPE_SECRET' => 'sk_test_deployment',
        'STRIPE_WEBHOOK_SECRET' => 'whsec_deployment',
    ], function (): void {
        expect(app(BillingConfig::class)->stripeCredentialsConfigured())->toBeTrue()
            ->and(app(BillingConfig::class)->paymentsConfigured())->toBeTrue()
            ->and(app(BillingPaymentsConfig::class)->paymentsConfigured())->toBeTrue();
    });

    withDeploymentBillingEnvironment([
        'BILLING_ENABLED' => 'true',
        'BILLING_PAYMENTS_ENABLED' => 'true',
        'BILLING_STRIPE_TAX_CODE' => '',
        'BILLING_CHECKOUT_SUCCESS_URL' => '',
        'BILLING_CHECKOUT_CANCEL_URL' => '',
        'BILLING_SETUP_SUCCESS_URL' => '',
        'BILLING_SETUP_CANCEL_URL' => '',
        'STRIPE_SECRET' => 'sk_test_deployment',
        'STRIPE_WEBHOOK_SECRET' => 'whsec_deployment',
    ], function (array $billing, array $payments): void {
        expect($payments['stripe']['tax_code'])->toBe('')
            ->and($payments['checkout']['success_url'])->toBeNull()
            ->and(app(BillingConfig::class)->paymentsConfigured())->toBeFalse();

        try {
            app(BillingPaymentsConfig::class)->taxCode();
            $this->fail('Expected billing_tax_code_not_configured');
        } catch (BillingException $exception) {
            expect($exception->errorCode)->toBe('billing_tax_code_not_configured');
        }
    });
});

it('requires explicit opt-in to stripe live mode without enabling payments', function (string $value, bool $expected): void {
    withDeploymentBillingEnvironment([
        'BILLING_STRIPE_LIVEMODE' => $value,
    ], function (array $billing) use ($expected): void {
        expect($billing['stripe']['livemode'])->toBe($expected)
            ->and(app(BillingConfig::class)->stripeLivemode())->toBe($expected)
            ->and(app(BillingPaymentsConfig::class)->enabled())->toBeFalse();
    });
})->with([
    'live' => ['true', true],
    'test' => ['false', false],
    'invalid' => ['tru', false],
]);

it('keeps live mode, fees, versions and the billing service secret meaning unchanged', function (): void {
    withDeploymentBillingEnvironment([
        'BILLING_ENABLED' => 'true',
        'BILLING_PAYMENTS_ENABLED' => 'true',
        'ENVAI_BILLING_SERVICE_SECRET' => 'shared-hmac-secret',
        'STRIPE_SECRET' => 'sk_test_existing',
        'STRIPE_WEBHOOK_SECRET' => 'whsec_existing',
    ], function (array $billing, array $payments): void {
        expect($billing['stripe']['livemode'])->toBeFalse()
            ->and($billing['stripe']['secret'])->toBe('sk_test_existing')
            ->and($billing['stripe']['webhook_secret'])->toBe('whsec_existing')
            ->and($billing['internal_channel']['secret'])->toBe('shared-hmac-secret')
            ->and($billing['internal_channel']['audience'])->toBe('envai-billing')
            ->and($billing['topup']['fee_basis_points'])->toBe(550)
            ->and($billing['topup']['fee_policy_version'])->toBe('2026-10-30')
            ->and($billing['stripe']['api_version'])->toBe('2026-09-30.endive')
            ->and($billing['auto_recharge']['minimum_amount'])->toBe('10')
            ->and($payments['version'])->toBe('2026-10-30.1')
            ->and($payments['stripe']['api_base'])->toBe('https://api.stripe.com')
            ->and($payments['stripe']['api_version'])->toBe('2026-09-30.endive')
            ->and($payments['checkout']['automatic_tax'])->toBeTrue()
            ->and($payments['checkout']['tax_id_collection'])->toBeTrue()
            ->and($payments['auto_recharge']['submission_lease_seconds'])->toBe(300)
            ->and($payments['queue'])->toBe('default')
            ->and($payments)->not->toHaveKey('internal_channel')
            ->and($payments['stripe'])->not->toHaveKey('livemode');
    });
});

it('declares the billing hooks for every laravel consumer and reuses the gateway flag', function (): void {
    $path = deploymentBillingComposePath();

    expect(is_file($path))->toBeTrue();

    $compose = Yaml::parseFile($path);
    $services = $compose['services'];

    $laravelEnvironment = [
        'BILLING_ENABLED' => '${BILLING_ENABLED:-false}',
        'BILLING_PAYMENTS_ENABLED' => '${BILLING_PAYMENTS_ENABLED:-false}',
        'BILLING_STRIPE_LIVEMODE' => '${BILLING_STRIPE_LIVEMODE:-false}',
        'BILLING_STRIPE_TAX_CODE' => '${BILLING_STRIPE_TAX_CODE:-}',
        'BILLING_CHECKOUT_SUCCESS_URL' => '${BILLING_CHECKOUT_SUCCESS_URL:-}',
        'BILLING_CHECKOUT_CANCEL_URL' => '${BILLING_CHECKOUT_CANCEL_URL:-}',
        'BILLING_SETUP_SUCCESS_URL' => '${BILLING_SETUP_SUCCESS_URL:-}',
        'BILLING_SETUP_CANCEL_URL' => '${BILLING_SETUP_CANCEL_URL:-}',
        'STRIPE_SECRET' => '${STRIPE_SECRET:-}',
        'STRIPE_WEBHOOK_SECRET' => '${STRIPE_WEBHOOK_SECRET:-}',
        'ENVAI_BILLING_SERVICE_SECRET' => '${ENVAI_BILLING_SERVICE_SECRET:-}',
    ];

    expect($services['protected-ocr-worker']['environment']['BILLING_STRIPE_LIVEMODE'] ?? null)
        ->toBe($laravelEnvironment['BILLING_STRIPE_LIVEMODE']);

    foreach (['control-plane', 'scheduler', 'queue-worker'] as $service) {
        foreach ($laravelEnvironment as $name => $expression) {
            expect($services[$service]['environment'][$name] ?? null)->toBe($expression);
        }
    }

    $gateway = $services['gateway']['environment'];

    expect($gateway['BILLING_ENABLED'] ?? null)->toBe($laravelEnvironment['BILLING_ENABLED'])
        ->and($gateway['BILLING_CONTROL_PLANE_URL'] ?? null)->toBe('${BILLING_CONTROL_PLANE_URL:-}')
        ->and($gateway['ENVAI_BILLING_SERVICE_SECRET'] ?? null)->toBe('${ENVAI_BILLING_SERVICE_SECRET:-}')
        ->and($gateway['BILLING_PAYMENTS_ENABLED'] ?? null)->toBeNull()
        ->and($gateway['BILLING_CHECKOUT_SUCCESS_URL'] ?? null)->toBeNull()
        ->and($gateway['BILLING_SETUP_SUCCESS_URL'] ?? null)->toBeNull();

    $gatewayBillingKeys = array_values(array_filter(
        array_keys($gateway),
        fn (string $name): bool => str_starts_with($name, 'BILLING_'),
    ));

    expect($gatewayBillingKeys)->toBe(['BILLING_ENABLED', 'BILLING_CONTROL_PLANE_URL']);
});
