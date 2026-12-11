<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\Relations\HasOne;

final class BillingWallet extends Model
{
    use HasPrefixedUlid;

    public const string FINANCIAL_STATE_NORMAL = 'normal';

    public const string FINANCIAL_STATE_REVIEW_REQUIRED = 'review_required';

    protected $table = 'billing_wallets';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'bwal';
    }

    protected function casts(): array
    {
        return [
            'balance_amount' => 'decimal:12',
            'reserved_amount' => 'decimal:12',
            'revision' => 'integer',
            'payment_method_configured_at' => 'immutable_datetime',
        ];
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function transactions(): HasMany
    {
        return $this->hasMany(BillingTransaction::class, 'wallet_id');
    }

    public function autoRechargeSetting(): HasOne
    {
        return $this->hasOne(BillingAutoRechargeSetting::class, 'company_id', 'company_id');
    }
}
