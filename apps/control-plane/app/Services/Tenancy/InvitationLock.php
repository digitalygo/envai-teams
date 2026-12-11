<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\User;

final class InvitationLock
{
    public function lockPending(string $tokenHash): InvitationLockResult
    {
        $preview = CompanyInvitation::query()
            ->where('token_hash', $tokenHash)
            ->first();

        if ($preview === null) {
            return InvitationLockResult::failure(null, null, 'invalid_or_expired');
        }

        $company = Company::query()
            ->whereKey($preview->company_id)
            ->lockForUpdate()
            ->first();

        if ($company === null) {
            return InvitationLockResult::failure($preview, null, 'company_unavailable');
        }

        $invitation = CompanyInvitation::query()
            ->whereKey($preview->getKey())
            ->where('token_hash', $tokenHash)
            ->lockForUpdate()
            ->first();

        if ($invitation === null
            || $invitation->company_id !== $company->getKey()
            || $invitation->status !== CompanyInvitationStatus::Pending
            || $invitation->expires_at->lessThanOrEqualTo(now())) {
            return InvitationLockResult::failure($invitation, $company, 'invalid_or_expired');
        }

        $inviter = $invitation->invited_by_user_id === null
            ? null
            : User::query()->lockForUpdate()->find($invitation->invited_by_user_id);

        if ($inviter === null || ! $this->inviterCanInvite($inviter, $company)) {
            return InvitationLockResult::failure($invitation, $company, 'inviter_unauthorized');
        }

        return InvitationLockResult::success($invitation, $company, $inviter);
    }

    private function inviterCanInvite(User $inviter, Company $company): bool
    {
        if ($inviter->is_super_admin) {
            return true;
        }

        return CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $inviter->getKey())
            ->where('role', CompanyRole::Admin->value)
            ->exists();
    }
}
