<?php

declare(strict_types=1);

namespace App\Models;

use App\Models\Concerns\HasPrefixedUlid;
use App\Services\Media\Casts\EncryptedGenerationIdentifier;
use App\Services\Media\Casts\EncryptedGenerationJson;
use App\Services\Media\Contracts\HasGenerationScope;
use Illuminate\Database\Eloquent\Model;

final class ImageGenerationProviderEvent extends Model implements HasGenerationScope
{
    use HasPrefixedUlid;

    public static function prefix(): string
    {
        return 'ipe';
    }

    protected $table = 'image_generation_provider_events';

    protected $hidden = [
        'provider_event_id_lookup',
        'provider_job_id_lookup',
    ];

    protected $fillable = [
        'request_id',
        'attempt_id',
        'provider',
        'provider_event_id',
        'provider_job_id',
        'event_kind',
        'payload_hash',
        'payload',
        'processed_at',
        'status',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'payload' => EncryptedGenerationJson::class,
            'provider_event_id' => EncryptedGenerationIdentifier::class,
            'provider_job_id' => EncryptedGenerationIdentifier::class,
            'processed_at' => 'datetime',
        ];
    }

    public function generationScope(): string
    {
        return (string) $this->request_id;
    }
}
