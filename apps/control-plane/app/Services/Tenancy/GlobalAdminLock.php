<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use App\Models\User;
use Illuminate\Support\Facades\DB;

final class GlobalAdminLock
{
    private const LOCK_NAMESPACE = 1162763841;

    private const LOCK_ID = 41;

    public function acquire(): void
    {
        DB::select('SELECT pg_advisory_xact_lock(?, ?)', [
            self::LOCK_NAMESPACE,
            self::LOCK_ID,
        ]);
    }

    public function freshActor(string $userId): ?User
    {
        return User::query()->find($userId);
    }

    public function lockTarget(string $userId): ?User
    {
        return User::query()->whereKey($userId)->lockForUpdate()->first();
    }

    public function otherSuperAdminExists(string $userId): bool
    {
        return User::query()
            ->where('is_super_admin', true)
            ->whereKeyNot($userId)
            ->exists();
    }

    public function hasSuperAdmin(): bool
    {
        return User::query()->where('is_super_admin', true)->exists();
    }
}
