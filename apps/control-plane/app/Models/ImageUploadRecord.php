<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\Media\MediaClock;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Support\Carbon;

final class ImageUploadRecord extends Model
{
    use HasFactory, HasPrefixedUlid;

    public const STATUS_UPLOADING = 'uploading';

    public const STATUS_READY = 'ready';

    public static function prefix(): string
    {
        return 'upl';
    }

    protected $table = 'image_uploads';

    protected $fillable = [
        'user_id',
        'request_id',
        'disk',
        'file_path',
        'mime_type',
        'size',
        'original_filename',
        'expires_at',
        'bound_at',
        'status',
        'encryption_envelope',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'expires_at' => 'datetime',
            'bound_at' => 'datetime',
            'encryption_envelope' => 'array',
        ];
    }

    public function request(): BelongsTo
    {
        return $this->belongsTo(ImageGenerationRequestRecord::class, 'request_id');
    }

    public function isExpired(): bool
    {
        return ! app(MediaClock::class)->isActive($this->effectiveExpiresAt());
    }

    public function effectiveExpiresAt(): ?Carbon
    {
        if ($this->request_id !== null) {
            $request = $this->relationLoaded('request') ? $this->getRelation('request') : $this->request()->first();

            return $request?->expires_at;
        }

        return $this->expires_at;
    }

    public function isReady(): bool
    {
        return $this->status === self::STATUS_READY;
    }

    public function isBound(): bool
    {
        return $this->request_id !== null;
    }
}
