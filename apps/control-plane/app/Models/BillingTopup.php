<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class BillingTopup extends Model
{
    use HasPrefixedUlid;

    public const string STATUS_PENDING = 'pending';

    public const string STATUS_QUEUED = 'queued';

    public const string STATUS_SUBMITTING = 'submitting';

    public const string STATUS_REQUIRES_ACTION = 'requires_action';

    public const string STATUS_UNKNOWN = 'unknown';

    public const string STATUS_CANCELLED = 'cancelled';

    public const string STATUS_PROCESSING = 'processing';

    public const string STATUS_PAID = 'paid';

    public const string STATUS_FAILED = 'failed';

    public const string STATUS_EXPIRED = 'expired';

    public const string STATUS_REVERSED = 'reversed';

    public const array IN_FLIGHT_STATUSES = [
        self::STATUS_QUEUED,
        self::STATUS_SUBMITTING,
        self::STATUS_PENDING,
        self::STATUS_REQUIRES_ACTION,
        self::STATUS_PROCESSING,
        self::STATUS_UNKNOWN,
    ];

    protected $table = 'billing_topups';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'btop';
    }

    public function isInFlight(): bool
    {
        return in_array((string) $this->status, self::IN_FLIGHT_STATUSES, true);
    }

    protected function casts(): array
    {
        return [
            'credit_amount' => 'decimal:12',
            'fee_amount' => 'decimal:12',
            'subtotal_amount' => 'decimal:12',
            'tax_amount' => 'decimal:12',
            'total_amount' => 'decimal:12',
            'credit_minor' => 'integer',
            'fee_minor' => 'integer',
            'subtotal_minor' => 'integer',
            'tax_minor' => 'integer',
            'total_minor' => 'integer',
            'fee_bps' => 'integer',
            'auto_recharge_config_version' => 'integer',
            'auto_recharge_threshold' => 'decimal:12',
            'stripe_livemode' => 'boolean',
            'submission_started_at' => 'immutable_datetime',
            'credited_at' => 'immutable_datetime',
            'reversed_at' => 'immutable_datetime',
        ];
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by_user_id');
    }

    public function autoRechargeSetting(): BelongsTo
    {
        return $this->belongsTo(BillingAutoRechargeSetting::class, 'auto_recharge_setting_id');
    }
}
