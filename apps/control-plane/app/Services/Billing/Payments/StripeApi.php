<?php

declare(strict_types=1);

namespace App\Services\Billing\Payments;

use App\Services\Billing\BillingException;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Http;

final class StripeApi
{
    public function __construct(private readonly BillingPaymentsConfig $payments) {}

    public function createCustomer(string $companyId, string $idempotencyKey): array
    {
        return $this->post('/v1/customers', [
            'description' => 'Envai company '.$companyId,
            'metadata' => [
                'company_id' => $companyId,
            ],
        ], $idempotencyKey);
    }

    public function createCheckoutSession(array $params, string $idempotencyKey): array
    {
        return $this->post('/v1/checkout/sessions', $params, $idempotencyKey);
    }

    public function retrieveCheckoutSession(string $sessionId): array
    {
        return $this->get('/v1/checkout/sessions/'.rawurlencode($sessionId));
    }

    public function retrieveSetupIntent(string $setupIntentId): array
    {
        return $this->get('/v1/setup_intents/'.rawurlencode($setupIntentId));
    }

    public function createPaymentIntent(array $params, string $idempotencyKey): array
    {
        return $this->post('/v1/payment_intents', $params, $idempotencyKey);
    }

    public function retrievePaymentIntent(string $paymentIntentId): array
    {
        return $this->get('/v1/payment_intents/'.rawurlencode($paymentIntentId));
    }

    public function createTaxCalculation(array $params, string $idempotencyKey): array
    {
        return $this->post('/v1/tax/calculations', $params, $idempotencyKey);
    }

    public function retrieveCharge(string $chargeId): array
    {
        return $this->get('/v1/charges/'.rawurlencode($chargeId));
    }

    public function retrieveRefund(string $refundId): array
    {
        return $this->get('/v1/refunds/'.rawurlencode($refundId));
    }

    public function retrieveDispute(string $disputeId): array
    {
        return $this->get('/v1/disputes/'.rawurlencode($disputeId));
    }

    private function get(string $path): array
    {
        $secret = $this->secret();

        try {
            $response = Http::withToken($secret)
                ->acceptJson()
                ->withHeaders($this->headers())
                ->withOptions(['allow_redirects' => false])
                ->timeout($this->payments->timeoutSeconds())
                ->connectTimeout($this->payments->connectTimeoutSeconds())
                ->get($this->payments->apiBase().$path);
        } catch (ConnectionException) {
            throw new BillingException('billing_stripe_unavailable', 503);
        }

        return $this->decode($response->status(), $response->json());
    }

    private function post(string $path, array $params, string $idempotencyKey): array
    {
        $secret = $this->secret();

        array_walk_recursive($params, static function (mixed &$value): void {
            if (is_bool($value)) {
                $value = $value ? 'true' : 'false';
            }
        });

        try {
            $response = Http::withToken($secret)
                ->acceptJson()
                ->asForm()
                ->withHeaders($this->headers($idempotencyKey))
                ->withOptions(['allow_redirects' => false])
                ->timeout($this->payments->timeoutSeconds())
                ->connectTimeout($this->payments->connectTimeoutSeconds())
                ->post($this->payments->apiBase().$path, $params);
        } catch (ConnectionException) {
            throw new BillingException('billing_stripe_unavailable', 503);
        }

        return $this->decode($response->status(), $response->json());
    }

    private function headers(?string $idempotencyKey = null): array
    {
        $headers = [
            'Stripe-Version' => $this->payments->apiVersion(),
        ];

        if ($idempotencyKey !== null && trim($idempotencyKey) !== '') {
            $headers['Idempotency-Key'] = $idempotencyKey;
        }

        return $headers;
    }

    private function secret(): string
    {
        $secret = config('billing.stripe.secret');

        if (! is_string($secret) || trim($secret) === '') {
            throw new BillingException('billing_payments_not_configured', 503);
        }

        return trim($secret);
    }

    private function decode(int $status, mixed $body): array
    {
        if (! is_array($body)) {
            throw new BillingException('billing_stripe_invalid_response', 502);
        }

        if ($status >= 200 && $status < 300) {
            return $body;
        }

        if ($status === 429 || $status >= 500) {
            throw new BillingException('billing_stripe_unavailable', 503);
        }

        throw new BillingException('billing_stripe_error', 409);
    }
}
