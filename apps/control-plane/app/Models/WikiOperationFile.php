<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiOperationFile extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_operation_files';

    protected $guarded = [];

    protected $attributes = [
        'status' => 'pending',
    ];

    public static function prefix(): string
    {
        return 'wof';
    }

    protected function casts(): array
    {
        return [
            'ordinal' => 'integer',
            'batch_index' => 'integer',
            'source_revision' => 'integer',
            'source_summary' => 'array',
            'cleaning_confirmed_at' => 'immutable_datetime',
        ];
    }
}
