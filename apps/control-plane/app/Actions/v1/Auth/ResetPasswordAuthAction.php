<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\ResetPasswordAuthRequest;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Auth\HumanSessionInvalidator;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Password;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Support\Str;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class ResetPasswordAuthAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
        private readonly HumanSessionInvalidator $sessions,
    ) {}

    public function handle(Collection $data, string $ipAddress): void
    {
        $rateLimitKey = 'auth-password-reset:'.hash('sha256', $ipAddress);

        if (RateLimiter::tooManyAttempts($rateLimitKey, 10)) {
            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        RateLimiter::hit($rateLimitKey, 60);

        $resetUser = null;

        $normalizedEmail = User::normalizeEmail((string) $data->get('email'));

        $status = DB::transaction(function () use ($data, $normalizedEmail, &$resetUser): string {
            $user = User::query()
                ->whereRaw('lower(btrim(email)) = ?', [$normalizedEmail])
                ->lockForUpdate()
                ->first();

            if ($user === null) {
                return Password::INVALID_USER;
            }

            return Password::broker()->reset([
                'email' => $normalizedEmail,
                'password' => (string) $data->get('password'),
                'token' => (string) $data->get('token'),
            ], function (User $user, string $password) use (&$resetUser): void {
                $user->forceFill([
                    'password' => $password,
                    'remember_token' => Str::random(60),
                ])->save();

                $this->sessions->invalidateAll($user);

                $resetUser = $user;
            });
        });

        if ($status !== Password::PASSWORD_RESET || ! $resetUser instanceof User) {
            $this->audit->record(
                AuditLogger::ACTION_PASSWORD_RESET,
                AuditLogger::RESULT_FAILURE,
                metadata: ['reason' => 'invalid_token'],
            );

            throw ValidationException::withMessages([
                'token' => ['This password reset token is invalid.'],
            ]);
        }

        $this->audit->record(
            AuditLogger::ACTION_PASSWORD_RESET,
            AuditLogger::RESULT_SUCCESS,
            targetType: 'user',
            targetId: (string) $resetUser->getKey(),
        );
    }

    public function asController(ResetPasswordAuthRequest $request): JsonResponse
    {
        $this->handle(collect($request->validated()), (string) $request->ip());

        return response()->json([
            'data' => [
                'message' => 'The password has been reset.',
            ],
        ]);
    }
}
