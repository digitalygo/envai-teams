<?php

declare(strict_types=1);

namespace App\Actions\v1\Company;

use App\Http\Requests\v1\Company\GetCompanyRequest;
use App\Http\Resources\v1\Company\CompanyResource;
use App\Models\Company;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Lorisleiva\Actions\Concerns\AsAction;

final class GetCompanyAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
    ) {}

    public function handle(User $user, string $companyId): Company
    {
        return $this->access->visibleCompany($user, $companyId);
    }

    public function asController(GetCompanyRequest $request, string $company): CompanyResource
    {
        $user = $request->user();
        assert($user instanceof User);

        return new CompanyResource($this->handle($user, $company));
    }
}
