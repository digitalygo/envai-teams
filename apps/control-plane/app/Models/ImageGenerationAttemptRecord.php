<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class ImageGenerationAttemptRecord extends Model
{
    use HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'iga';
    }

    protected $table = 'image_generation_attempts';

    protected $fillable = [
        'request_id',
        'attempt_number',
        'provider',
        'model',
        'canonical_model',
        'provider_driver',
        'model_driver',
        'callback_token',
        'provider_request_id',
        'provider_job_id',
        'status',
        'request_payload',
        'effective_payload',
        'result_payload',
        'result_files',
        'error_payload',
        'submitted_at',
        'completed_at',
        'last_webhook_at',
        'last_polled_at',
        'next_poll_at',
        'latency_ms',
        'routing_score',
        'routing_snapshot',
        'superseded_at',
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
            'attempt_number' => 'int',
            'request_payload' => 'array',
            'effective_payload' => 'array',
            'result_payload' => 'array',
            'result_files' => 'array',
            'error_payload' => 'array',
            'routing_snapshot' => 'array',
            'submitted_at' => 'datetime',
            'completed_at' => 'datetime',
            'last_webhook_at' => 'datetime',
            'last_polled_at' => 'datetime',
            'next_poll_at' => 'datetime',
            'superseded_at' => 'datetime',
            'latency_ms' => 'int',
            'routing_score' => 'float',
            'price_breakdown' => 'array',
        ];
    }

    public function request(): BelongsTo
    {
        return $this->belongsTo(ImageGenerationRequestRecord::class, 'request_id');
    }
}
