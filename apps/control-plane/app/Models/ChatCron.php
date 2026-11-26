<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\ChatCron\Enums\ChatCronMode;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;

class ChatCron extends Model
{
    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'cron';
    }

    protected $fillable = [
        'mode',
        'prompt',
        'interval_minutes',
        'daily_at',
        'timezone',
        'start_at',
        'repeat_count',
        'until',
        'status',
        'scheduled_count',
        'delivery_count',
        'next_due_at',
        'max_until',
        'turn_id',
        'call_id',
    ];

    protected function casts(): array
    {
        return [
            'mode' => ChatCronMode::class,
            'status' => ChatCronStatus::class,
            'interval_minutes' => 'int',
            'repeat_count' => 'int',
            'scheduled_count' => 'int',
            'delivery_count' => 'int',
            'start_at' => 'immutable_datetime',
            'until' => 'immutable_datetime',
            'next_due_at' => 'immutable_datetime',
            'max_until' => 'immutable_datetime',
        ];
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function apiKey(): BelongsTo
    {
        return $this->belongsTo(ApiKey::class);
    }

    public function workspace(): BelongsTo
    {
        return $this->belongsTo(Workspace::class);
    }

    public function originChat(): BelongsTo
    {
        return $this->belongsTo(Chat::class, 'origin_chat_id');
    }

    public function team(): BelongsTo
    {
        return $this->belongsTo(Team::class);
    }

    public function occurrences(): HasMany
    {
        return $this->hasMany(ChatCronOccurrence::class, 'cron_id');
    }

    public function guards(): HasMany
    {
        return $this->hasMany(ChatCronGuard::class, 'cron_id');
    }

    public function resolveRouteBinding($value, $field = null): ?ChatCron
    {
        $workspace = request()->route('workspace');
        $workspaceId = $workspace instanceof Workspace
            ? $workspace->getKey()
            : (is_string($workspace) ? $workspace : null);

        if ($workspaceId === null) {
            return null;
        }

        $projectId = $workspace instanceof Workspace
            ? (string) $workspace->project_id
            : Workspace::query()->whereKey($workspaceId)->value('project_id');

        if (! is_string($projectId) || $projectId === '') {
            return null;
        }

        return static::query()
            ->where($field ?? $this->getRouteKeyName(), $value)
            ->where('project_id', $projectId)
            ->where('workspace_id', $workspaceId)
            ->where('status', '!=', ChatCronStatus::Cancelled->value)
            ->first();
    }
}
