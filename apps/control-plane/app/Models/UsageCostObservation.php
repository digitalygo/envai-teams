<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class UsageCostObservation extends Model
{
    use HasPrefixedUlid;

    protected $table = 'usage_cost_observations';

    protected $guarded = [];

    protected $attributes = [
        'units' => '{}',
        'formula' => '{}',
    ];

    public static function prefix(): string
    {
        return 'ucob';
    }

    protected function casts(): array
    {
        return [
            'amount' => 'decimal:12',
            'units' => 'array',
            'formula' => 'array',
            'observed_at' => 'immutable_datetime',
        ];
    }
}
