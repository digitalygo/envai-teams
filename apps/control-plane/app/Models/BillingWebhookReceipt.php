<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class BillingWebhookReceipt extends Model
{
    use HasPrefixedUlid;

    protected $table = 'billing_webhook_receipts';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'bwr';
    }

    protected function casts(): array
    {
        return [
            'attempts' => 'integer',
            'livemode' => 'boolean',
            'received_at' => 'immutable_datetime',
            'processed_at' => 'immutable_datetime',
        ];
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function topup(): BelongsTo
    {
        return $this->belongsTo(BillingTopup::class, 'topup_id');
    }
}
