<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\ForgotPasswordAuthRequest;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Password;
use Illuminate\Support\Facades\RateLimiter;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class ForgotPasswordAuthAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, string $ipAddress): void
    {
        $email = User::normalizeEmail((string) $data->get('email'));
        $rateLimitKey = 'auth-password-forgot:'.hash('sha256', $email.'|'.$ipAddress);

        if (RateLimiter::tooManyAttempts($rateLimitKey, 5)) {
            $this->audit->record(
                AuditLogger::ACTION_PASSWORD_FORGOT,
                AuditLogger::RESULT_FAILURE,
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        RateLimiter::hit($rateLimitKey, 60);

        $user = User::query()->whereRaw('lower(btrim(email)) = ?', [$email])->first();
        $status = Password::broker()->sendResetLink(['email' => $email]);

        if ($status === Password::RESET_LINK_SENT) {
            $this->audit->record(
                AuditLogger::ACTION_PASSWORD_FORGOT,
                AuditLogger::RESULT_SUCCESS,
                targetType: $user === null ? null : 'user',
                targetId: $user === null ? null : (string) $user->getKey(),
            );

            return;
        }

        $this->audit->record(
            AuditLogger::ACTION_PASSWORD_FORGOT,
            AuditLogger::RESULT_FAILURE,
            targetType: $user === null ? null : 'user',
            targetId: $user === null ? null : (string) $user->getKey(),
            metadata: ['reason' => $status === Password::RESET_THROTTLED ? 'already_requested' : 'invalid_user'],
        );
    }

    public function asController(ForgotPasswordAuthRequest $request): JsonResponse
    {
        $this->handle(collect($request->validated()), (string) $request->ip());

        return response()->json([
            'data' => [
                'message' => 'If the email address exists, a password reset link has been sent.',
            ],
        ], 202);
    }
}
