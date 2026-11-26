<?php

declare(strict_types=1);

namespace App\Actions\v1\User;

use App\Http\Requests\v1\User\GetUserRequest;
use App\Http\Resources\v1\Auth\UserResource;
use App\Models\User;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;

final class GetUserAction
{
    use AsAction;

    public function handle(User $user, string $userId): User
    {
        if (! $user->is_super_admin) {
            throw new AccessDeniedHttpException;
        }

        return User::query()->findOrFail($userId);
    }

    public function asController(GetUserRequest $request, string $user): UserResource
    {
        $actor = $request->user();
        assert($actor instanceof User);

        return new UserResource($this->handle($actor, $user));
    }
}
