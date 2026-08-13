<?php

declare(strict_types=1);

namespace App\Models;

use Database\Factories\LlmModelFactory;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;

class LlmModel extends Model
{
    /** @use HasFactory<LlmModelFactory> */
    use HasFactory;

    public $incrementing = false;

    protected $keyType = 'string';

    protected $table = 'models';

    /**
     * @var list<string>
     */
    protected $fillable = [
        'id',
        'provider',
        'display_name',
        'released_at',
        'deprecated_at',
        'sunset_at',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'released_at' => 'datetime',
            'deprecated_at' => 'datetime',
            'sunset_at' => 'datetime',
        ];
    }

    public function isDeprecated(): bool
    {
        if ($this->deprecated_at === null) {
            return false;
        }

        return $this->deprecated_at->isPast()
            && ($this->sunset_at === null || $this->sunset_at->isFuture());
    }

    public function isAvailable(): bool
    {
        return $this->sunset_at === null || $this->sunset_at->isFuture();
    }

    public function defaults(): HasMany
    {
        return $this->hasMany(ModelDefault::class, 'model_id');
    }
}
