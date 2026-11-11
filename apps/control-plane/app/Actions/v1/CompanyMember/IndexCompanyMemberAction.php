<?php

declare(strict_types=1);

namespace App\Actions\v1\CompanyMember;

use App\Http\Requests\v1\CompanyMember\IndexCompanyMemberRequest;
use App\Http\Resources\v1\CompanyMember\CompanyMemberCollection;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Pagination\LengthAwarePaginator;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexCompanyMemberAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
    ) {}

    public function handle(User $user, string $companyId, int $perPage): LengthAwarePaginator
    {
        $company = $this->access->managedCompany($user, $companyId);

        return CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->with('user')
            ->orderBy('created_at')
            ->orderBy('id')
            ->paginate($perPage);
    }

    public function asController(IndexCompanyMemberRequest $request, string $company): CompanyMemberCollection
    {
        $user = $request->user();
        assert($user instanceof User);

        return new CompanyMemberCollection(
            $this->handle($user, $company, (int) ($request->validated()['per_page'] ?? 25)),
        );
    }
}
