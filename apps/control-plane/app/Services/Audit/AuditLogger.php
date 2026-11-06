<?php

declare(strict_types=1);

namespace App\Services\Audit;

use App\Models\AuditEvent;
use Illuminate\Support\Str;
use InvalidArgumentException;

final class AuditLogger
{
    public const ACTOR_USER = 'user';

    public const ACTOR_API_KEY = 'api_key';

    public const ACTOR_SYSTEM = 'system';

    public const ACTOR_ANONYMOUS = 'anonymous';

    public const RESULT_SUCCESS = 'success';

    public const RESULT_FAILURE = 'failure';

    public const ACTION_REGISTER = 'auth.register';

    public const ACTION_REGISTER_FROM_INVITATION = 'auth.register_from_invitation';

    public const ACTION_LOGIN = 'auth.login';

    public const ACTION_LOGOUT = 'auth.logout';

    public const ACTION_VERIFICATION_NOTIFICATION = 'auth.email.verification_notification';

    public const ACTION_EMAIL_VERIFIED = 'auth.email.verified';

    public const ACTION_PASSWORD_FORGOT = 'auth.password.forgot';

    public const ACTION_PASSWORD_RESET = 'auth.password.reset';

    public const ACTION_SUPER_ADMIN_GRANTED = 'identity.super_admin.granted';

    public const ACTION_PLATFORM_ROLE_UPDATED = 'identity.platform_role.updated';

    public const ACTION_COMPANY_CREATED = 'company.created';

    public const ACTION_COMPANY_UPDATED = 'company.updated';

    public const ACTION_COMPANY_DELETED = 'company.deleted';

    public const ACTION_COMPANY_MEMBER_UPDATED = 'company.member.updated';

    public const ACTION_COMPANY_MEMBER_REMOVED = 'company.member.removed';

    public const ACTION_COMPANY_INVITATION_CREATED = 'company.invitation.created';

    public const ACTION_COMPANY_INVITATION_REVOKED = 'company.invitation.revoked';

    public const ACTION_COMPANY_INVITATION_RESENT = 'company.invitation.resent';

    public const ACTION_INVITATION_ACCEPTED = 'invitation.accepted';

    public const ACTION_INVITATION_RESOLVED = 'invitation.resolved';

    public const ACTION_PROJECT_CREATED = 'project.created';

    public const ACTION_PROJECT_UPDATED = 'project.updated';

    public const ACTION_PROJECT_DELETED = 'project.deleted';

    public const ACTION_WORKSPACE_DELETED = 'workspace.deleted';

    public const ACTION_CHAT_UPDATED = 'chat.updated';

    public const ACTION_CHAT_DELETED = 'chat.deleted';

    public const ACTION_PROJECT_MEMBER_ASSIGNED = 'project.member.assigned';

    public const ACTION_PROJECT_MEMBER_REMOVED = 'project.member.removed';

    private const ACTOR_TYPES = [
        self::ACTOR_USER,
        self::ACTOR_API_KEY,
        self::ACTOR_SYSTEM,
        self::ACTOR_ANONYMOUS,
    ];

    private const TARGET_TYPES = [
        'user',
        'company',
        'company_invitation',
        'company_membership',
        'project',
        'project_membership',
        'workspace',
        'chat',
        'session',
    ];

