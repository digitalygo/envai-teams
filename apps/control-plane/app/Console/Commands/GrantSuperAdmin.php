<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\GlobalAdminLock;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\DB;

final class GrantSuperAdmin extends Command
{
    protected $signature = 'envai:grant-super-admin {email : Normalized email of an existing user}';

    protected $description = 'Grant the global super admin flag to an existing user.';

    public function __construct(
        private readonly AuditLogger $audit,
        private readonly GlobalAdminLock $adminLock,
    ) {
        parent::__construct();
    }

    public function handle(): int
    {
        $email = User::normalizeEmail((string) $this->argument('email'));
        $user = User::query()->whereRaw('lower(btrim(email)) = ?', [$email])->first();

        if ($user === null) {
            $this->audit->record(
                AuditLogger::ACTION_SUPER_ADMIN_GRANTED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_SYSTEM,
                metadata: ['reason' => 'user_not_found', 'granted' => false],
            );

            $this->error('No user found with the provided email address.');

            return self::FAILURE;
        }

        return DB::transaction(function () use ($user): int {
            $this->adminLock->acquire();

            $lockedUser = $this->adminLock->lockTarget((string) $user->getKey());

            if ($lockedUser === null) {
                $this->error('The user no longer exists.');

                return self::FAILURE;
            }

            if ($this->adminLock->hasSuperAdmin()) {
                $this->audit->record(
                    AuditLogger::ACTION_SUPER_ADMIN_GRANTED,
                    AuditLogger::RESULT_FAILURE,
                    AuditLogger::ACTOR_SYSTEM,
                    targetType: 'user',
                    targetId: (string) $lockedUser->getKey(),
                    metadata: ['reason' => 'super_admin_exists', 'granted' => false],
                );

                $this->error('A super admin already exists. The first super admin bootstrap has already been completed.');

                return self::FAILURE;
            }

            $lockedUser->forceFill(['is_super_admin' => true])->save();

            $this->audit->record(
                AuditLogger::ACTION_SUPER_ADMIN_GRANTED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_SYSTEM,
                targetType: 'user',
                targetId: (string) $lockedUser->getKey(),
                metadata: ['granted' => true],
            );

            $this->info('Super admin granted to user '.$lockedUser->getKey().'.');

            return self::SUCCESS;
        });
    }
}
