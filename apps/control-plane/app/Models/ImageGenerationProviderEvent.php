<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

final class ImageGenerationProviderEvent extends Model
{
    use HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'ipe';
    }

    protected $table = 'image_generation_provider_events';

    protected $fillable = [
        'request_id',
        'attempt_id',
        'provider',
        'provider_event_id',
        'provider_job_id',
        'event_kind',
        'payload_hash',
        'payload',
        'processed_at',
        'status',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'payload' => 'array',
            'processed_at' => 'datetime',
        ];
    }
}
