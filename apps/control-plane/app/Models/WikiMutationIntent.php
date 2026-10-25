<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiMutationIntent extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_mutation_intents';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'queued',
        'fence' => '0',
        'attempt_count' => '0',
        'metadata' => '{}',
    ];

    public static function prefix(): string
    {
        return 'wmut';
    }

    protected function casts(): array
    {
        return [
            'expected_revision' => 'integer',
            'fence' => 'integer',
            'lease_expires_at' => 'immutable_datetime',
            'attempt_count' => 'integer',
            'next_retry_at' => 'immutable_datetime',
            'receipt' => 'array',
            'metadata' => 'array',
        ];
    }
}
