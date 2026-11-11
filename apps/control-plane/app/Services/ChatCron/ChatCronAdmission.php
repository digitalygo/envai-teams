<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Models\ChatCronOccurrence;

final readonly class ChatCronAdmission
{
    public function __construct(
        public ChatCronOccurrence $occurrence,
        public bool $firstAdmission,
    ) {}

    public function outcome(): string
    {
        return $this->firstAdmission ? 'admitted' : 'already_admitted';
    }
}
