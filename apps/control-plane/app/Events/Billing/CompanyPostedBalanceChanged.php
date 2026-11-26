<?php

declare(strict_types=1);

namespace App\Events\Billing;

use Illuminate\Contracts\Events\ShouldDispatchAfterCommit;

final readonly class CompanyPostedBalanceChanged implements ShouldDispatchAfterCommit
{
    public function __construct(
        public string $companyId,
        public string $before,
        public string $after,
        public string $revision,
    ) {}
}
