<?php

declare(strict_types=1);

namespace App\Models;

use Illuminate\Database\Eloquent\Relations\Pivot;

class TeamAgent extends Pivot
{
    protected $table = 'team_agents';

    /**
     * @var list<string>
     */
    protected $fillable = [
        'project_id',
        'position',
        'role',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'position' => 'integer',
        ];
    }
}
