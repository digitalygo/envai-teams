<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class ChatAttachment extends ConversionSource
{
    use HasPrefixedUlid;

    protected $guarded = [];

    protected $attributes = ['lifecycle' => 'staging', 'conversion_status' => 'queued', 'metadata' => '{}'];

    public static function prefix(): string
    {
        return 'catt';
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function chat(): BelongsTo
    {
        return $this->belongsTo(Chat::class);
    }

    protected function casts(): array
    {
        return ['metadata' => 'array', 'byte_size' => 'integer', 'source_revision' => 'integer', 'withdrawn_at' => 'immutable_datetime', 'expires_at' => 'immutable_datetime', 'attached_at' => 'immutable_datetime', 'deleted_at' => 'immutable_datetime'];
    }
}
