<?php

declare(strict_types=1);

namespace App\Actions\v1\Company;

use App\Http\Requests\v1\Company\UpdateCompanyRequest;
use App\Http\Resources\v1\Company\CompanyResource;
use App\Models\Company;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class UpdateCompanyAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, User $user, string $companyId): Company
    {
        $this->access->managedCompany($user, $companyId);

        $company = DB::transaction(function () use ($data, $user, $companyId): Company {
            $company = $this->access->lockedCompany($companyId);
            $this->access->assertCompanyAdmin($user, $company);
            $company->update(['name' => (string) $data->get('name')]);

            $this->audit->record(
                AuditLogger::ACTION_COMPANY_UPDATED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company',
                (string) $company->getKey(),
                (string) $company->getKey(),
            );

            return $company;
        });

        return $this->access->visibleCompany($user, (string) $company->getKey());
    }

    public function asController(UpdateCompanyRequest $request, string $company): CompanyResource
    {
        $user = $request->user();
        assert($user instanceof User);

        return new CompanyResource($this->handle(collect($request->validated()), $user, $company));
    }
}
