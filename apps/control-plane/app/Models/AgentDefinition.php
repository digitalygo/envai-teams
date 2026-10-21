<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Database\Factories\AgentDefinitionFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\BelongsToMany;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Database\Eloquent\SoftDeletes;

class AgentDefinition extends Model
{
    /** @use HasFactory<AgentDefinitionFactory> */
    use HasFactory, HasPrefixedUlid, SoftDeletes;

    public static function prefix(): string
    {
        return 'agt';
    }

    /**
     * @var list<string>
     */
    protected $fillable = [
        'name',
        'description',
        'system_prompt',
        'model',
        'mode',
        'tools_enabled',
        'external_tools_enabled',
        'permissions',
        'can_write_knowledge',
        'can_write_skills',
        'config',
    ];

    /**
     * @var array<string, mixed>
     */
    protected $attributes = [
        'mode' => 'subagent',
        'tools_enabled' => '[]',
        'external_tools_enabled' => '[]',
        'permissions' => '{}',
        'can_write_knowledge' => false,
        'can_write_skills' => false,
        'config' => '{}',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'tools_enabled' => 'array',
            'external_tools_enabled' => 'array',
            'permissions' => 'array',
            'config' => 'array',
            'can_write_knowledge' => 'boolean',
            'can_write_skills' => 'boolean',
        ];
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by_user_id');
    }

    public function teams(): BelongsToMany
    {
        return $this->belongsToMany(Team::class, 'team_agents', 'agent_definition_id', 'team_id')
            ->using(TeamAgent::class)
            ->withPivot('position', 'role');
    }

    public function orchestratedTeams(): HasMany
    {
        return $this->hasMany(Team::class, 'orchestrator_id');
    }
}
