<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class AiInvocation extends Model
{
    use HasPrefixedUlid;

    protected $table = 'ai_invocations';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'prepared',
        'usage' => '{}',
        'metadata' => '{}',
        'revision' => '1',
    ];

    public static function prefix(): string
    {
        return 'ainv';
    }

    protected function casts(): array
    {
        return [
            'usage' => 'array',
            'metadata' => 'array',
            'started_at' => 'immutable_datetime',
            'lease_expires_at' => 'immutable_datetime',
            'finished_at' => 'immutable_datetime',
            'revision' => 'integer',
        ];
    }
}
