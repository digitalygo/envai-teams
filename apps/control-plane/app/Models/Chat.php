<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Database\Factories\ChatFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;

class Chat extends Model
{
    /** @use HasFactory<ChatFactory> */
    use HasFactory, HasPrefixedUlid, SoftDeletes;

    public static function prefix(): string
    {
        return 'cht';
    }

    /**
     * @var list<string>
     */
    protected $fillable = [
        'team_id',
    ];

    protected function casts(): array
    {
        return ['compaction_threshold' => 'float'];
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by_user_id');
    }

    public function workspace(): BelongsTo
    {
        return $this->belongsTo(Workspace::class);
    }

    public function team(): BelongsTo
    {
        return $this->belongsTo(Team::class);
    }

    public function completions(): HasMany
    {
        return $this->hasMany(Completion::class);
    }
}
