<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Illuminate\Database\Eloquent\Model;

class WikiSource extends Model
{
    use HasPrefixedUlid;

    protected $table = 'wiki_sources';

    protected $guarded = [];

    protected $attributes = [
        'lifecycle' => 'uploaded',
        'source_revision' => '1',
        'conversion_status' => 'queued',
        'indexing_status' => 'pending_conversion',
        'metadata' => '{}',
    ];

    public static function prefix(): string
    {
        return 'wsrc';
    }

    protected function casts(): array
    {
        return [
            'byte_size' => 'integer',
            'source_revision' => 'integer',
            'ffs_revision' => 'integer',
            'withdrawn_at' => 'immutable_datetime',
            'deleted_at' => 'immutable_datetime',
            'original_deleted_at' => 'immutable_datetime',
            'markdown_deleted_at' => 'immutable_datetime',
            'metadata' => 'array',
        ];
    }
}
