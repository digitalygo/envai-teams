<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;

final class ImageUploadRecord extends Model
{
    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'upl';
    }

    protected $table = 'image_uploads';

    protected $fillable = [
        'user_id',
        'disk',
        'file_path',
        'mime_type',
        'size',
        'original_filename',
        'expires_at',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'expires_at' => 'datetime',
        ];
    }

    public function isExpired(): bool
    {
        return $this->expires_at !== null && $this->expires_at->isPast();
    }
}
