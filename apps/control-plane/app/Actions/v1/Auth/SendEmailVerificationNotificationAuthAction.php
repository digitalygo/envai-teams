<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\SendEmailVerificationNotificationAuthRequest;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\RateLimiter;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class SendEmailVerificationNotificationAuthAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user): void
    {
        $rateLimitKey = 'auth-email-verification:'.$user->getKey();

        if (RateLimiter::tooManyAttempts($rateLimitKey, 5)) {
            $this->audit->record(
                AuditLogger::ACTION_VERIFICATION_NOTIFICATION,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'user',
                (string) $user->getKey(),
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        RateLimiter::hit($rateLimitKey, 60);
        $alreadyVerified = $user->hasVerifiedEmail();

        if (! $alreadyVerified) {
            $user->sendEmailVerificationNotification();
        }

        $this->audit->record(
            AuditLogger::ACTION_VERIFICATION_NOTIFICATION,
            AuditLogger::RESULT_SUCCESS,
            AuditLogger::ACTOR_USER,
            (string) $user->getKey(),
            'user',
            (string) $user->getKey(),
            metadata: ['already_verified' => $alreadyVerified],
        );
    }

    public function asController(SendEmailVerificationNotificationAuthRequest $request): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        $this->handle($user);

        return response()->json([
            'data' => [
                'message' => 'A verification link has been sent if the email address is not verified.',
            ],
        ], 202);
    }
}
