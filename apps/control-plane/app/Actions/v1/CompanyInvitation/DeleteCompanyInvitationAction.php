<?php

declare(strict_types=1);

namespace App\Actions\v1\CompanyInvitation;

use App\Enums\CompanyInvitationStatus;
use App\Http\Requests\v1\CompanyInvitation\DeleteCompanyInvitationRequest;
use App\Models\CompanyInvitation;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Http\Response;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class DeleteCompanyInvitationAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user, string $companyId, string $invitationId): void
    {
        $this->access->managedCompany($user, $companyId);

        $result = DB::transaction(function () use ($user, $companyId, $invitationId): array {
            $company = $this->access->lockedCompany($companyId);
            $this->access->assertCompanyAdmin($user, $company);

            $invitation = CompanyInvitation::query()
                ->where('company_id', $company->getKey())
                ->whereKey($invitationId)
                ->lockForUpdate()
                ->first();

            if ($invitation === null) {
                throw new NotFoundHttpException;
            }

            if ($invitation->status !== CompanyInvitationStatus::Pending) {
                return ['failure' => 'not_pending', 'invitation' => $invitation];
            }

            $invitation->update(['status' => CompanyInvitationStatus::Revoked]);

            $this->audit->record(
                AuditLogger::ACTION_COMPANY_INVITATION_REVOKED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company_invitation',
                (string) $invitation->getKey(),
                (string) $company->getKey(),
            );

            return ['failure' => null, 'invitation' => $invitation];
        });

        if ($result['failure'] !== null) {
            $this->audit->record(
                AuditLogger::ACTION_COMPANY_INVITATION_REVOKED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company_invitation',
                (string) $result['invitation']->getKey(),
                $companyId,
                metadata: ['reason' => $result['failure']],
            );

            throw new ConflictHttpException('Only a pending invitation can be revoked.');
        }
    }

    public function asController(DeleteCompanyInvitationRequest $request, string $company, string $invitation): Response
    {
        $user = $request->user();
        assert($user instanceof User);

        $this->handle($user, $company, $invitation);

        return response()->noContent();
    }
}
