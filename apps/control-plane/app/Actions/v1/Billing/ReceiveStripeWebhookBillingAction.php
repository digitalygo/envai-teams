<?php

declare(strict_types=1);

namespace App\Actions\v1\Billing;

use App\Http\Requests\v1\Billing\ReceiveStripeWebhookBillingRequest;
use App\Services\Billing\BillingException;
use App\Services\Billing\Payments\StripeWebhookReceiver;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;

final class ReceiveStripeWebhookBillingAction
{
    use AsAction;

    public function __construct(private readonly StripeWebhookReceiver $receiver) {}

    public function handle(string $payload, ?string $signature): array
    {
        return $this->receiver->receive($payload, $signature);
    }

    public function asController(ReceiveStripeWebhookBillingRequest $request): JsonResponse
    {
        $signature = $request->header('Stripe-Signature');

        try {
            return response()->json($this->handle(
                $request->getContent(),
                is_string($signature) ? $signature : null,
            ));
        } catch (BillingException $exception) {
            return $exception->render();
        }
    }
}
