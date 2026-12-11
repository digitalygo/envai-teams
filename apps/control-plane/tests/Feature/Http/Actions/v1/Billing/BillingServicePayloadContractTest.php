<?php

declare(strict_types=1);

use App\Http\Requests\v1\Billing\ReleaseBillingRequest;
use App\Http\Requests\v1\Billing\ReserveBillingRequest;
use App\Http\Requests\v1\Billing\SettleBillingRequest;
use App\Models\BillingReservation;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

function billingServicePayloadContract(): array
{
    $path = dirname(base_path(), 2).'/packages/contracts/billing-service-payloads.json';

    if (! is_file($path)) {
        throw new RuntimeException('The shared billing service payload contract is missing: packages/contracts/billing-service-payloads.json');
    }

    $contract = json_decode((string) file_get_contents($path), true, flags: JSON_THROW_ON_ERROR);

    if (! is_array($contract)) {
        throw new RuntimeException('The shared billing service payload contract must contain a JSON object.');
    }

    return $contract;
}

function billingServicePayloadDefinition(array $contract, string $shape): array
{
    $roots = [$contract];

    foreach (['shapes', 'shape'] as $wrapper) {
        if (isset($contract[$wrapper]) && is_array($contract[$wrapper])) {
            $roots[] = $contract[$wrapper];
        }
    }

    foreach ($roots as $root) {
        foreach ([$shape, strtolower($shape)] as $key) {
            if (! isset($root[$key])) {
                continue;
            }

            $definition = $root[$key];

            if (is_string($definition)) {
                $definition = json_decode($definition, true);
            }

            if (is_array($definition)) {
                return $definition;
            }
        }
    }

    throw new RuntimeException('The shared billing service payload contract is missing the '.$shape.' shape.');
}

function billingServicePayloadFields(array $contract, string $shape): array
{
    $definition = billingServicePayloadDefinition($contract, $shape);

    if (! array_is_list($definition)) {
        while (true) {
            $unwrapped = false;

            foreach (['body', 'request', 'request_body', 'payload', 'body_fields', 'fields', 'shape'] as $key) {
                if (isset($definition[$key]) && is_array($definition[$key])) {
                    $definition = $definition[$key];
                    $unwrapped = true;
                    break;
                }
            }

            if (! $unwrapped || array_is_list($definition)) {
                break;
            }
        }
    }

    if (array_is_list($definition)) {
        $fields = $definition;
    } elseif (isset($definition['required']) && is_array($definition['required'])) {
        $required = array_is_list($definition['required'])
            ? $definition['required']
            : array_keys($definition['required']);
        $optional = $definition['optional'] ?? $definition['optional_fields'] ?? null;
        $optional = is_array($optional)
            ? (array_is_list($optional) ? $optional : array_keys($optional))
            : [];
        $properties = isset($definition['properties']) && is_array($definition['properties'])
            ? array_keys($definition['properties'])
            : [];
        $fields = [
            ...$required,
            ...$optional,
            ...$properties,
        ];
    } elseif (isset($definition['required_fields']) && is_array($definition['required_fields'])) {
        $optional = $definition['optional_fields'] ?? null;
        $fields = [
            ...array_values($definition['required_fields']),
            ...(is_array($optional) ? array_values($optional) : []),
        ];
    } else {
        $fields = array_keys($definition);
    }

    foreach ($fields as $field) {
        if (! is_string($field) || $field === '') {
            throw new RuntimeException('The shared billing service payload contract '.$shape.' shape contains an invalid field.');
        }
    }

    $fields = array_values(array_unique($fields));
    sort($fields);

    return $fields;
}

function billingServicePayloadFor(array $fixture, array $fields, ?string $observationId = null): array
{
    $available = $fixture['payload'];

    if ($observationId !== null) {
        $available['observation_id'] = $observationId;
    }

    $missing = array_values(array_diff($fields, array_keys($available)));

    if ($missing !== []) {
        throw new RuntimeException('The shared billing service payload contract requires fixture values for: '.implode(', ', $missing));
    }

    return array_intersect_key($available, array_flip($fields));
}

function billingServiceAllowedFields(string $request): array
{
    $constant = (new ReflectionClass($request))->getReflectionConstant('ALLOWED_FIELDS');
    $allowed = $constant === false ? null : $constant->getValue();

    if (! is_array($allowed)) {
        throw new RuntimeException('The typed billing request '.$request.' does not declare its allowed fields.');
    }

    return $allowed;
}

