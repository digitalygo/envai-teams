<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

final class MediaStorageObject extends Model
{
    use HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'mso';
    }

    protected $table = 'media_storage_objects';

    protected $hidden = ['send_state'];

    protected $fillable = [
        'object_kind',
        'scope_id',
        'request_id',
        'disk',
        'object_key',
        'delete_state',
        'write_token',
        'write_expires_at',
        'reclaim_token',
        'reclaim_expires_at',
        'written_at',
        'delete_attempts',
        'last_attempt_at',
        'next_attempt_at',
        'last_error_code',
    ];

    protected function casts(): array
    {
        return [
            'written_at' => 'datetime',
            'write_expires_at' => 'datetime',
            'reclaim_expires_at' => 'datetime',
            'delete_attempts' => 'integer',
            'last_attempt_at' => 'datetime',
            'next_attempt_at' => 'datetime',
        ];
    }
}
