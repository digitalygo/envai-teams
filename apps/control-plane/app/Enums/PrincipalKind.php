<?php

declare(strict_types=1);

namespace App\Enums;

enum PrincipalKind: string
{
    case User = 'user';
    case ProjectKey = 'project_key';
}
