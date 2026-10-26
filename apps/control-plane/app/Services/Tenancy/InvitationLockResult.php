<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\User;

final readonly class InvitationLockResult
{
    public function __construct(
        public ?CompanyInvitation $invitation,
        public ?Company $company,
        public ?User $inviter,
        public ?string $failure,
    ) {}

    public static function success(CompanyInvitation $invitation, Company $company, User $inviter): self
    {
        return new self($invitation, $company, $inviter, null);
    }

    public static function failure(?CompanyInvitation $invitation, ?Company $company, string $failure): self
    {
        return new self($invitation, $company, null, $failure);
    }

    public function failed(): bool
    {
        return $this->failure !== null;
    }
}
