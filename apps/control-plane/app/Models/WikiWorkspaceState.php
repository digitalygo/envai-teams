<?php

declare(strict_types=1);

namespace App\Models;

use Illuminate\Database\Eloquent\Model;

class WikiWorkspaceState extends Model
{
    protected $primaryKey = 'workspace_id';

    public $incrementing = false;

    protected $keyType = 'string';

    protected $table = 'wiki_workspace_state';

    protected $guarded = [];

    protected $attributes = [
        'catalog_revision' => '0',
        'next_queue_sequence' => '0',
    ];

    protected function casts(): array
    {
        return [
            'catalog_revision' => 'integer',
            'next_queue_sequence' => 'integer',
        ];
    }
}
