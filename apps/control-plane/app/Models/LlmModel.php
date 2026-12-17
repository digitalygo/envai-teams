<?php

declare(strict_types=1);

namespace App\Models;

use Database\Factories\LlmModelFactory;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;

class LlmModel extends Model
{
    /** @use HasFactory<LlmModelFactory> */
    use HasFactory;

    public const string SYSTEM_SUMMARY_MODEL = 'scaledown/summarize';

    public $incrementing = false;

    protected $keyType = 'string';

    protected $table = 'models';

    private const string CHAT_CAPABILITY_SQL = "(architecture is null or not jsonb_exists(architecture, 'output_modalities') or jsonb_exists(architecture->'output_modalities', 'text'))";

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
        'canonical_slug',
        'description',
        'context_length',
        'max_completion_tokens',
        'pricing',
        'catalog_metadata',
        'architecture',
        'supported_parameters',
        'default_parameters',
        'reasoning',
        'knowledge_cutoff',
        'upstream_expiration_date',
        'alias_target',
        'hugging_face_id',
        'is_moderated',
        'upstream_available',
        'last_seen_at',
        'synced_at',
        'upstream_payload_hash',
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
            'knowledge_cutoff' => 'date',
            'upstream_expiration_date' => 'date',
            'last_seen_at' => 'datetime',
            'synced_at' => 'datetime',
            'pricing' => 'array',
            'catalog_metadata' => 'array',
            'architecture' => 'array',
            'supported_parameters' => 'array',
            'default_parameters' => 'array',
            'reasoning' => 'array',
            'alias_target' => 'array',
            'is_moderated' => 'boolean',
            'upstream_available' => 'boolean',
        ];
    }

    public function scopeUpstreamAvailable(Builder $query): Builder
    {
        return $query
            ->where('upstream_available', true)
            ->where(function (Builder $query): void {
                $query->whereNull('sunset_at')->orWhere('sunset_at', '>', now());
            });
    }

    public function scopeChatCapable(Builder $query): Builder
    {
        return $query->whereRaw(self::CHAT_CAPABILITY_SQL);
    }

    public function scopeChatAvailable(Builder $query): Builder
    {
        return $query
            ->upstreamAvailable()
            ->chatCapable();
    }

    public function isChatCapable(): bool
    {
        $architecture = $this->architecture;

        if (! is_array($architecture) || ! array_key_exists('output_modalities', $architecture)) {
            return true;
        }

        $modalities = $architecture['output_modalities'];

        return is_array($modalities) && in_array('text', $modalities, true);
    }

    public function isChatAvailable(): bool
    {
        return $this->isAvailable() && $this->isChatCapable();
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
        return $this->upstream_available === true
            && ($this->sunset_at === null || $this->sunset_at->isFuture());
    }

    public function isSelectable(): bool
    {
        if (! $this->isAvailable() || ! is_numeric($this->context_length) || (int) $this->context_length <= 0) {
            return false;
        }
        $architecture = $this->architecture;
        $supportedParameters = $this->supported_parameters;
        if (! is_array($architecture) || ! is_array($supportedParameters)) {
            return false;
        }
        $inputModalities = $architecture['input_modalities'] ?? null;
        $outputModalities = $architecture['output_modalities'] ?? null;
        if (! is_array($inputModalities) || ! is_array($outputModalities)) {
            return false;
        }

        return in_array('text', $inputModalities, true)
            && in_array('text', $outputModalities, true)
            && in_array('tools', $supportedParameters, true);
    }

    public function defaults(): HasMany
    {
        return $this->hasMany(ModelDefault::class, 'model_id');
    }
}
