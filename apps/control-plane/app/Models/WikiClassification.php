<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiClassification extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_classifications';

    protected $guarded = [];

    protected $attributes = [
        'is_new_category' => false,
    ];

    public static function prefix(): string
    {
        return 'wcl';
    }

    protected function casts(): array
    {
        return [
            'is_new_category' => 'boolean',
            'catalog_revision' => 'integer',
            'attempt' => 'integer',
        ];
    }
}
