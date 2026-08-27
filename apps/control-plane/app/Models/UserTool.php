<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use Database\Factories\UserToolFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;

class UserTool extends Model
{
    /** @use HasFactory<UserToolFactory> */
    use HasFactory, HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'twl';
    }

    /**
     * @var list<string>
     */
    protected $fillable = [
        'name',
        'kind',
        'description',
        'parameters',
        'timeout_seconds',
    ];

    /**
     * @var array<string, mixed>
     */
    protected $attributes = [
        'kind' => 'client',
        'parameters' => '{}',
        'timeout_seconds' => 120,
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'parameters' => 'array',
            'timeout_seconds' => 'integer',
        ];
    }

    public function getRouteKeyName(): string
    {
        return 'name';
    }

    public function owner(): BelongsTo
    {
        return $this->belongsTo(User::class, 'user_id');
    }

    public function resolveRouteBinding($value, $field = null): ?UserTool
    {
        $user = request()->user();

        if ($user === null) {
            return null;
        }

        return static::query()
            ->where($field ?? $this->getRouteKeyName(), $value)
            ->where('user_id', $user->getKey())
            ->first();
    }
}
