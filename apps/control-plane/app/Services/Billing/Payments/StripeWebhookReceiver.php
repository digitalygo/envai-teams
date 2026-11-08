<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Jobs\ProcessStripeWebhookJob;
use App\Models\BillingWebhookReceipt;
use App\Services\Billing\BillingException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class StripeWebhookReceiver
{
    public function __construct(
        private readonly StripeWebhookVerifier $verifier,
        private readonly BillingPaymentsConfig $payments,
    ) {}

    public function receive(string $payload, ?string $signature): array
    {
        $event = $this->verifier->verify($payload, $signature);
        $payloadHash = hash('sha256', $payload);

        $receipt = DB::transaction(function () use ($event, $payloadHash): BillingWebhookReceipt {
            $existing = BillingWebhookReceipt::query()->where('event_id', $event->id)->first();

            if ($existing !== null) {
                if (! hash_equals((string) $existing->payload_hash, $payloadHash)) {
                    throw new BillingException('billing_webhook_replay_conflict', 409);
                }

                return $existing;
            }

            $now = now();

            DB::table('billing_webhook_receipts')->insertOrIgnore([
                'id' => 'bwr_'.(string) Str::ulid(),
                'event_id' => $event->id,
                'event_type' => $event->type,
                'object_id' => $event->objectId,
                'payload_hash' => $payloadHash,
                'state' => 'received',
                'company_id' => null,
                'topup_id' => null,
                'livemode' => $event->livemode,
                'attempts' => 0,
                'last_error_code' => null,
                'received_at' => $now,
                'processed_at' => null,
                'created_at' => $now,
                'updated_at' => $now,
            ]);

            $receipt = BillingWebhookReceipt::query()->where('event_id', $event->id)->first();

            if ($receipt === null) {
                throw new BillingException('billing_webhook_inbox_failed', 503);
            }

            if (! hash_equals((string) $receipt->payload_hash, $payloadHash)) {
                throw new BillingException('billing_webhook_replay_conflict', 409);
            }

            return $receipt;
        });

        if ((string) $receipt->state === 'received') {
            ProcessStripeWebhookJob::dispatch((string) $receipt->getKey())
                ->onQueue($this->payments->queue());
        }

        return ['status' => 'ok'];
    }
}