it('matches the shared reserve, settle, and release shapes to the typed PHP requests', function (): void {
    $contract = billingServicePayloadContract();
    $shapes = [
        'Reserve' => ReserveBillingRequest::class,
        'Settle' => SettleBillingRequest::class,
        'Release' => ReleaseBillingRequest::class,
    ];

    foreach ($shapes as $shape => $request) {
        $fields = billingServicePayloadFields($contract, $shape);
        $allowed = billingServiceAllowedFields($request);

        expect(array_values(array_diff($fields, $allowed)))->toBe([]);

        foreach (['invocation_id', 'owner_token', 'project_id', 'api_key_id', 'workspace_id', 'origin_type', 'origin_id'] as $field) {
            expect($fields)->toContain($field);
        }
    }

    foreach (['Settle', 'Release'] as $shape) {
        $fields = billingServicePayloadFields($contract, $shape);

        expect($fields)->toContain('claim_token')->toContain('claim_fence');
    }
});

it('settles the original claim after parent lease expiry and key revocation and rejects missing or changed claims', function (): void {
    $contract = billingServicePayloadContract();
    $fixture = $this->billingInternalTurn();
    $reservePayload = billingServicePayloadFor($fixture, billingServicePayloadFields($contract, 'Reserve'));

    $reservationId = $this->signedBillingPost('/internal/v1/billing/reservations', $reservePayload)
        ->assertSuccessful()
        ->json('data.reservation_id');

    $settlePayload = billingServicePayloadFor($fixture, billingServicePayloadFields($contract, 'Settle'));
    expect($settlePayload)->toHaveKeys(['claim_token', 'claim_fence']);

    $fixture['api_key']->forceFill(['revoked_at' => now()])->save();
    DB::table('ai_invocations')->where('id', $fixture['invocation']->getKey())
        ->update(['lease_expires_at' => now()->subSecond()]);

    $path = '/internal/v1/billing/reservations/'.$reservationId.'/settle';
    $withoutClaim = $settlePayload;
    unset($withoutClaim['claim_token'], $withoutClaim['claim_fence']);

    $this->signedBillingPost($path, $withoutClaim)
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$settlePayload, 'claim_token' => 'claim_changed'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$settlePayload, 'claim_fence' => (int) $settlePayload['claim_fence'] + 1])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('held');

    $this->signedBillingPost($path, $settlePayload)
        ->assertSuccessful()
        ->assertJsonPath('data.reservation_id', $reservationId);
});

it('releases the original claim after parent lease expiry and key revocation and rejects missing or changed claims', function (): void {
    $contract = billingServicePayloadContract();
    $fixture = $this->billingInternalTurn();
    $reservePayload = billingServicePayloadFor($fixture, billingServicePayloadFields($contract, 'Reserve'));

    $reservationId = $this->signedBillingPost('/internal/v1/billing/reservations', $reservePayload)
        ->assertSuccessful()
        ->json('data.reservation_id');

    DB::table('ai_invocations')->where('id', $fixture['invocation']->getKey())->update([
        'status' => 'cancelled',
        'error_code' => 'provider_not_submitted',
        'finished_at' => now(),
        'lease_expires_at' => now()->subSecond(),
    ]);
    $fixture['api_key']->forceFill(['revoked_at' => now()])->save();

    $releasePayload = billingServicePayloadFor($fixture, billingServicePayloadFields($contract, 'Release'));
    expect($releasePayload)->toHaveKeys(['claim_token', 'claim_fence']);

    $path = '/internal/v1/billing/reservations/'.$reservationId.'/release';
    $withoutClaim = $releasePayload;
    unset($withoutClaim['claim_token'], $withoutClaim['claim_fence']);

    $this->signedBillingPost($path, $withoutClaim)
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$releasePayload, 'claim_token' => 'claim_changed'])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    $this->signedBillingPost($path, [...$releasePayload, 'claim_fence' => (int) $releasePayload['claim_fence'] + 1])
        ->assertStatus(409)
        ->assertJsonPath('error.code', 'billing_source_mismatch');

    expect(BillingReservation::query()->whereKey($reservationId)->value('status'))->toBe('held');

    $this->signedBillingPost($path, $releasePayload)
        ->assertSuccessful()
        ->assertJsonPath('data.reservation_id', $reservationId)
        ->assertJsonPath('data.status', 'released');
});
