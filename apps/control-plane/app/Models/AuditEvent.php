<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class AuditEvent extends Model
{
    use HasPrefixedUlid;

    protected $fillable = [
        'actor_type',
        'actor_id',
        'company_id',
        'project_id',
        'action',
        'target_type',
        'target_id',
        'result',
        'request_id',
        'metadata',
    ];

    public static function prefix(): string
    {
        return 'aud';
    }

    protected function casts(): array
    {
        return [
            'metadata' => 'array',
            'created_at' => 'datetime',
            'updated_at' => 'datetime',
        ];
    }
}
