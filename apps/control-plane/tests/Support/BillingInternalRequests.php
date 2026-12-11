<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Services\Billing\Internal\BillingInternalSignature;
use Illuminate\Testing\TestResponse;

trait BillingInternalRequests
{
    protected function signedBillingPost(string $path, array $payload, array $headerOverrides = []): TestResponse
    {
        config()->set('billing.internal_channel.secret', str_repeat('b', 48));
        config()->set('cache.default', 'array');

        $body = json_encode($payload, JSON_THROW_ON_ERROR);
        $headers = app(BillingInternalSignature::class)->headers('POST', $path, $body);
        $headers = array_merge($headers, $headerOverrides);
        $server = [
            'CONTENT_TYPE' => 'application/json',
            'HTTP_ACCEPT' => 'application/json',
        ];

        foreach ($headers as $name => $value) {
            $server['HTTP_'.str_replace('-', '_', strtoupper($name))] = $value;
        }

        return $this->call('POST', $path, [], [], [], $server, $body);
    }
}
