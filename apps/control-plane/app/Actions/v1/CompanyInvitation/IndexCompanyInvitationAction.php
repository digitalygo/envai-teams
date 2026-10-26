<?php

declare(strict_types=1);

namespace App\Actions\v1\CompanyInvitation;

use App\Http\Requests\v1\CompanyInvitation\IndexCompanyInvitationRequest;
use App\Http\Resources\v1\CompanyInvitation\CompanyInvitationCollection;
use App\Models\CompanyInvitation;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Illuminate\Pagination\LengthAwarePaginator;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexCompanyInvitationAction
{
    use AsAction;

    public function __construct(
        private readonly TenancyAccess $access,
    ) {}

    public function handle(User $user, string $companyId, int $perPage): LengthAwarePaginator
    {
        $company = $this->access->managedCompany($user, $companyId);

        return CompanyInvitation::query()
            ->where('company_id', $company->getKey())
            ->orderBy('created_at')
            ->orderBy('id')
            ->paginate($perPage);
    }

    public function asController(IndexCompanyInvitationRequest $request, string $company): CompanyInvitationCollection
    {
        $user = $request->user();
        assert($user instanceof User);

        return new CompanyInvitationCollection(
            $this->handle($user, $company, (int) ($request->validated()['per_page'] ?? 25)),
        );
    }
}
