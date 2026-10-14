<?php

declare(strict_types=1);

namespace Tests\Support;

use RuntimeException;

final class CronServiceTestFixtures
{
    public const string SECRET = 'envai-cron-test-secret-0123456789abcdef';

    public static function document(): array
    {
        $contents = file_get_contents(self::path());

        if ($contents === false) {
            throw new RuntimeException('The cron service signature vector fixture is unreadable.');
        }

        $document = json_decode($contents, true, 512, JSON_THROW_ON_ERROR);

        if (! is_array($document) || ! isset($document['secret'], $document['vectors']) || ! is_array($document['vectors'])) {
            throw new RuntimeException('The cron service signature vector fixture is malformed.');
        }

        return $document;
    }

    public static function path(): string
    {
        $candidates = [
            dirname(base_path(), 2).'/packages/contracts/cron-service-signature.json',
            '/opt/envai/contracts/cron-service-signature.json',
        ];

        foreach ($candidates as $candidate) {
            if (is_file($candidate)) {
                return $candidate;
            }
        }

        throw new RuntimeException('The cron service signature vector fixture was not found.');
    }
}
