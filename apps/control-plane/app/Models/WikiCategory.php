<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiCategory extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_categories';

    protected $guarded = [];

    protected $attributes = [
        'revision' => '1',
    ];

    public static function prefix(): string
    {
        return 'wcat';
    }

    protected function casts(): array
    {
        return [
            'revision' => 'integer',
        ];
    }
}
