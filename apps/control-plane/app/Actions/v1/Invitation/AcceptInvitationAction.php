<?php

declare(strict_types=1);

namespace App\Actions\v1\Invitation;

use App\Enums\CompanyInvitationStatus;
use App\Http\Requests\v1\Invitation\AcceptInvitationRequest;
use App\Http\Resources\v1\Auth\UserResource;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\InvitationLock;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class AcceptInvitationAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
        private readonly InvitationLock $invitations,
    ) {}

    public function handle(Collection $data, User $user): User
    {
        $rateLimitKey = 'invitation-accept:'.$user->getKey();

        if (RateLimiter::tooManyAttempts($rateLimitKey, 10)) {
            $this->audit->record(
                AuditLogger::ACTION_INVITATION_ACCEPTED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        RateLimiter::hit($rateLimitKey, 300);

        $tokenHash = hash('sha256', (string) $data->get('token'));

        $result = DB::transaction(function () use ($tokenHash, $user): array {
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

            if ($invitation->email !== User::normalizeEmail($user->email)) {
                return ['failure' => 'email_mismatch', 'invitation' => $invitation, 'company' => $company];
            }

            $lockedUser = User::query()->whereKey($user->getKey())->lockForUpdate()->first();

            if (! $lockedUser instanceof User) {
                return ['failure' => 'invalid_or_expired', 'invitation' => $invitation, 'company' => $company];
            }

            $existing = CompanyMembership::query()
                ->where('company_id', $company->getKey())
                ->where('user_id', $lockedUser->getKey())
                ->first();

            if ($existing !== null) {
                return ['failure' => 'already_member', 'invitation' => $invitation, 'company' => $company];
            }

            CompanyMembership::query()->create([
                'company_id' => $company->getKey(),
                'user_id' => $lockedUser->getKey(),
                'role' => $invitation->role,
            ]);

            if (! $lockedUser->hasVerifiedEmail()) {
                $lockedUser->forceFill(['email_verified_at' => now()])->save();
            }

            $invitation->forceFill([
                'status' => CompanyInvitationStatus::Accepted,
                'accepted_user_id' => $lockedUser->getKey(),
                'accepted_at' => now(),
            ])->save();

            $this->audit->record(
                AuditLogger::ACTION_INVITATION_ACCEPTED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $lockedUser->getKey(),
                'company_invitation',
                (string) $invitation->getKey(),
                (string) $company->getKey(),
                metadata: [
                    'role' => $invitation->role->value,
                    'email_verified' => $lockedUser->hasVerifiedEmail(),
                ],
            );

            return ['failure' => null, 'user' => $lockedUser, 'invitation' => $invitation, 'company' => $company];
        });

        if ($result['failure'] !== null) {
            $invitation = $result['invitation'] ?? null;
            $company = $result['company'] ?? null;

            $this->audit->record(
                AuditLogger::ACTION_INVITATION_ACCEPTED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                $invitation === null ? null : 'company_invitation',
                $invitation === null ? null : (string) $invitation->getKey(),
                $company === null ? null : (string) $company->getKey(),
                metadata: ['reason' => $result['failure']],
            );

            if ($result['failure'] === 'already_member') {
                throw new ConflictHttpException('You are already a member of this company.');
            }

            throw ValidationException::withMessages([
                'token' => ['The invitation is invalid or has expired.'],
            ]);
        }

        return $result['user'];
    }

    public function asController(AcceptInvitationRequest $request): UserResource
    {
        $user = $request->user();
        assert($user instanceof User);

        return new UserResource($this->handle(collect($request->validated()), $user));
    }
}
