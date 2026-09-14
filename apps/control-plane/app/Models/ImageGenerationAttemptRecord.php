<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Media\Casts\EncryptedCallbackToken;
use App\Services\Media\Casts\EncryptedGenerationIdentifier;
use App\Services\Media\Casts\EncryptedGenerationJson;
use App\Services\Media\Contracts\HasGenerationScope;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class ImageGenerationAttemptRecord extends Model implements HasGenerationScope
{
    use HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'iga';
    }

    protected $table = 'image_generation_attempts';

    protected $hidden = [
        'provider_request_id_lookup',
        'provider_job_id_lookup',
        'callback_token_lookup',
    ];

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
        'error_code',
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
            'callback_token' => EncryptedCallbackToken::class,
            'provider_request_id' => EncryptedGenerationIdentifier::class,
            'provider_job_id' => EncryptedGenerationIdentifier::class,
            'attempt_number' => 'int',
            'request_payload' => EncryptedGenerationJson::class,
            'effective_payload' => EncryptedGenerationJson::class,
            'result_payload' => EncryptedGenerationJson::class,
            'result_files' => EncryptedGenerationJson::class,
            'error_payload' => EncryptedGenerationJson::class,
            'routing_snapshot' => EncryptedGenerationJson::class,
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

    public function generationScope(): string
    {
        return (string) $this->request_id;
    }
}
