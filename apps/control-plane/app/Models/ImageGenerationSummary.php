<?php

declare(strict_types=1);

namespace App\Models;

use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

final class ImageGenerationSummary extends Model
{
    public $incrementing = false;

    protected $keyType = 'string';

    protected $table = 'image_generation_summaries';

    protected $fillable = [
        'id',
        'project_id',
        'model',
        'provider',
        'status',
        'created_at',
        'submitted_at',
        'completed_at',
        'expires_at',
        'queue_ms',
        'run_ms',
        'total_ms',
        'updated_at',
    ];

    protected function casts(): array
    {
        return [
            'created_at' => 'datetime',
            'submitted_at' => 'datetime',
            'completed_at' => 'datetime',
            'expires_at' => 'datetime',
            'updated_at' => 'datetime',
            'queue_ms' => 'integer',
            'run_ms' => 'integer',
            'total_ms' => 'integer',
        ];
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class, 'project_id');
    }
}
