<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class ChatCronOccurrence extends Model
{
    public const int MAX_DELIVERY_ATTEMPTS = 4;

    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'occ';
    }

    protected $fillable = [
        'cron_id',
        'project_id',
        'api_key_id',
        'execution_api_key_id',
        'scheduled_at',
        'prompt',
        'settings',
        'status',
        'attempts',
        'lease_token',
        'lease_expires_at',
        'retry_at',
        'destination_chat_id',
        'turn_id',
        'dispatch_mode',
        'last_error_code',
    ];

    protected function casts(): array
    {
        return [
            'scheduled_at' => 'immutable_datetime',
            'settings' => 'array',
            'status' => ChatCronOccurrenceStatus::class,
            'attempts' => 'int',
            'lease_expires_at' => 'immutable_datetime',
            'retry_at' => 'immutable_datetime',
            'dispatch_mode' => ChatCronDispatchMode::class,
        ];
    }

    public function cron(): BelongsTo
    {
        return $this->belongsTo(ChatCron::class, 'cron_id');
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function apiKey(): BelongsTo
    {
        return $this->belongsTo(ApiKey::class);
    }

    public function executionApiKey(): BelongsTo
    {
        return $this->belongsTo(ApiKey::class, 'execution_api_key_id');
    }

    public function destinationChat(): BelongsTo
    {
        return $this->belongsTo(Chat::class, 'destination_chat_id');
    }

    public function isTerminal(): bool
    {
        return $this->status->isTerminal();
    }

    public function canRetry(): bool
    {
        return $this->attempts < self::MAX_DELIVERY_ATTEMPTS;
    }
}
