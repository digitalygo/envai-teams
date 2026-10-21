<?php

declare(strict_types=1);

namespace App\Actions\v1\CompanyMember;

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Http\Requests\v1\CompanyMember\DeleteCompanyMemberRequest;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class DeleteCompanyMemberAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user, string $companyId, string $userId): void
    {
        $company = $this->access->visibleCompany($user, $companyId);
        $this->access->assertCompanyAdmin($user, $company);
        $targetMembershipId = null;
        $auditCompanyId = (string) $company->getKey();

        try {
            DB::transaction(function () use ($user, $companyId, $userId, &$targetMembershipId): void {
                $company = $this->access->lockedCompany($companyId);
                $this->access->assertCompanyAdmin($user, $company);

                $memberships = CompanyMembership::query()
                    ->where('company_id', $company->getKey())
                    ->orderBy('id')
                    ->lockForUpdate()
                    ->get();

                $target = $memberships->firstWhere('user_id', $userId);

                if (! $target instanceof CompanyMembership) {
                    throw new NotFoundHttpException;
                }

                $targetMembershipId = (string) $target->getKey();
                $adminCount = $memberships
                    ->filter(static fn (CompanyMembership $membership): bool => $membership->role === CompanyRole::Admin)
                    ->count();

                if ($target->role === CompanyRole::Admin && $adminCount <= 1) {
                    throw new ConflictHttpException('A company must retain at least one admin.');
                }

                $email = User::query()->whereKey($userId)->value('email');
                $removedAssignments = ProjectMembership::query()
                    ->where('company_id', $company->getKey())
                    ->where('user_id', $userId)
                    ->delete();

                $revokedInvitations = CompanyInvitation::query()
                    ->where('company_id', $company->getKey())
                    ->where('status', CompanyInvitationStatus::Pending->value)
                    ->where(static function (Builder $invitations) use ($userId, $email): void {
                        $invitations->where('invited_by_user_id', $userId);

                        if ($email !== null) {
                            $invitations->orWhere('email', $email);
                        }
                    })
                    ->update(['status' => CompanyInvitationStatus::Revoked->value]);

                $target->delete();

                $this->audit->record(
                    AuditLogger::ACTION_COMPANY_MEMBER_REMOVED,
                    AuditLogger::RESULT_SUCCESS,
                    AuditLogger::ACTOR_USER,
                    (string) $user->getKey(),
                    'company_membership',
                    $targetMembershipId,
                    (string) $company->getKey(),
                    metadata: [
                        'removed_assignments' => $removedAssignments,
                        'revoked_invitations' => $revokedInvitations,
                    ],
                );
            });
        } catch (ConflictHttpException $exception) {
            $this->audit->record(
                AuditLogger::ACTION_COMPANY_MEMBER_REMOVED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                targetType: 'company_membership',
                targetId: $targetMembershipId,
                companyId: $auditCompanyId,
                metadata: ['reason' => 'last_admin'],
            );

            throw $exception;
        }
    }

    public function asController(DeleteCompanyMemberRequest $request, string $company, string $user): Response
    {
        $actor = $request->user();
        assert($actor instanceof User);

        $this->handle($actor, $company, $user);

        return response()->noContent();
    }
}
