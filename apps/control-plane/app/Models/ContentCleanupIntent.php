<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Model;

final class ContentCleanupIntent extends Model
{
    use HasPrefixedUlid;

    public const KIND_COMPANY = 'company';

    public const KIND_PROJECT = 'project';

    public const KIND_WORKSPACE = 'workspace';

    public const KIND_CHAT = 'chat';

    public const STATUS_PENDING = 'pending';

    public const STATUS_PROCESSING = 'processing';

    public const STATUS_COMPLETED = 'completed';

    public const STATUS_FAILED = 'failed';

    protected $table = 'content_cleanup_intents';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'cln';
    }

    protected function casts(): array
    {
        return [
            'attempts' => 'integer',
            'deadline_at' => 'immutable_datetime',
            'started_at' => 'immutable_datetime',
            'finished_at' => 'immutable_datetime',
        ];
    }

    public function scopeOpen(Builder $query): Builder
    {
        return $query->whereIn('status', [self::STATUS_PENDING, self::STATUS_PROCESSING, self::STATUS_FAILED]);
    }
}
