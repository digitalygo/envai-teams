<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Database\Factories\ApiKeyFactory;
use Illuminate\Database\Eloquent\Casts\Attribute;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class ApiKey extends Model
{
    /** @use HasFactory<ApiKeyFactory> */
    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'key';
    }

    /**
     * @var list<string>
     */
    protected $fillable = [
        'name',
        'scopes',
        'token_hash',
        'kid',
        'expires_at',
        'revoked_at',
    ];

    /**
     * @var array<string, mixed>
     */
    protected $attributes = [
        'scopes' => '["completions:write"]',
    ];

    /**
     * @var list<string>
     */
    protected $hidden = [
        'token_hash',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'scopes' => 'array',
            'expires_at' => 'datetime',
            'revoked_at' => 'datetime',
        ];
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by_user_id');
    }

    protected function status(): Attribute
    {
        return Attribute::get(function (): string {
            if ($this->revoked_at !== null) {
                return 'revoked';
            }

            if ($this->expires_at !== null && $this->expires_at->isPast()) {
                return 'expired';
            }

            return 'active';
        });
    }
}
