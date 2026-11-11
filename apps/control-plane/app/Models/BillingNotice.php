<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class BillingNotice extends Model
{
    use HasPrefixedUlid;

    protected $table = 'billing_notices';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'evt';
    }

    protected function casts(): array
    {
        return [
            'public_data' => 'array',
            'wallet_revision' => 'integer',
            'dispatched_at' => 'immutable_datetime',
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
}
