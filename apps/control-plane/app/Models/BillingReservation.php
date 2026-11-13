<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class BillingReservation extends Model
{
    use HasPrefixedUlid;

    public const string SOURCE_AI_INVOCATION = 'ai_invocation';

    public const string SOURCE_MEDIA_GENERATION = 'media_generation';

    public const string STATUS_HELD = 'held';

    public const string STATUS_SETTLED = 'settled';

    public const string STATUS_UNKNOWN = 'unknown';

    public const string STATUS_RELEASED = 'released';

    public const string ADMISSION_MODE_RESERVED = 'reserved';

    public const string ADMISSION_MODE_MISTRAL_OCR_NO_HOLD = 'mistral_ocr_no_hold';

    protected $table = 'billing_reservations';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'bres';
    }

    protected function casts(): array
    {
        return [
            'fence' => 'integer',
            'max_amount' => 'decimal:12',
            'settled_amount' => 'decimal:12',
            'source_amount' => 'decimal:12',
            'media_aggregated_amount' => 'decimal:12',
            'media_admission_day' => 'date:Y-m-d',
            'held_at' => 'immutable_datetime',
            'settled_at' => 'immutable_datetime',
            'unknown_at' => 'immutable_datetime',
            'released_at' => 'immutable_datetime',
        ];
    }

    public function company(): BelongsTo
    {
        return $this->belongsTo(Company::class);
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function apiKey(): BelongsTo
    {
        return $this->belongsTo(ApiKey::class);
    }

    public function invocation(): BelongsTo
    {
        return $this->belongsTo(AiInvocation::class, 'invocation_id');
    }

    public function imageGenerationRequest(): BelongsTo
    {
        return $this->belongsTo(ImageGenerationRequestRecord::class, 'image_generation_request_id');
    }

    public function projectPeriod(): BelongsTo
    {
        return $this->belongsTo(BillingSpendPeriod::class, 'project_period_id');
    }

    public function apiKeyPeriod(): BelongsTo
    {
        return $this->belongsTo(BillingSpendPeriod::class, 'api_key_period_id');
    }
}
