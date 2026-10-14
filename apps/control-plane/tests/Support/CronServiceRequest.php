<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Services\ChatCron\CronServiceSignature;
use Carbon\CarbonImmutable;
use Illuminate\Testing\TestResponse;
use Tests\TestCase;

final class CronServiceRequest
{
    public static function call(
        TestCase $test,
        string $audience,
        string $method,
        string $path,
        array $payload,
        ?string $secret = null,
        ?CarbonImmutable $at = null,
    ): TestResponse {
        return self::callRaw($test, $audience, $method, $path, json_encode($payload, JSON_THROW_ON_ERROR), $secret, $at);
    }

    public static function callRaw(
        TestCase $test,
        string $audience,
        string $method,
        string $path,
        string $body,
        ?string $secret = null,
        ?CarbonImmutable $at = null,
        array $overrides = [],
    ): TestResponse {
        $headers = CronServiceRequestSigner::headers($audience, $method, $path, $body, $secret, $at);

        $server = ['CONTENT_TYPE' => 'application/json', 'HTTP_ACCEPT' => 'application/json'];

        foreach (array_merge($headers, $overrides) as $name => $value) {
            if ($value === null) {
                continue;
            }

            $server['HTTP_'.strtoupper(str_replace('-', '_', $name))] = $value;
        }

        return $test->call($method, $path, [], [], [], $server, $body);
    }

    public static function controlPlane(TestCase $test, string $path, array $payload): TestResponse
    {
        return self::call($test, CronServiceSignature::AUDIENCE_CONTROL_PLANE, 'POST', $path, $payload);
    }
}
