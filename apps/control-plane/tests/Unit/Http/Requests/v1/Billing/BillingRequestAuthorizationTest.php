<?php

declare(strict_types=1);

use App\Auth\ProjectKeyPrincipal;
use App\Http\Requests\v1\Billing\GetApiKeySpendLimitBillingRequest;
use App\Http\Requests\v1\Billing\GetWalletBillingRequest;
use Illuminate\Contracts\Auth\Authenticatable;

it('denies wallet access to non-user principals', function (?Authenticatable $principal): void {
    $request = new GetWalletBillingRequest;
    $request->setUserResolver(static fn (): ?Authenticatable => $principal);

    expect($request->authorize())->toBeFalse();
})->with([
    'missing principal' => [null],
    'project key principal' => [new ProjectKeyPrincipal('prj_billing', 'key_billing')],
]);

it('denies api key spend limit access to non-user principals', function (?Authenticatable $principal): void {
    $request = new GetApiKeySpendLimitBillingRequest;
    $request->setUserResolver(static fn (): ?Authenticatable => $principal);

    expect($request->authorize())->toBeFalse();
})->with([
    'missing principal' => [null],
    'project key principal' => [new ProjectKeyPrincipal('prj_billing', 'key_billing')],
]);
