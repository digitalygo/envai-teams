<?php

declare(strict_types=1);

namespace App\Actions\v1\User;

use App\Http\Requests\v1\User\UpdatePlatformRoleUserRequest;
use App\Http\Resources\v1\Auth\UserResource;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\GlobalAdminLock;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class UpdatePlatformRoleUserAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
        private readonly GlobalAdminLock $adminLock,
    ) {}

    public function handle(Collection $data, User $user, string $userId): User
    {
        $targetId = null;

        try {
            return DB::transaction(function () use ($data, $user, $userId, &$targetId): User {
                $this->adminLock->acquire();

                $actor = $this->adminLock->freshActor((string) $user->getKey());

                if ($actor === null || ! $actor->is_super_admin) {
                    throw new AccessDeniedHttpException;
                }

                $target = $this->adminLock->lockTarget($userId);

                if ($target === null) {
                    throw new NotFoundHttpException;
                }

                $targetId = (string) $target->getKey();
                $isSuperAdmin = (bool) $data->get('is_super_admin');

                if ($target->is_super_admin && ! $isSuperAdmin && ! $this->adminLock->otherSuperAdminExists($targetId)) {
                    throw new ConflictHttpException('The platform must retain at least one super admin.');
                }

                $target->forceFill(['is_super_admin' => $isSuperAdmin])->save();

                $this->audit->record(
                    AuditLogger::ACTION_PLATFORM_ROLE_UPDATED,
                    AuditLogger::RESULT_SUCCESS,
                    AuditLogger::ACTOR_USER,
                    (string) $actor->getKey(),
                    'user',
                    $targetId,
                    metadata: ['is_super_admin' => $target->is_super_admin],
                );

                return $target;
            });
        } catch (ConflictHttpException $exception) {
            $this->audit->record(
                AuditLogger::ACTION_PLATFORM_ROLE_UPDATED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'user',
                $targetId,
                metadata: ['reason' => 'last_super_admin'],
            );

            throw $exception;
        }
    }

    public function asController(UpdatePlatformRoleUserRequest $request, string $user): UserResource
    {
        $actor = $request->user();
        assert($actor instanceof User);

        return new UserResource($this->handle(collect($request->validated()), $actor, $user));
    }
}
