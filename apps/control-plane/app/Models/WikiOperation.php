<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiOperation extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_operations';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'queued',
        'fence' => '0',
        'attempt_count' => '0',
        'phase_results' => '{}',
        'inbox_batch_size' => '25',
        'outbox_batch_size' => '10',
    ];

    public static function prefix(): string
    {
        return 'wop';
    }

    protected function casts(): array
    {
        return [
            'queue_sequence' => 'integer',
            'fence' => 'integer',
            'lease_expires_at' => 'immutable_datetime',
            'attempt_count' => 'integer',
            'next_retry_at' => 'immutable_datetime',
            'phase_results' => 'array',
            'inbox_batch_size' => 'integer',
            'outbox_batch_size' => 'integer',
            'started_at' => 'immutable_datetime',
            'finished_at' => 'immutable_datetime',
            'webhook_url' => 'encrypted',
        ];
    }
}
