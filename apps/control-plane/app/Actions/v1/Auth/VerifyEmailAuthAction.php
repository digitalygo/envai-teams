<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\VerifyEmailAuthRequest;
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

    public function handle(string $id, string $hash): User
    {
        $user = User::query()->find($id);

        if (! $user instanceof User || ! hash_equals(sha1((string) $user->getEmailForVerification()), $hash)) {
            throw new AccessDeniedHttpException('This email verification link is invalid.');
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
        $this->handle($id, $hash);

        return response()->json([
            'data' => [
                'email_verified' => true,
            ],
        ]);
    }
}
