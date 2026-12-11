<?php

declare(strict_types=1);

namespace App\Services\ChatCron\Enums;

enum ChatCronDispatchMode: string
{
    case TurnStarted = 'turn_started';
    case TurnInjected = 'turn_injected';
}
