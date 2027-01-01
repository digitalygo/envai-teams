<?php

declare(strict_types=1);

namespace App\Actions\v1\CompanyInvitation;

use App\Enums\CompanyInvitationStatus;
use App\Http\Requests\v1\CompanyInvitation\ResendCompanyInvitationRequest;
use App\Http\Resources\v1\CompanyInvitation\CompanyInvitationResource;
use App\Models\CompanyInvitation;
use App\Models\User;
use App\Notifications\CompanyInvitationNotification;
use App\Services\Audit\AuditLogger;
use App\Services\DisposableEmailDomains;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Notification;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Support\Str;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class ResendCompanyInvitationAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user, string $companyId, string $invitationId): CompanyInvitation
    {
        $company = $this->access->managedCompany($user, $companyId);

        $invitation = CompanyInvitation::query()
            ->where('company_id', $company->getKey())
            ->whereKey($invitationId)
            ->first();

        if ($invitation === null) {
            throw new NotFoundHttpException;
        }

        $this->enforceRateLimits(
            $user,
            $invitation->email,
            (string) $invitation->company_id,
            (string) $invitation->getKey(),
        );

        $result = DB::transaction(function () use ($user, $companyId, $invitationId): array {
            $lockedCompany = $this->access->lockedCompany($companyId);
            $this->access->assertCompanyAdmin($user, $lockedCompany);

            $invitation = CompanyInvitation::query()
                ->where('company_id', $lockedCompany->getKey())
                ->whereKey($invitationId)
                ->lockForUpdate()
                ->first();

            if ($invitation === null) {
                throw new NotFoundHttpException;
            }

            if ($invitation->status !== CompanyInvitationStatus::Pending) {
                return ['failure' => 'not_pending', 'invitation' => $invitation];
            }

            if ($invitation->expires_at->isPast()) {
                $invitation->update(['status' => CompanyInvitationStatus::Expired]);

                return ['failure' => 'expired', 'invitation' => $invitation];
            }

            if (app(DisposableEmailDomains::class)->isBlocked((string) $invitation->email)) {
                throw new ConflictHttpException('Disposable email addresses are no longer eligible for invitations.');
            }

            $token = Str::random(64);
            $invitation->forceFill([
                'token_hash' => hash('sha256', $token),
                'expires_at' => now()->addDays((int) config('envai.invitations.expiry_days')),
            ])->save();

            $this->audit->record(
                AuditLogger::ACTION_COMPANY_INVITATION_RESENT,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company_invitation',
                (string) $invitation->getKey(),
                (string) $lockedCompany->getKey(),
                metadata: ['role' => $invitation->role->value],
            );

            return ['failure' => null, 'invitation' => $invitation, 'token' => $token];
        });

        if ($result['failure'] !== null) {
            $this->audit->record(
                AuditLogger::ACTION_COMPANY_INVITATION_RESENT,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company_invitation',
                (string) $result['invitation']->getKey(),
                $companyId,
                metadata: ['reason' => $result['failure']],
            );

            throw new ConflictHttpException('Only a pending invitation can be resent.');
        }

        $invitation = $result['invitation'];

        Notification::route('mail', $invitation->email)
            ->notify(new CompanyInvitationNotification(
                $result['token'],
                $company->name,
                $invitation->role,
                $invitation->expires_at,
            ));

        return $invitation;
    }

    public function asController(ResendCompanyInvitationRequest $request, string $company, string $invitation): CompanyInvitationResource
    {
        $user = $request->user();
        assert($user instanceof User);

        return new CompanyInvitationResource($this->handle($user, $company, $invitation));
    }

    private function enforceRateLimits(User $user, string $email, string $companyId, string $invitationId): void
    {
        $actorKey = 'company-invitation-resend-actor:'.$user->getKey();
        $recipientKey = 'company-invitation-resend-recipient:'.hash('sha256', $email);

        if (RateLimiter::tooManyAttempts($actorKey, 10) || RateLimiter::tooManyAttempts($recipientKey, 5)) {
            $this->audit->record(
                AuditLogger::ACTION_COMPANY_INVITATION_RESENT,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company_invitation',
                $invitationId,
                $companyId,
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException;
        }

        RateLimiter::hit($actorKey, 600);
        RateLimiter::hit($recipientKey, 600);
    }
}
