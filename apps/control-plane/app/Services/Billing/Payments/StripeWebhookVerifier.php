<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Services\Billing\BillingException;
use App\Services\Billing\Payments\Data\WebhookEventData;
use Stripe\Exception\SignatureVerificationException;
use Stripe\Exception\UnexpectedValueException;
use Stripe\Webhook;

final class StripeWebhookVerifier
{
    public function __construct(private readonly BillingPaymentsConfig $config) {}

    public function verify(string $payload, ?string $signature): WebhookEventData
    {
        if (strlen($payload) > $this->config->webhookBodyLimitBytes()) {
            throw new BillingException('billing_webhook_too_large', 413);
        }

        if ($signature === null || trim($signature) === '') {
            throw new BillingException('billing_webhook_signature_missing', 400);
        }

        $this->config->assertWebhookConfigured();
        $secret = (string) config('billing.stripe.webhook_secret');

        try {
            $event = Webhook::constructEvent(
                $payload,
                $signature,
                $secret,
                $this->config->webhookToleranceSeconds(),
            );
        } catch (SignatureVerificationException) {
            throw new BillingException('billing_webhook_signature_invalid', 400);
        } catch (UnexpectedValueException) {
            throw new BillingException('billing_webhook_payload_invalid', 400);
        } catch (\Throwable) {
            throw new BillingException('billing_webhook_payload_invalid', 400);
        }

        $data = $event->toArray();
        $object = is_array($data['data']['object'] ?? null) ? $data['data']['object'] : [];
        $objectId = is_string($object['id'] ?? null) && $object['id'] !== '' ? $object['id'] : null;
        $type = is_string($data['type'] ?? null) ? $data['type'] : '';
        $id = is_string($data['id'] ?? null) ? $data['id'] : '';

        if ($id === '' || $type === '') {
            throw new BillingException('billing_webhook_payload_invalid', 400);
        }

        return new WebhookEventData(
            $id,
            $type,
            $objectId,
            ($data['livemode'] ?? false) === true,
        );
    }
}
