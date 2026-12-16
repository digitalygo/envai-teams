<?php

declare(strict_types=1);

namespace Tests\Unit\Services\Media;

use App\Services\Media\ManagedMediaObjectKey;
use App\Services\Media\MediaS3Operations;
use Aws\CommandInterface;
use Aws\Result;
use GuzzleHttp\Promise\Create;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Foundation\Testing\TestCase;
use Illuminate\Support\Facades\Storage;
use PHPUnit\Framework\Attributes\DataProvider;
use Psr\Http\Message\RequestInterface;

final class MediaS3OperationsTest extends TestCase
{
    private array $commands = [];

    public static function replies(): array
    {
        return [
            'put only' => [['@metadata' => ['statusCode' => 200]], true, false],
            'delete only' => [['@metadata' => ['statusCode' => 204]], false, true],
            'accepted' => [['@metadata' => ['statusCode' => 202]], false, false],
            'redirect' => [['@metadata' => ['statusCode' => 302]], false, false],
            'missing metadata' => [[], false, false],
            'missing status' => [['@metadata' => []], false, false],
            'string put status' => [['@metadata' => ['statusCode' => '200']], false, false],
            'string delete status' => [['@metadata' => ['statusCode' => '204']], false, false],
        ];
    }

    #[DataProvider('replies')]
    public function test_only_operation_specific_confirmations_count(array $reply, bool $put, bool $delete): void
    {
        $storage = $this->disk($reply);
        $key = ManagedMediaObjectKey::uploadPlain('fixture');
        config(['filesystems.disks.s3.bucket' => 'other-bucket', 'filesystems.disks.s3.root' => 'other-root']);

        self::assertSame($put, MediaS3Operations::putOnce($storage, $key, 'fixture'));
        self::assertSame($delete, MediaS3Operations::delete($storage, $key));
        self::assertSame([
            ['PutObject', 'fixture-bucket', 'fixture-root/'.$key, false, false],
            ['DeleteObject', 'fixture-bucket', 'fixture-root/'.$key, false, false],
        ], $this->commands);
    }

    public function test_delete_requires_a_canonical_managed_key(): void
    {
        $storage = $this->disk(['@metadata' => ['statusCode' => 204]]);
        self::assertFalse(MediaS3Operations::delete($storage, 'unmanaged/object'));
        self::assertFalse(MediaS3Operations::delete($storage, ManagedMediaObjectKey::prefix().'//object'));
        self::assertSame([], $this->commands);
    }

    public function test_delete_refuses_mismatched_adapter_and_flysystem_paths(): void
    {
        $storage = $this->disk(['@metadata' => ['statusCode' => 204]], ['prefix' => '0']);
        self::assertFalse(MediaS3Operations::delete($storage, ManagedMediaObjectKey::uploadPlain('fixture')));
        self::assertSame([], $this->commands);
    }

    private function disk(array $reply, array $overrides = []): AwsS3V3Adapter
    {
        return Storage::build($overrides + [
            'driver' => 's3',
            'key' => 'fixture',
            'secret' => 'fixture',
            'region' => 'eu-central-1',
            'bucket' => 'fixture-bucket',
            'root' => 'fixture-root',
            'visibility' => 'private',
            'retain_visibility' => false,
            'throw' => true,
            'options' => config('filesystems.disks.s3.options'),
            'handler' => function (CommandInterface $command, RequestInterface $request) use ($reply) {
                $this->commands[] = [
                    $command->getName(), $command['Bucket'], $command['Key'],
                    $command['@http']['allow_redirects'], $request->hasHeader('x-amz-acl'),
                ];

                return Create::promiseFor(new Result($reply));
            },
        ]);
    }
}
