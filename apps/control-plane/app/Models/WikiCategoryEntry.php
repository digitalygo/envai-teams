<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiCategoryEntry extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_category_entries';

    protected $guarded = [];

    public static function prefix(): string
    {
        return 'wce';
    }

    protected function casts(): array
    {
        return [
            'inserted_at' => 'immutable_datetime',
        ];
    }
}
