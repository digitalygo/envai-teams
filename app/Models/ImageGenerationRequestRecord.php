<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Database\Eloquent\Model;

final class ImageGenerationRequestRecord extends Model
{
    use HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'igr';
    }

    protected $table = 'image_generation_requests';

    protected $fillable = [
        'status',
        'provider',
        'model',
        'provider_driver',
        'model_driver',
        'provider_request_id',
        'provider_job_id',
        'webhook_url',
        'callback_token',
        'request_payload',
        'effective_payload',
        'result_payload',
        'result_files',
        'error_payload',
        'submitted_at',
        'completed_at',
        'expires_at',
        'last_webhook_at',
        'last_polled_at',
        'next_poll_at',
        'price_amount_micros',
        'price_currency',
        'price_source',
        'price_breakdown',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'status' => GenerationStatus::class,
            'request_payload' => 'array',
            'effective_payload' => 'array',
            'result_payload' => 'array',
            'result_files' => 'array',
            'error_payload' => 'array',
            'submitted_at' => 'datetime',
            'completed_at' => 'datetime',
            'expires_at' => 'datetime',
            'last_webhook_at' => 'datetime',
            'last_polled_at' => 'datetime',
            'next_poll_at' => 'datetime',
            'price_breakdown' => 'array',
        ];
    }
}
