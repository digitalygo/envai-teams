<?php

declare(strict_types=1);

namespace App\Services\AI\Enums;

enum ClientWebhookDeliveryStatus: string
{
    case Pending = 'pending';
    case Attempting = 'attempting';
    case Delivered = 'delivered';
    case Failed = 'failed';
    case GivingUp = 'giving_up';
}
