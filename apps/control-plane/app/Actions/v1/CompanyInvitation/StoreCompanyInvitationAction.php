<?php

declare(strict_types=1);

namespace App\Actions\v1\CompanyInvitation;

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Http\Requests\v1\CompanyInvitation\StoreCompanyInvitationRequest;
use App\Http\Resources\v1\CompanyInvitation\CompanyInvitationResource;
use App\Models\CompanyInvitation;
use App\Models\User;
use App\Notifications\CompanyInvitationNotification;
use App\Services\Audit\AuditLogger;
use App\Services\DisposableEmailDomains;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Notification;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Support\Str;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class StoreCompanyInvitationAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, User $user, string $companyId): CompanyInvitation
    {
        $company = $this->access->managedCompany($user, $companyId);
        $email = User::normalizeEmail((string) $data->get('email'));
        $role = CompanyRole::from((string) $data->get('role'));

        $this->enforceRateLimits($user, $email, (string) $company->getKey());
        app(DisposableEmailDomains::class)->assertAllowed($email);

        $result = DB::transaction(function () use ($user, $companyId, $email, $role): array {
            $lockedCompany = $this->access->lockedCompany($companyId);
            $this->access->assertCompanyAdmin($user, $lockedCompany);

            $pending = CompanyInvitation::query()
                ->where('company_id', $lockedCompany->getKey())
                ->where('email', $email)
                ->where('status', CompanyInvitationStatus::Pending->value)
                ->lockForUpdate()
                ->first();

            if ($pending !== null && ! $pending->expires_at->isPast()) {
                return ['failure' => 'duplicate_pending', 'invitation' => $pending];
            }

            if ($pending !== null) {
                $pending->update(['status' => CompanyInvitationStatus::Expired]);
            }

            $token = Str::random(64);
            $expiresAt = now()->addDays((int) config('envai.invitations.expiry_days'));

            $invitation = CompanyInvitation::query()->forceCreate([
                'company_id' => $lockedCompany->getKey(),
                'email' => $email,
                'role' => $role,
                'token_hash' => hash('sha256', $token),
                'expires_at' => $expiresAt,
                'status' => CompanyInvitationStatus::Pending,
                'invited_by_user_id' => $user->getKey(),
            ]);

            $this->audit->record(
                AuditLogger::ACTION_COMPANY_INVITATION_CREATED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company_invitation',
                (string) $invitation->getKey(),
                (string) $lockedCompany->getKey(),
                metadata: ['role' => $role->value],
            );

            return ['failure' => null, 'invitation' => $invitation, 'token' => $token];
        });

        if ($result['failure'] !== null) {
            $this->audit->record(
                AuditLogger::ACTION_COMPANY_INVITATION_CREATED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company_invitation',
                (string) $result['invitation']->getKey(),
                $companyId,
                metadata: ['reason' => $result['failure']],
            );

            throw new ConflictHttpException('A pending invitation already exists for this email.');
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

    public function asController(StoreCompanyInvitationRequest $request, string $company): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        return (new CompanyInvitationResource(
            $this->handle(collect($request->validated()), $user, $company),
        ))->response()->setStatusCode(201);
    }

    private function enforceRateLimits(User $user, string $email, string $companyId): void
    {
        $actorKey = 'company-invitation-actor:'.$user->getKey();
        $recipientKey = 'company-invitation-recipient:'.hash('sha256', $email);

        if (RateLimiter::tooManyAttempts($actorKey, 20) || RateLimiter::tooManyAttempts($recipientKey, 5)) {
            $this->audit->record(
                AuditLogger::ACTION_COMPANY_INVITATION_CREATED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company',
                $companyId,
                $companyId,
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException;
        }

        RateLimiter::hit($actorKey, 600);
        RateLimiter::hit($recipientKey, 600);
    }
}
