<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use App\Auth\ProjectKeyPrincipal;
use App\Enums\PrincipalKind;
use App\Models\User;
use LogicException;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;

final class ProjectContext
{
    private ?string $projectId = null;

    private ?string $apiKeyId = null;

    private ?string $actorUserId = null;

    private ?PrincipalKind $principalKind = null;

    public function initialize(
        PrincipalKind $principalKind,
        ?string $projectId,
        ?string $apiKeyId,
        ?string $actorUserId,
    ): void {
        $this->principalKind = $principalKind;
        $this->projectId = $projectId;
        $this->apiKeyId = $apiKeyId;
        $this->actorUserId = $actorUserId;
    }

    public function initializeForProjectKey(ProjectKeyPrincipal $principal): void
    {
        $this->initialize(
            PrincipalKind::ProjectKey,
            $principal->projectId(),
            $principal->apiKeyId(),
            null,
        );
    }

    public function initializeForHuman(User $user, ?string $projectId): void
    {
        $this->initialize(PrincipalKind::User, $projectId, null, (string) $user->getKey());
    }

    public static function forJob(string $projectId, ?string $apiKeyId, ?string $actorUserId): self
    {
        $context = new self;
        $context->initialize(
            $apiKeyId === null ? PrincipalKind::User : PrincipalKind::ProjectKey,
            $projectId,
            $apiKeyId,
            $actorUserId,
        );

        return $context;
    }

    public function isResolved(): bool
    {
        return $this->principalKind !== null;
    }

    public function projectId(): string
    {
        if ($this->projectId === null) {
            throw new LogicException('The request has no project context.');
        }

        return $this->projectId;
    }

    public function projectIdOrNull(): ?string
    {
        return $this->projectId;
    }

    public function apiKeyId(): ?string
    {
        return $this->apiKeyId;
    }

    public function actorUserId(): ?string
    {
        return $this->actorUserId;
    }

    public function principalKind(): PrincipalKind
    {
        if ($this->principalKind === null) {
            throw new LogicException('The request has no authenticated principal context.');
        }

        return $this->principalKind;
    }

    public function isProjectKey(): bool
    {
        return $this->principalKind === PrincipalKind::ProjectKey;
    }

    public function isHuman(): bool
    {
        return $this->principalKind === PrincipalKind::User;
    }

    public function requireApiKeyId(): string
    {
        if ($this->apiKeyId === null) {
            throw new AccessDeniedHttpException('This operation requires a project API key.');
        }

        return $this->apiKeyId;
    }
}
