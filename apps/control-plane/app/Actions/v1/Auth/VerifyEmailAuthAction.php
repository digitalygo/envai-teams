<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\VerifyEmailAuthRequest;
use App\Http\Resources\v1\Auth\UserResource;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Auth\Events\Verified;
use Illuminate\Http\JsonResponse;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;

final class VerifyEmailAuthAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user, string $id, string $hash): User
    {
        if ($user->getKey() !== $id || ! hash_equals(sha1($user->getEmailForVerification()), $hash)) {
            throw new AccessDeniedHttpException('This email verification link is invalid for the authenticated user.');
        }

        $alreadyVerified = $user->hasVerifiedEmail();

        if (! $alreadyVerified) {
            $user->markEmailAsVerified();

            event(new Verified($user));
        }

        $this->audit->record(
            AuditLogger::ACTION_EMAIL_VERIFIED,
            AuditLogger::RESULT_SUCCESS,
            AuditLogger::ACTOR_USER,
            (string) $user->getKey(),
            'user',
            (string) $user->getKey(),
            metadata: ['already_verified' => $alreadyVerified],
        );

        return $user;
    }

    public function asController(VerifyEmailAuthRequest $request, string $id, string $hash): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        return (new UserResource($this->handle($user, $id, $hash)))->response();
    }
}
