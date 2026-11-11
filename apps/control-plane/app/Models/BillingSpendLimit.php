<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;

final class BillingSpendLimit extends Model
{
    use HasPrefixedUlid;

    protected $table = 'billing_spend_limits';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'bsl';
    }

    protected function casts(): array
    {
        return [
            'amount' => 'decimal:12',
            'reset_every' => 'integer',
            'reset_anchor_at' => 'immutable_datetime',
            'activated_at' => 'immutable_datetime',
            'deactivated_at' => 'immutable_datetime',
            'revision' => 'integer',
        ];
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function apiKey(): BelongsTo
    {
        return $this->belongsTo(ApiKey::class);
    }

    public function periods(): HasMany
    {
        return $this->hasMany(BillingSpendPeriod::class, 'spend_limit_id');
    }
}
