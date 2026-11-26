<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class BillingAutoRechargeSetting extends Model
{
    use HasPrefixedUlid;

    public const string STATE_DISABLED = 'disabled';

    public const string STATE_IDLE = 'idle';

    public const string STATE_ARMED = 'armed';

    public const string STATE_SUBMITTING = 'submitting';

    public const string STATE_PENDING = 'pending';

    public const string STATE_UNKNOWN = 'unknown';

    protected $table = 'billing_auto_recharge_settings';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'bar';
    }

    protected function casts(): array
    {
        return [
            'enabled' => 'boolean',
            'amount' => 'decimal:12',
            'threshold' => 'decimal:12',
            'armed' => 'boolean',
            'config_version' => 'integer',
            'episode_opened_at' => 'immutable_datetime',
            'episode_closed_at' => 'immutable_datetime',
            'armed_at' => 'immutable_datetime',
            'consent_at' => 'immutable_datetime',
        ];
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function updatedBy(): BelongsTo
    {
        return $this->belongsTo(User::class, 'updated_by_user_id');
    }
}
