<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class BillingSpendPeriod extends Model
{
    use HasPrefixedUlid;

    protected $table = 'billing_spend_periods';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'bsp';
    }

    protected function casts(): array
    {
        return [
            'starts_at' => 'immutable_datetime',
            'ends_at' => 'immutable_datetime',
            'spent_amount' => 'decimal:12',
            'reserved_amount' => 'decimal:12',
            'reset_version' => 'integer',
        ];
    }

    public function spendLimit(): BelongsTo
    {
        return $this->belongsTo(BillingSpendLimit::class, 'spend_limit_id');
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function apiKey(): BelongsTo
    {
        return $this->belongsTo(ApiKey::class);
    }
}
