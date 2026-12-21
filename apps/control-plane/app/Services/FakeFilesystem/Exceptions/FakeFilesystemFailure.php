<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem\Exceptions;

enum FakeFilesystemFailure
{
    case NotFound;
    case Conflict;
    case InvalidPath;
    case Unavailable;
    case MalformedResponse;
    case Truncated;
    case ManagedNamespace;

    public function description(): string
    {
        return match ($this) {
            self::NotFound => 'the file or directory was not found',
            self::Conflict => 'the path conflicts with an existing file or directory',
            self::InvalidPath => 'the path is invalid',
            self::Unavailable => 'the file service is unavailable',
            self::MalformedResponse => 'the file service returned an invalid response',
            self::Truncated => 'the file is too large to read',
            self::ManagedNamespace => 'the path contains a protected managed namespace',
        };
    }
}
