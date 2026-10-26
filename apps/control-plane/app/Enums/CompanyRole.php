<?php

declare(strict_types=1);

namespace App\Enums;

enum CompanyRole: string
{
    case User = 'user';
    case Admin = 'admin';
}
