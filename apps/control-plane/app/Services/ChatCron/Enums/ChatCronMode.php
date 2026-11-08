<?php

declare(strict_types=1);

namespace App\Services\ChatCron\Enums;

enum ChatCronMode: string
{
    case SameChat = 'same_chat';
    case NewChat = 'new_chat';
}
