<?php

declare(strict_types=1);

namespace App\Actions\v1\Auth;

use App\Http\Requests\v1\Auth\MeAuthRequest;
use App\Http\Resources\v1\Auth\UserResource;
use App\Models\User;
use Lorisleiva\Actions\Concerns\AsAction;

final class MeAuthAction
{
    use AsAction;

    public function handle(User $user): User
    {
        return $user;
    }

    public function asController(MeAuthRequest $request): UserResource
    {
        $user = $request->user();
        assert($user instanceof User);

        return new UserResource($this->handle($user));
    }
}
