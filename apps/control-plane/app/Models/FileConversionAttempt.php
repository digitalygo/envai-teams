<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class FileConversionAttempt extends Model
{
    use HasPrefixedUlid;

    protected $table = 'file_conversion_attempts';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'prepared',
        'segment_index' => '0',
        'metadata' => '{}',
    ];

    public static function prefix(): string
    {
        return 'wca';
    }

    protected function casts(): array
    {
        return [
            'segment_index' => 'integer',
            'offset_seconds' => 'decimal:12',
            'duration_seconds' => 'decimal:12',
            'output_revision' => 'integer',
            'metadata' => 'array',
            'callback_received_at' => 'immutable_datetime',
        ];
    }
}
