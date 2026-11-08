<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class BillingTransaction extends Model
{
    use HasPrefixedUlid;

    protected $table = 'billing_transactions';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'btxn';
    }

    protected function casts(): array
    {
        return [
            'amount' => 'decimal:12',
            'source_amount' => 'decimal:12',
            'wallet_revision' => 'integer',
            'occurred_at' => 'immutable_datetime',
        ];
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function wallet(): BelongsTo
    {
        return $this->belongsTo(BillingWallet::class, 'wallet_id');
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function apiKey(): BelongsTo
    {
        return $this->belongsTo(ApiKey::class);
    }

    public function reservation(): BelongsTo
    {
        return $this->belongsTo(BillingReservation::class, 'reservation_id');
    }

    public function topup(): BelongsTo
    {
        return $this->belongsTo(BillingTopup::class, 'billing_topup_id');
    }

    public function usageCostObservation(): BelongsTo
    {
        return $this->belongsTo(UsageCostObservation::class, 'usage_cost_observation_id');
    }
}
