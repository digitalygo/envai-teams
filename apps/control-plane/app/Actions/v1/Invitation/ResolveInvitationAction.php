<?php

declare(strict_types=1);

namespace App\Actions\v1\Invitation;

use App\Http\Requests\v1\Invitation\ResolveInvitationRequest;
use App\Http\Resources\v1\Invitation\InvitationResolutionResource;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\InvitationLock;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class ResolveInvitationAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
        private readonly InvitationLock $invitations,
    ) {}

    public function handle(Collection $data, string $ipAddress): array
    {
        $rateLimitKey = 'invitation-resolve:'.hash('sha256', $ipAddress);

        if (RateLimiter::tooManyAttempts($rateLimitKey, 30)) {
            $this->audit->record(
                AuditLogger::ACTION_INVITATION_RESOLVED,
                AuditLogger::RESULT_FAILURE,
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        RateLimiter::hit($rateLimitKey, 60);

        $tokenHash = hash('sha256', (string) $data->get('token'));

        $result = DB::transaction(function () use ($tokenHash): array {
            $locked = $this->invitations->lockPending($tokenHash);

            if ($locked->failed()) {
                return ['failure' => $locked->failure];
            }

            $email = User::normalizeEmail((string) $locked->invitation->email);

            return [
                'failure' => null,
                'email' => $email,
                'account_exists' => User::query()
                    ->whereRaw('lower(btrim(email)) = ?', [$email])
                    ->exists(),
            ];
        });

        if ($result['failure'] !== null) {
            $this->audit->record(
                AuditLogger::ACTION_INVITATION_RESOLVED,
                AuditLogger::RESULT_FAILURE,
                metadata: ['reason' => $result['failure']],
            );

            throw ValidationException::withMessages([
                'token' => ['The invitation is invalid or has expired.'],
            ]);
        }

        $this->audit->record(
            AuditLogger::ACTION_INVITATION_RESOLVED,
            AuditLogger::RESULT_SUCCESS,
            metadata: ['account_exists' => $result['account_exists']],
        );

        return [
            'email' => $result['email'],
            'account_exists' => $result['account_exists'],
        ];
    }

    public function asController(ResolveInvitationRequest $request): JsonResponse
    {
        return (new InvitationResolutionResource(
            $this->handle(collect($request->validated()), (string) $request->ip()),
        ))->response()->header('Cache-Control', 'private, no-store');
    }
}
