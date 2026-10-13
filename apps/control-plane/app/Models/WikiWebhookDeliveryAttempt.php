<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiWebhookDeliveryAttempt extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_webhook_delivery_attempts';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'wda';
    }

    protected function casts(): array
    {
        return [
            'attempt_number' => 'integer',
            'started_at' => 'immutable_datetime',
            'finished_at' => 'immutable_datetime',
            'http_status' => 'integer',
            'next_retry_at' => 'immutable_datetime',
        ];
    }
}
