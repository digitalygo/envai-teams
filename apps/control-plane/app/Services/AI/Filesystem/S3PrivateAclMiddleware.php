<?php

declare(strict_types=1);

namespace App\Services\AI\Filesystem;

use Aws\CommandInterface;
use RuntimeException;

final class S3PrivateAclMiddleware
{
    private const ACL_COMMANDS = [
        'PutObject',
        'CreateMultipartUpload',
        'CopyObject',
    ];

    private const GRANT_PARAMETERS = [
        'GrantRead',
        'GrantWrite',
        'GrantReadACP',
        'GrantWriteACP',
        'GrantFullControl',
    ];

    public function __invoke(callable $handler): callable
    {
        return function (CommandInterface $command, mixed $request = null) use ($handler): mixed {
            $this->guard($command);

            return $handler($command, $request);
        };
    }

    private function guard(CommandInterface $command): void
    {
        if ($command->getName() === 'PutObjectAcl') {
            throw new RuntimeException('Object ACL updates are not allowed on this bucket.');
        }

        if (! in_array($command->getName(), self::ACL_COMMANDS, true)) {
            return;
        }

        foreach (self::GRANT_PARAMETERS as $parameter) {
            if ($command->offsetExists($parameter) && $command[$parameter] !== null) {
                throw new RuntimeException("Explicit {$parameter} grants are not allowed on this bucket.");
            }
        }

        if (! $command->offsetExists('ACL')) {
            return;
        }

        $acl = $command['ACL'];

        if ($acl !== null && $acl !== '' && $acl !== 'private') {
            throw new RuntimeException('Explicit non-private ACLs are not allowed on this bucket.');
        }

        unset($command['ACL']);
    }
}
