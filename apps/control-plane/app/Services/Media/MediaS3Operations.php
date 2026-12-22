<?php

declare(strict_types=1);

namespace App\Services\Media;

use Aws\CommandInterface;
use Aws\Middleware;
use Aws\ResultInterface;
use Illuminate\Filesystem\AwsS3V3Adapter;
use League\Flysystem\PathPrefixer;
use League\Flysystem\WhitespacePathNormalizer;
use RuntimeException;

final class MediaS3Operations
{
    public static function putOnce(AwsS3V3Adapter $storage, string $key, string $payload): bool
    {
        $bucket = $storage->getConfig()['bucket'];
        $path = $storage->path($key);
        $attempts = 0;
        $confirmed = false;
        $stored = $storage->put($key, $payload, [
            'before_upload' => static function (CommandInterface $command) use ($bucket, $path, &$attempts, &$confirmed): void {
                if ($command->getName() !== 'PutObject' || $command['Bucket'] !== $bucket || $command['Key'] !== $path) {
                    throw new RuntimeException('Unexpected media upload command.');
                }
                $command['@retries'] = 0;
                $command['@http']['allow_redirects'] = false;
                $command->getHandlerList()->appendAttempt(Middleware::tap(static function () use (&$attempts): void {
                    if (++$attempts !== 1) {
                        throw new RuntimeException('Repeated media upload attempt.');
                    }
                }));
                $command->getHandlerList()->appendAttempt(Middleware::mapResult(static function (ResultInterface $result) use (&$confirmed): ResultInterface {
                    $confirmed = ($result['@metadata']['statusCode'] ?? null) === 200;

                    return $result;
                }));
            },
        ]);

        return $stored === true && $attempts === 1 && $confirmed;
    }

    public static function delete(AwsS3V3Adapter $storage, string $key): bool
    {
        $config = $storage->getConfig();
        ManagedMediaObjectKey::assertSafePrefix();
        if (($config['read-only'] ?? false) || ! ManagedMediaObjectKey::isManaged($key)
            || (new WhitespacePathNormalizer)->normalizePath($key) !== $key) {
            return false;
        }

        $relative = empty($config['prefix']) ? $key : (new PathPrefixer($config['prefix']))->prefixPath($key);
        $path = (new PathPrefixer($config['root'] ?? ''))->prefixPath($relative);
        if ($path !== $storage->path($key)) {
            return false;
        }

        $client = $storage->getClient();
        $command = $client->getCommand('DeleteObject', [
            'Bucket' => $config['bucket'],
            'Key' => $path,
            '@http' => ['allow_redirects' => false],
        ]);
        if ($command->getName() !== 'DeleteObject' || $command['Bucket'] !== $config['bucket'] || $command['Key'] !== $path) {
            return false;
        }
        $result = $client->execute($command);

        return $result instanceof ResultInterface && ($result['@metadata']['statusCode'] ?? null) === 204;
    }
}
