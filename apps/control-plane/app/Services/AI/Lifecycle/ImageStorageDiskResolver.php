<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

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

    public function uploadDisk(): string
    {
        return $this->resolve((string) config('envai.images.upload_disk'), 'upload');
    }

    public function artifactDisk(): string
    {
        return $this->resolve((string) config('envai.images.artifact_disk'), 'artifact');
    }

    public function privateArtifactDisk(): string
    {
        return $this->resolve((string) config('envai.images.private_artifact_disk'), 'private artifact');
    }

    public function assertConfiguredDisks(): void
    {
        $this->uploadDisk();
        $this->artifactDisk();
        $this->privateArtifactDisk();
    }

    private function resolve(string $disk, string $role): string
    {
        $disks = config('filesystems.disks');
        $configuration = is_array($disks) ? ($disks[$disk] ?? null) : null;

        if (! is_array($configuration)) {
            throw new RuntimeException("The configured image {$role} disk [{$disk}] is not defined.");
        }

        if (! app()->environment('production')) {
            return $disk;
        }

        if (($configuration['driver'] ?? null) !== 's3') {
            throw new RuntimeException("The image {$role} disk [{$disk}] must use the s3 driver in production.");
        }

        if (empty($configuration['bucket']) || empty($configuration['region'])) {
            throw new RuntimeException("The image {$role} disk [{$disk}] requires a bucket and region in production.");
        }

        if (($configuration['visibility'] ?? null) !== 'private') {
            throw new RuntimeException("The image {$role} disk [{$disk}] must use private visibility in production.");
        }

        if (($configuration['throw'] ?? null) !== true) {
            throw new RuntimeException("The image {$role} disk [{$disk}] must throw storage failures in production.");
        }

        if (($configuration['retain_visibility'] ?? null) !== false) {
            throw new RuntimeException("The image {$role} disk [{$disk}] must set retain_visibility to false in production.");
        }

        $this->assertNoAclOptions($configuration, $disk, $role);

        return $disk;
    }

    private function assertNoAclOptions(array $configuration, string $disk, string $role): void
    {
        foreach ($configuration as $key => $value) {
            if (is_string($key) && in_array(strtolower($key), self::FORBIDDEN_OPTION_KEYS, true)) {
                throw new RuntimeException("The image {$role} disk [{$disk}] must not configure ACL or grant options in production.");
            }

            if (is_array($value)) {
                $this->assertNoAclOptions($value, $disk, $role);
            }
        }
    }
}
