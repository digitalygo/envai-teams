<?php

declare(strict_types=1);

namespace App\Actions\v1\CompanyMember;

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Http\Requests\v1\CompanyMember\UpdateCompanyMemberRequest;
use App\Http\Resources\v1\CompanyMember\CompanyMemberResource;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class UpdateCompanyMemberAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, User $user, string $companyId, string $userId): CompanyMembership
    {
        $company = $this->access->visibleCompany($user, $companyId);
        $this->access->assertCompanyAdmin($user, $company);
        $targetMembershipId = null;
        $auditCompanyId = (string) $company->getKey();

        $role = CompanyRole::from((string) $data->get('role'));

        try {
            $membership = DB::transaction(function () use ($user, $companyId, $userId, $role, &$targetMembershipId): CompanyMembership {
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
                $previousRole = $target->role;
                $adminCount = $memberships
                    ->filter(static fn (CompanyMembership $membership): bool => $membership->role === CompanyRole::Admin)
                    ->count();

                if ($previousRole === CompanyRole::Admin && $role !== CompanyRole::Admin && $adminCount <= 1) {
                    throw new ConflictHttpException('A company must retain at least one admin.');
                }

                $target->update(['role' => $role]);

                $revokedInvitations = 0;

                if ($role !== CompanyRole::Admin) {
                    $revokedInvitations = CompanyInvitation::query()
                        ->where('company_id', $company->getKey())
                        ->where('invited_by_user_id', $userId)
                        ->where('status', CompanyInvitationStatus::Pending->value)
                        ->update(['status' => CompanyInvitationStatus::Revoked->value]);
                }

                $this->audit->record(
                    AuditLogger::ACTION_COMPANY_MEMBER_UPDATED,
                    AuditLogger::RESULT_SUCCESS,
                    AuditLogger::ACTOR_USER,
                    (string) $user->getKey(),
                    'company_membership',
                    $targetMembershipId,
                    (string) $company->getKey(),
                    metadata: [
                        'role' => $role->value,
                        'previous_role' => $previousRole->value,
                        'revoked_invitations' => $revokedInvitations,
                    ],
                );

                return $target;
            });
        } catch (ConflictHttpException $exception) {
            $this->audit->record(
                AuditLogger::ACTION_COMPANY_MEMBER_UPDATED,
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

        $membership->load('user');

        return $membership;
    }

    public function asController(UpdateCompanyMemberRequest $request, string $company, string $user): CompanyMemberResource
    {
        $actor = $request->user();
        assert($actor instanceof User);

        return new CompanyMemberResource(
            $this->handle(collect($request->validated()), $actor, $company, $user),
        );
    }
}
