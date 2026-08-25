<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Database\Factories\SigningKeyFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;

class SigningKey extends Model
{
    /** @use HasFactory<SigningKeyFactory> */
    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'sig';
    }

    /**
     * @var list<string>
     */
    protected $fillable = [
        'algorithm',
        'public_key',
        'private_key',
        'execution_private_key_envelope',
        'is_active',
        'activated_at',
    ];

    /**
     * @var list<string>
     */
    protected $hidden = [
        'private_key',
        'execution_private_key_envelope',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'is_active' => 'boolean',
            'activated_at' => 'datetime',
        ];
    }
}
