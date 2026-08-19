<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Database\Factories\CompletionFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class Completion extends Model
{
    /** @use HasFactory<CompletionFactory> */
    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'cmpl';
    }

    /**
     * @var list<string>
     */
    protected $fillable = [
        'workspace_id',
        'chat_id',
        'team_id',
        'user_id',
        'model_orchestrator',
        'models_subagents',
        'started_at',
        'finished_at',
        'duration_ms',
        'usage',
        'cost_usd',
        'status',
        'finish_reason',
        'content_hash',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'models_subagents' => 'array',
            'usage' => 'array',
            'started_at' => 'datetime',
            'finished_at' => 'datetime',
            'cost_usd' => 'decimal:8',
        ];
    }

    public function owner(): BelongsTo
    {
        return $this->belongsTo(User::class, 'user_id');
    }

    public function workspace(): BelongsTo
    {
        return $this->belongsTo(Workspace::class);
    }

    public function chat(): BelongsTo
    {
        return $this->belongsTo(Chat::class);
    }

    public function team(): BelongsTo
    {
        return $this->belongsTo(Team::class);
    }
}
