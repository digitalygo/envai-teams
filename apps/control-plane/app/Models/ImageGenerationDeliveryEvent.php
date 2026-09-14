<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\Media\Casts\EncryptedGenerationJson;
use App\Services\Media\Casts\EncryptedGenerationString;
use App\Services\Media\Contracts\HasGenerationScope;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class ImageGenerationDeliveryEvent extends Model implements HasGenerationScope
{
    use HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'ide';
    }

    protected $table = 'image_generation_delivery_events';

    protected $fillable = [
        'request_id',
        'event_name',
        'target_url',
        'payload',
        'attempt_count',
        'last_attempt_at',
        'delivered_at',
        'status',
        'response_status_code',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'status' => ClientWebhookDeliveryStatus::class,
            'target_url' => EncryptedGenerationString::class,
            'payload' => EncryptedGenerationJson::class,
            'last_attempt_at' => 'datetime',
            'delivered_at' => 'datetime',
            'response_status_code' => 'integer',
        ];
    }

    public function generationScope(): string
    {
        return (string) $this->request_id;
    }

    public function request(): BelongsTo
    {
        return $this->belongsTo(ImageGenerationRequestRecord::class, 'request_id');
    }
}