    private const METADATA_KEYS = [
        self::ACTION_REGISTER => ['role', 'company_created', 'reason'],
        self::ACTION_REGISTER_FROM_INVITATION => ['role', 'reason'],
        self::ACTION_LOGIN => ['reason'],
        self::ACTION_LOGOUT => [],
        self::ACTION_VERIFICATION_NOTIFICATION => ['already_verified', 'reason'],
        self::ACTION_EMAIL_VERIFIED => ['already_verified'],
        self::ACTION_PASSWORD_FORGOT => ['reason'],
        self::ACTION_PASSWORD_RESET => ['reason'],
        self::ACTION_SUPER_ADMIN_GRANTED => ['reason', 'granted'],
        self::ACTION_PLATFORM_ROLE_UPDATED => ['is_super_admin', 'reason'],
        self::ACTION_COMPANY_CREATED => ['role', 'reason'],
        self::ACTION_COMPANY_UPDATED => ['reason'],
        self::ACTION_COMPANY_DELETED => ['reason'],
        self::ACTION_COMPANY_MEMBER_UPDATED => ['role', 'previous_role', 'revoked_invitations', 'reason'],
        self::ACTION_COMPANY_MEMBER_REMOVED => ['removed_assignments', 'revoked_invitations', 'reason'],
        self::ACTION_COMPANY_INVITATION_CREATED => ['role', 'reason'],
        self::ACTION_COMPANY_INVITATION_REVOKED => ['reason'],
        self::ACTION_COMPANY_INVITATION_RESENT => ['role', 'reason'],
        self::ACTION_INVITATION_ACCEPTED => ['role', 'email_verified', 'reason'],
        self::ACTION_INVITATION_RESOLVED => ['account_exists', 'reason'],
        self::ACTION_PROJECT_CREATED => ['reason'],
        self::ACTION_PROJECT_UPDATED => ['reason'],
        self::ACTION_PROJECT_DELETED => ['reason'],
        self::ACTION_WORKSPACE_DELETED => ['reason'],
        self::ACTION_CHAT_UPDATED => ['reason'],
        self::ACTION_CHAT_DELETED => ['reason'],
        self::ACTION_PROJECT_MEMBER_ASSIGNED => ['already_assigned', 'reason'],
        self::ACTION_PROJECT_MEMBER_REMOVED => ['reason'],
    ];

    public function record(
        string $action,
        string $result,
        string $actorType = self::ACTOR_ANONYMOUS,
        ?string $actorId = null,
        ?string $targetType = null,
        ?string $targetId = null,
        ?string $companyId = null,
        ?string $projectId = null,
        array $metadata = [],
        ?string $requestId = null,
    ): AuditEvent {
        $this->assertAction($action);
        $this->assertResult($result);
        $this->assertActor($actorType, $actorId);
        $this->assertTarget($targetType, $targetId);
        $this->assertMetadata($action, $metadata);

        return AuditEvent::query()->create([
            'actor_type' => $actorType,
            'actor_id' => $actorId,
            'company_id' => $companyId,
            'project_id' => $projectId,
            'action' => $action,
            'target_type' => $targetType,
            'target_id' => $targetId,
            'result' => $result,
            'request_id' => $requestId ?? (string) Str::uuid(),
            'metadata' => $metadata === [] ? null : $metadata,
        ]);
    }

    private function assertAction(string $action): void
    {
        if (! array_key_exists($action, self::METADATA_KEYS)) {
            throw new InvalidArgumentException('Audit action is not allowlisted.');
        }
    }

    private function assertResult(string $result): void
    {
        if (! in_array($result, [self::RESULT_SUCCESS, self::RESULT_FAILURE], true)) {
            throw new InvalidArgumentException('Audit result is not allowlisted.');
        }
    }

    private function assertActor(string $actorType, ?string $actorId): void
    {
        if (! in_array($actorType, self::ACTOR_TYPES, true)) {
            throw new InvalidArgumentException('Audit actor type is not allowlisted.');
        }

        $requiresId = in_array($actorType, [self::ACTOR_USER, self::ACTOR_API_KEY], true);

        if ($requiresId && $actorId === null) {
            throw new InvalidArgumentException('Audit actor identifier is required.');
        }

        if (! $requiresId && $actorId !== null) {
            throw new InvalidArgumentException('Audit actor identifier is not allowed.');
        }
    }

    private function assertTarget(?string $targetType, ?string $targetId): void
    {
        if ($targetType === null && $targetId === null) {
            return;
        }

        if ($targetType === null || $targetId === null) {
            throw new InvalidArgumentException('Audit target type and identifier must be provided together.');
        }

        if (! in_array($targetType, self::TARGET_TYPES, true)) {
            throw new InvalidArgumentException('Audit target type is not allowlisted.');
        }
    }

    private function assertMetadata(string $action, array $metadata): void
    {
        $allowedKeys = self::METADATA_KEYS[$action];

        foreach ($metadata as $key => $value) {
            if (! is_string($key) || ! in_array($key, $allowedKeys, true)) {
                throw new InvalidArgumentException('Audit metadata key is not allowlisted.');
            }

            if ($value !== null && ! is_bool($value) && ! is_int($value) && ! is_float($value) && ! is_string($value)) {
                throw new InvalidArgumentException('Audit metadata value is not content-free.');
            }

            if (is_string($value) && mb_strlen($value) > 128) {
                throw new InvalidArgumentException('Audit metadata value is too long.');
            }
        }
    }
}
