<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\UpdateAutoRechargeBillingRequest;
use App\Http\Resources\v1\Billing\AutoRechargeResource;
use App\Models\Company;
use App\Models\User;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\AutoRechargeSnapshot;
use App\Services\Billing\Payments\AutoRechargePaymentService;
use App\Services\Billing\Payments\BillingPaymentsConfig;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateAutoRechargeBillingAction
{
    use AsAction;

    public function __construct(
        private readonly BillingLedger $ledger,
        private readonly BillingPaymentsConfig $payments,
        private readonly AutoRechargePaymentService $autoRecharge,
    ) {}

    public function handle(
        Company $company,
        User $user,
        bool $enabled,
        ?string $amount,
        ?string $threshold,
        ?string $consentVersion,
    ): AutoRechargeSnapshot {
        $this->payments->assertEnabled();

        if ($enabled) {
            $this->payments->assertPaymentConfigured();
        }

        $snapshot = $this->ledger->updateAutoRecharge(
            (string) $company->getKey(),
            $enabled,
            $amount,
            $threshold,
            $consentVersion,
            $user,
        );

        if (! $enabled) {
            $this->autoRecharge->cancelQueued((string) $company->getKey());
        }

        return $snapshot;
    }

    public function asController(UpdateAutoRechargeBillingRequest $request, Company $company): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);
        $data = $request->validated();

        try {
            $snapshot = $this->handle(
                $company,
                $user,
                (bool) $data['enabled'],
                isset($data['amount']) ? (string) $data['amount'] : null,
                isset($data['threshold']) ? (string) $data['threshold'] : null,
                isset($data['consent_version']) ? (string) $data['consent_version'] : null,
            );

            return (new AutoRechargeResource($snapshot))->response($request);
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }
}
