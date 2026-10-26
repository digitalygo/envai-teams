<?php

declare(strict_types=1);

namespace App\Actions\v1\User;

use App\Http\Requests\v1\User\IndexUserRequest;
use App\Http\Resources\v1\User\UserCollection;
use App\Models\User;
use Illuminate\Pagination\LengthAwarePaginator;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;

final class IndexUserAction
{
    use AsAction;

    public function handle(User $user, int $perPage): LengthAwarePaginator
    {
        if (! $user->is_super_admin) {
            throw new AccessDeniedHttpException;
        }

        return User::query()
            ->orderBy('created_at')
            ->orderBy('id')
            ->paginate($perPage);
    }

    public function asController(IndexUserRequest $request): UserCollection
    {
        $user = $request->user();
        assert($user instanceof User);

        return new UserCollection($this->handle($user, (int) ($request->validated()['per_page'] ?? 25)));
    }
}
