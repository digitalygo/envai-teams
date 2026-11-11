<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Services\ChatCron\CronServiceSignature;
use Carbon\CarbonImmutable;

final class CronServiceRequestSigner
{
    public static function headers(
        string $audience,
        string $method,
        string $path,
        string $body,
        ?string $secret = null,
        ?CarbonImmutable $at = null,
    ): array {
        return (new CronServiceSignature($secret ?? CronServiceTestFixtures::SECRET))
            ->headers($audience, $method, $path, $body, $at);
    }
}
