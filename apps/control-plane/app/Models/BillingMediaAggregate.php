<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class BillingMediaAggregate extends Model
{
    use HasPrefixedUlid;

    protected $table = 'billing_media_aggregates';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'bma';
    }

    protected function casts(): array
    {
        return [
            'admission_day' => 'date:Y-m-d',
            'priced_total' => 'decimal:12',
            'held_total' => 'decimal:12',
            'priced_observations' => 'integer',
            'unknown_observations' => 'integer',
            'held_observations' => 'integer',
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
