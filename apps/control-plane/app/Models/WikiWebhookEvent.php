<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiWebhookEvent extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_webhook_events';

    protected $guarded = [];

    protected $attributes = [
        'delivery_status' => 'pending',
        'attempt_count' => '0',
    ];

    public static function prefix(): string
    {
        return 'evt';
    }

    protected function casts(): array
    {
        return [
            'lease_expires_at' => 'immutable_datetime',
            'attempt_count' => 'integer',
            'next_attempt_at' => 'immutable_datetime',
            'first_attempt_at' => 'immutable_datetime',
            'delivered_at' => 'immutable_datetime',
        ];
    }
}
