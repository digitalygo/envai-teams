<?php

declare(strict_types=1);

namespace App\Services\Media\Casts;

final class EncryptedCallbackToken extends EncryptedGenerationIdentifier
{
    protected function emptyValue(): ?string
    {
        return '';
    }
}
