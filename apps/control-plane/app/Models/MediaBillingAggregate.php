<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

final class MediaBillingAggregate extends Model
{
    use HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'mba';
    }

    protected $table = 'media_billing_aggregates';

    protected function casts(): array
    {
        return [
            'admission_day' => 'date:Y-m-d',
            'priced_total' => 'decimal:12',
            'priced_observations' => 'integer',
            'unknown_observations' => 'integer',
        ];
    }
}
