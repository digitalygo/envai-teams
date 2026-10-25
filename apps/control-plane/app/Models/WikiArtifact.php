<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiArtifact extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_artifacts';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'live',
    ];

    public static function prefix(): string
    {
        return 'wart';
    }

    protected function casts(): array
    {
        return [
            'revision' => 'integer',
        ];
    }
}
