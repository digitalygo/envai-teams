<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\ConversionSource;
use App\Services\Tenancy\ProjectContext;

final readonly class WikiOrigin
{
    public function __construct(
        public string $projectId,
        public string $apiKeyId,
        public ?string $actorUserId,
    ) {}

    public static function fromContext(ProjectContext $context): self
    {
        return new self($context->projectId(), $context->requireApiKeyId(), $context->actorUserId());
    }

    public static function fromSource(ConversionSource $source): self
    {
        if ($source->project_id === null || $source->api_key_id === null) {
            throw new WikiException('missing_provenance', 403);
        }

        return new self($source->project_id, $source->api_key_id, $source->created_by_user_id);
    }
}
