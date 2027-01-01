<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Enums\CompanyInvitationStatus;
use App\Http\Requests\v1\Auth\RegisterFromInvitationAuthRequest;
use App\Http\Resources\v1\Auth\UserResource;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\DisposableEmailDomains;
use App\Services\Tenancy\InvitationLock;
use Illuminate\Database\QueryException;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class RegisterFromInvitationAuthAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
        private readonly InvitationLock $invitations,
    ) {}

    public function handle(Collection $data, string $ipAddress): User
    {
        $email = User::normalizeEmail((string) $data->get('email'));
        $tokenHash = hash('sha256', (string) $data->get('token'));
        $rateLimitKey = 'auth-invitation:'.hash('sha256', $tokenHash.'|'.$ipAddress);

        if (RateLimiter::tooManyAttempts($rateLimitKey, 5)) {
            $this->audit->record(
                AuditLogger::ACTION_REGISTER_FROM_INVITATION,
                AuditLogger::RESULT_FAILURE,
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        RateLimiter::hit($rateLimitKey, 300);

        $auditTargetId = null;
        $auditCompanyId = null;

        try {
            $result = DB::transaction(function () use ($data, $email, $tokenHash, &$auditTargetId, &$auditCompanyId): array {
                $locked = $this->invitations->lockPending($tokenHash);

                if ($locked->failed()) {
                    return [
                        'failure' => $locked->failure,
                        'invitation' => $locked->invitation,
                        'company' => $locked->company,
                    ];
                }

                $invitation = $locked->invitation;
                $company = $locked->company;
                $auditTargetId = (string) $invitation->getKey();
                $auditCompanyId = (string) $company->getKey();

                if ($invitation->email !== $email) {
                    return ['failure' => 'email_mismatch', 'invitation' => $invitation, 'company' => $company];
                }

                $existingUser = User::query()
                    ->whereRaw('lower(btrim(email)) = ?', [$email])
                    ->lockForUpdate()
                    ->first();

                if ($existingUser !== null) {
                    return ['failure' => 'account_exists', 'invitation' => $invitation, 'company' => $company];
                }

                app(DisposableEmailDomains::class)->assertAllowed($email);

                $user = User::query()->create([
                    'name' => (string) $data->get('name'),
                    'email' => $email,
                    'password' => (string) $data->get('password'),
                ]);

                $user->forceFill(['email_verified_at' => now()])->save();

                CompanyMembership::query()->create([
                    'company_id' => $company->getKey(),
                    'user_id' => $user->getKey(),
                    'role' => $invitation->role,
                ]);

                $invitation->forceFill([
                    'status' => CompanyInvitationStatus::Accepted,
                    'accepted_user_id' => $user->getKey(),
                    'accepted_at' => now(),
                ])->save();

                return [
                    'failure' => null,
                    'user' => $user,
                    'invitation' => $invitation,
                    'company' => $company,
                ];
            });
        } catch (QueryException $exception) {
            if ($exception->getCode() !== '23505') {
                throw $exception;
            }

            $result = [
                'failure' => 'account_exists',
                'target_id' => $auditTargetId,
                'company_id' => $auditCompanyId,
            ];
        }

        if ($result['failure'] !== null) {
            $invitation = $result['invitation'] ?? null;
            $targetId = $result['target_id'] ?? ($invitation instanceof CompanyInvitation ? (string) $invitation->getKey() : null);
            $companyId = $result['company_id'] ?? ($invitation instanceof CompanyInvitation ? (string) $invitation->company_id : null);

            $this->audit->record(
                AuditLogger::ACTION_REGISTER_FROM_INVITATION,
                AuditLogger::RESULT_FAILURE,
                targetType: $targetId !== null ? 'company_invitation' : null,
                targetId: $targetId,
                companyId: $companyId,
                metadata: ['reason' => $result['failure']],
            );

            if ($result['failure'] === 'account_exists') {
                throw new ConflictHttpException('An account with this email already exists. Log in to accept the invitation.');
            }

            if ($result['failure'] === 'email_mismatch') {
                throw ValidationException::withMessages([
                    'email' => ['The email address does not match the invitation.'],
                ]);
            }

            throw ValidationException::withMessages([
                'token' => ['The invitation is invalid or has expired.'],
            ]);
        }

        $user = $result['user'];
        $invitation = $result['invitation'];
        $company = $result['company'];

        $this->audit->record(
            AuditLogger::ACTION_REGISTER_FROM_INVITATION,
            AuditLogger::RESULT_SUCCESS,
            AuditLogger::ACTOR_USER,
            (string) $user->getKey(),
            'company_invitation',
            (string) $invitation->getKey(),
            (string) $company->getKey(),
            metadata: ['role' => $invitation->role->value],
        );

        return $user;
    }

    public function asController(RegisterFromInvitationAuthRequest $request): JsonResponse
    {
        $user = $this->handle(collect($request->validated()), (string) $request->ip());

        return (new UserResource($user))->response()->setStatusCode(201);
    }
}
