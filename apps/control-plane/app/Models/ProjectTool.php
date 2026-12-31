<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\ProjectToolPIIPolicy;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\SoftDeletes;
use InvalidArgumentException;

class ProjectTool extends Model
{
    use HasFactory, HasPrefixedUlid, SoftDeletes;

    public static function prefix(): string
    {
        return 'twl';
    }

    protected $fillable = [
        'name',
        'kind',
        'description',
        'parameters',
        'pii',
        'timeout_seconds',
    ];

    protected $attributes = [
        'kind' => 'client',
        'parameters' => '{}',
        'pii' => '{}',
        'timeout_seconds' => 120,
    ];

    protected function casts(): array
    {
        return [
            'parameters' => 'array',
            'pii' => 'array',
            'timeout_seconds' => 'integer',
        ];
    }

    /** @param array<string, array<string, string>> $value */
    public function setPiiAttribute(array $value): void
    {
        if (! ProjectToolPIIPolicy::valid($value)) {
            throw new InvalidArgumentException('Invalid project tool privacy policy.');
        }

        // The array cast is convenient on reads, but PHP serializes an empty
        // associative array as []. Persist maps as JSON objects at both levels.
        $this->attributes['pii'] = json_encode((object) array_map(static fn (array $fields): object => (object) $fields, $value), JSON_THROW_ON_ERROR);
    }

    public function getRouteKeyName(): string
    {
        return 'name';
    }

    public function project(): BelongsTo
    {
        return $this->belongsTo(Project::class);
    }

    public function creator(): BelongsTo
    {
        return $this->belongsTo(User::class, 'created_by_user_id');
    }
}
