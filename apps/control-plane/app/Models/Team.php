<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Database\Factories\TeamFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;

class Team extends Model
{
    /** @use HasFactory<TeamFactory> */
    use HasFactory, HasPrefixedUlid, SoftDeletes;

    public static function prefix(): string
    {
        return 'team';
    }

    /**
     * @var list<string>
     */
    protected $fillable = [
        'name',
        'description',
    ];

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by_user_id');
    }

    public function orchestrator(): BelongsTo
    {
        return $this->belongsTo(AgentDefinition::class, 'orchestrator_id');
    }

    public function members(): BelongsToMany
    {
        return $this->belongsToMany(AgentDefinition::class, 'team_agents', 'team_id', 'agent_definition_id')
            ->using(TeamAgent::class)
            ->withPivot('position', 'role');
    }

    public function chats(): HasMany
    {
        return $this->hasMany(Chat::class);
    }
}
