<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\LoginAuthRequest;
use App\Http\Resources\v1\Auth\UserResource;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\RateLimiter;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class LoginAuthAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, string $ipAddress): User
    {
        $email = User::normalizeEmail((string) $data->get('email'));
        $rateLimitKey = 'auth-login:'.hash('sha256', $email.'|'.$ipAddress);

        if (RateLimiter::tooManyAttempts($rateLimitKey, 5)) {
            $this->audit->record(
                AuditLogger::ACTION_LOGIN,
                AuditLogger::RESULT_FAILURE,
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        $authenticated = Auth::guard('web')->attempt([
            'email' => $email,
            'password' => (string) $data->get('password'),
        ]);

        if (! $authenticated) {
            RateLimiter::hit($rateLimitKey, 60);

            $this->audit->record(
                AuditLogger::ACTION_LOGIN,
                AuditLogger::RESULT_FAILURE,
                metadata: ['reason' => 'invalid_credentials'],
            );

            throw new AuthenticationException('These credentials do not match our records.');
        }

        RateLimiter::clear($rateLimitKey);

        $user = Auth::guard('web')->user();
        assert($user instanceof User);

        $this->audit->record(
            AuditLogger::ACTION_LOGIN,
            AuditLogger::RESULT_SUCCESS,
            AuditLogger::ACTOR_USER,
            (string) $user->getKey(),
            'user',
            (string) $user->getKey(),
        );

        return $user;
    }

    public function asController(LoginAuthRequest $request): JsonResponse
    {
        $user = $this->handle(collect($request->validated()), (string) $request->ip());

        return (new UserResource($user))->response();
    }
}
