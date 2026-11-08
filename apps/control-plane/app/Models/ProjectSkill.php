<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class ProjectSkill extends Model
{
    use HasFactory, HasPrefixedUlid;

    public const RESERVED_NAMES = [
        'filesystem',
        'read_wiki',
        'read_skills',
        'memory',
        'execute',
        'server_tools',
        'write_wiki',
        'create_skills',
    ];

    protected $fillable = [
        'name',
        'description',
        'content',
    ];

    public static function prefix(): string
    {
        return 'psk';
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by_user_id');
    }
}
