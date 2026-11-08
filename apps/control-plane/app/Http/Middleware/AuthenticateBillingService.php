<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\Internal\BillingInternalSignature;
use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Schema;
use Symfony\Component\HttpFoundation\Response;

final class AuthenticateBillingService
{
    public function __construct(
        private readonly BillingConfig $config,
        private readonly BillingInternalSignature $signature,
    ) {}

    public function handle(Request $request, Closure $next): Response
    {
        $path = $this->rawPath($request);
        $isExistingWorkFinalization = preg_match('#^/internal/v1/billing/reservations/[^/]+/(settle|release)$#D', $path) === 1;

        if ((! $this->config->enabled() && ! $isExistingWorkFinalization) || ! $this->signature->configured()) {
            throw new BillingException('billing_service_unavailable', 503);
        }

        if ($request->getQueryString() !== null) {
            throw new BillingException('billing_internal_request_invalid', 400);
        }

        if (! $request->isJson()) {
            throw new BillingException('billing_internal_json_required', 415);
        }

        $body = $request->getContent();

        if (strlen($body) > (int) config('billing.internal_channel.body_limit_bytes', 131072)) {
            throw new BillingException('billing_payload_too_large', 413);
        }

        $this->signature->verify(
            method: $request->getMethod(),
            path: $path,
            body: $body,
            audience: $request->header(BillingInternalSignature::HEADER_AUDIENCE),
            timestamp: $request->header(BillingInternalSignature::HEADER_TIMESTAMP),
            nonce: $request->header(BillingInternalSignature::HEADER_NONCE),
            signature: $request->header(BillingInternalSignature::HEADER_SIGNATURE),
        );

        if (! Schema::hasTable('billing_reservations')) {
            throw new BillingException('billing_service_unavailable', 503);
        }

        return $next($request);
    }

    private function rawPath(Request $request): string
    {
        $uri = (string) $request->server->get('REQUEST_URI');

        return explode('?', $uri, 2)[0];
    }
}
