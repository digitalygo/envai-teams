<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Media\Casts\EncryptedCallbackToken;
use App\Services\Media\Casts\EncryptedGenerationIdentifier;
use App\Services\Media\Casts\EncryptedGenerationJson;
use App\Services\Media\Casts\EncryptedGenerationString;
use App\Services\Media\Contracts\HasGenerationScope;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;

final class ImageGenerationRequestRecord extends Model implements HasGenerationScope
{
    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'igr';
    }

    protected $table = 'image_generation_requests';

    protected $hidden = [
        'idempotency_key_hash',
        'provider_request_id_lookup',
        'provider_job_id_lookup',
        'callback_token_lookup',
    ];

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
        'current_attempt_id',
        'allowed_providers',
        'routing_strategy',
        'routing_score',
        'routing_snapshot',
        'request_payload',
        'effective_payload',
        'result_payload',
        'result_files',
        'error_payload',
        'error_code',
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
        'usage',
        'cost_usd',
        'duration_ms',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'status' => GenerationStatus::class,
            'webhook_url' => EncryptedGenerationString::class,
            'callback_token' => EncryptedCallbackToken::class,
            'provider_request_id' => EncryptedGenerationIdentifier::class,
            'provider_job_id' => EncryptedGenerationIdentifier::class,
            'request_payload' => EncryptedGenerationJson::class,
            'effective_payload' => EncryptedGenerationJson::class,
            'result_payload' => EncryptedGenerationJson::class,
            'result_files' => EncryptedGenerationJson::class,
            'error_payload' => EncryptedGenerationJson::class,
            'allowed_providers' => 'array',
            'routing_snapshot' => EncryptedGenerationJson::class,
            'submitted_at' => 'datetime',
            'completed_at' => 'datetime',
            'expires_at' => 'datetime',
            'last_webhook_at' => 'datetime',
            'last_polled_at' => 'datetime',
            'next_poll_at' => 'datetime',
            'price_breakdown' => 'array',
            'usage' => 'array',
            'cost_usd' => 'decimal:8',
            'billing_contribution_amount' => 'decimal:12',
            'duration_ms' => 'integer',
            'routing_score' => 'float',
        ];
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class, 'project_id');
    }

    public function attempts(): HasMany
    {
        return $this->hasMany(ImageGenerationAttemptRecord::class, 'request_id');
    }

    public function generationScope(): string
    {
        return (string) $this->getKey();
    }

    public function providerEvents(): HasMany
    {
        return $this->hasMany(ImageGenerationProviderEvent::class, 'request_id');
    }

    public function deliveryEvents(): HasMany
    {
        return $this->hasMany(ImageGenerationDeliveryEvent::class, 'request_id');
    }

    public function uploads(): HasMany
    {
        return $this->hasMany(ImageUploadRecord::class, 'request_id');
    }

    public function storageObjects(): HasMany
    {
        return $this->hasMany(MediaStorageObject::class, 'request_id');
    }

    public function getInitialProviderAttribute(): ?string
    {
        $firstAttempt = $this->attempts()
            ->oldest('attempt_number')
            ->first();

        return $firstAttempt?->provider ?? $this->provider;
    }

    public function getRoutedAttribute(): bool
    {
        $initial = $this->initial_provider;

        if ($initial === null) {
            return false;
        }

        return $initial !== ($this->provider ?? null);
    }
}
