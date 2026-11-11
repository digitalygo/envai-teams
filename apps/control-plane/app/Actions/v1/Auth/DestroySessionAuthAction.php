<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\DestroySessionAuthRequest;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\Auth;
use Lorisleiva\Actions\Concerns\AsAction;

final class DestroySessionAuthAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user): void
    {
        Auth::guard('web')->logout();

        session()->invalidate();
        session()->regenerateToken();

        $this->audit->record(
            AuditLogger::ACTION_LOGOUT,
            AuditLogger::RESULT_SUCCESS,
            AuditLogger::ACTOR_USER,
            (string) $user->getKey(),
            'user',
            (string) $user->getKey(),
        );
    }

    public function asController(DestroySessionAuthRequest $request): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        $this->handle($user);

        return response()->json(null, 204);
    }
}
