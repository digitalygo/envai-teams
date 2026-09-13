<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Services\Media\ManagedMediaObjectKey;
use RuntimeException;

final class ImageStorageDiskResolver
{
    private const FORBIDDEN_OPTION_KEYS = [
        'acl',
        'grantread',
        'grantwrite',
        'grantreadacp',
        'grantwriteacp',
        'grantfullcontrol',
    ];

    public function disk(): string
    {
        $disk = config('filesystems.default');

        if (! is_string($disk) || $disk === '') {
            throw new RuntimeException('The default filesystem disk is not configured.');
        }

        $configuration = config("filesystems.disks.{$disk}");

        if (! is_array($configuration)) {
            throw new RuntimeException("The default filesystem disk [{$disk}] is not defined.");
        }

        if (! app()->environment('production')) {
            return $disk;
        }

        if (($configuration['driver'] ?? null) !== 's3') {
            throw new RuntimeException("The default filesystem disk [{$disk}] must use the s3 driver in production.");
        }

        if (empty($configuration['bucket']) || empty($configuration['region'])) {
            throw new RuntimeException("The default filesystem disk [{$disk}] requires a bucket and region in production.");
        }

        if (($configuration['visibility'] ?? null) !== 'private') {
            throw new RuntimeException("The default filesystem disk [{$disk}] must use private visibility in production.");
        }

        if (($configuration['throw'] ?? null) !== true) {
            throw new RuntimeException("The default filesystem disk [{$disk}] must throw storage failures in production.");
        }

        if (($configuration['retain_visibility'] ?? null) !== false) {
            throw new RuntimeException("The default filesystem disk [{$disk}] must set retain_visibility to false in production.");
        }

        $this->assertNoAclOptions($configuration, $disk);
        $this->assertMultipartThreshold($configuration, $disk);

        return $disk;
    }

    public function assertConfigured(): void
    {
        $this->disk();
        ManagedMediaObjectKey::assertSafePrefix();
    }

    private function assertMultipartThreshold(array $configuration, string $disk): void
    {
        $options = $configuration['options'] ?? null;
        $threshold = is_array($options) ? ($options['mup_threshold'] ?? null) : null;
        $maxObjectBytes = (int) config('envai.media.max_object_bytes');

        if (! is_int($threshold) || $threshold <= $maxObjectBytes) {
            throw new RuntimeException("The default filesystem disk [{$disk}] must set options.mup_threshold above the media object maximum in production.");
        }
    }

    private function assertNoAclOptions(array $configuration, string $disk): void
    {
        foreach ($configuration as $key => $value) {
            if (is_string($key) && in_array(strtolower($key), self::FORBIDDEN_OPTION_KEYS, true)) {
                throw new RuntimeException("The default filesystem disk [{$disk}] must not configure ACL or grant options in production.");
            }

            if (is_array($value)) {
                $this->assertNoAclOptions($value, $disk);
            }
        }
    }
}
