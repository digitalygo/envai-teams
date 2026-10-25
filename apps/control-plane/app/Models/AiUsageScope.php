<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class AiUsageScope extends Model
{
    use HasPrefixedUlid;

    protected $table = 'ai_usage_scopes';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'open',
        'revision' => '1',
    ];

    public static function prefix(): string
    {
        return 'usc';
    }

    protected function casts(): array
    {
        return [
            'revision' => 'integer',
            'close_requested_at' => 'immutable_datetime',
        ];
    }
}
