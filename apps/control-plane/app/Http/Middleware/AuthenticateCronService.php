<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Exceptions\CronApiException;
use App\Services\ChatCron\CronServiceSignature;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

final class AuthenticateCronService
{
    public function __construct(
        private readonly CronServiceSignature $signature,
    ) {}

    public function handle(Request $request, Closure $next): Response
    {
        if (! $this->signature->configured()) {
            throw CronApiException::serviceUnavailable();
        }

        if ($request->getQueryString() !== null) {
            throw CronApiException::invalidRequest();
        }

        $body = $request->getContent();

        if (strlen($body) > (int) config('envai.crons.body_limit_bytes')) {
            throw CronApiException::payloadTooLarge();
        }

        $this->signature->verify(
            expectedAudience: CronServiceSignature::AUDIENCE_CONTROL_PLANE,
            method: $request->getMethod(),
            path: $this->rawPath($request),
            body: $body,
            audience: $request->header(CronServiceSignature::HEADER_AUDIENCE),
            timestamp: $request->header(CronServiceSignature::HEADER_TIMESTAMP),
            nonce: $request->header(CronServiceSignature::HEADER_NONCE),
            signature: $request->header(CronServiceSignature::HEADER_SIGNATURE),
        );

        return $next($request);
    }

    private function rawPath(Request $request): string
    {
        $uri = (string) $request->server->get('REQUEST_URI');

        return explode('?', $uri, 2)[0];
    }
}
