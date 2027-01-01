<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Enums\CompanyRole;
use App\Http\Requests\v1\Auth\RegisterAuthRequest;
use App\Http\Resources\v1\Auth\UserResource;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\DisposableEmailDomains;
use Illuminate\Database\QueryException;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Validation\ValidationException;
use Lorisleiva\Actions\Concerns\AsAction;
use PDOException;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class RegisterAuthAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, string $ipAddress): User
    {
        $email = User::normalizeEmail((string) $data->get('email'));
        $rateLimitKey = 'auth-register:'.hash('sha256', $ipAddress);

        if (RateLimiter::tooManyAttempts($rateLimitKey, 5)) {
            $this->audit->record(
                AuditLogger::ACTION_REGISTER,
                AuditLogger::RESULT_FAILURE,
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        RateLimiter::hit($rateLimitKey, 300);
        app(DisposableEmailDomains::class)->assertAllowed($email);

        try {
            [$user, $company] = DB::transaction(function () use ($data, $email): array {
                $user = User::query()->create([
                    'name' => (string) $data->get('name'),
                    'email' => $email,
                    'password' => (string) $data->get('password'),
                ]);

                $company = Company::query()->create([
                    'name' => (string) $data->get('company_name'),
                ]);
                $company->forceFill(['created_by_user_id' => $user->getKey()])->save();

                CompanyMembership::query()->create([
                    'company_id' => $company->getKey(),
                    'user_id' => $user->getKey(),
                    'role' => CompanyRole::Admin,
                ]);

                return [$user, $company];
            });
        } catch (QueryException $exception) {
            $errorInfo = $exception->errorInfo;
            $previous = $exception->getPrevious();

            if ($errorInfo === null && $previous instanceof PDOException) {
                $errorInfo = $previous->errorInfo;
            }

            $sqlState = (string) ($errorInfo[0] ?? $exception->getCode());
            $driverMessage = (string) ($errorInfo[2] ?? '');
            $emailUniqueViolation = str_contains($driverMessage, 'users_email_normalized_unique')
                || str_contains($driverMessage, 'users_email_unique');

            if ($sqlState !== '23505' || ! $emailUniqueViolation) {
                throw $exception;
            }

            throw ValidationException::withMessages([
                'email' => ['The email has already been taken.'],
            ]);
        }

        $this->audit->record(
            AuditLogger::ACTION_REGISTER,
            AuditLogger::RESULT_SUCCESS,
            AuditLogger::ACTOR_USER,
            (string) $user->getKey(),
            'user',
            (string) $user->getKey(),
            (string) $company->getKey(),
            metadata: ['role' => CompanyRole::Admin->value, 'company_created' => true],
        );

        $user->sendEmailVerificationNotification();

        return $user;
    }

    public function asController(RegisterAuthRequest $request): JsonResponse
    {
        $user = $this->handle(collect($request->validated()), (string) $request->ip());

        return (new UserResource($user))->response()->setStatusCode(201);
    }
}
