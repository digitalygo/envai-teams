<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class FileConversionJob extends Model
{
    use HasPrefixedUlid;

    protected $table = 'file_conversion_jobs';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'queued',
        'attempt_count' => '0',
        'fence' => '0',
        'metadata' => '{}',
    ];

    public static function prefix(): string
    {
        return 'wcv';
    }

    protected function casts(): array
    {
        return [
            'attempt_count' => 'integer',
            'lease_expires_at' => 'immutable_datetime',
            'fence' => 'integer',
            'output_revision' => 'integer',
            'metadata' => 'array',
            'next_retry_at' => 'immutable_datetime',
        ];
    }
}
