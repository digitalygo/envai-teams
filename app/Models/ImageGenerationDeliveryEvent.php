<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use Illuminate\Database\Eloquent\Model;

final class ImageGenerationDeliveryEvent extends Model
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
            'payload' => 'array',
            'last_attempt_at' => 'datetime',
            'delivered_at' => 'datetime',
            'response_status_code' => 'integer',
        ];
    }
}
