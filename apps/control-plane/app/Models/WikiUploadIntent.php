<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiUploadIntent extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_upload_intents';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'prepared',
    ];

    public static function prefix(): string
    {
        return 'wup';
    }

    protected function casts(): array
    {
        return [
            'byte_size' => 'integer',
        ];
    }
}
