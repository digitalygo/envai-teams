<?php

declare(strict_types=1);

namespace App\Actions\v1\Company;

use App\Http\Requests\v1\Company\IndexCompanyRequest;
use App\Http\Resources\v1\Company\CompanyCollection;
use App\Models\Company;
use App\Models\User;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Database\Eloquent\Relations\HasMany;
use Illuminate\Pagination\LengthAwarePaginator;
use Lorisleiva\Actions\Concerns\AsAction;

final class IndexCompanyAction
{
    use AsAction;

    public function handle(User $user, int $perPage): LengthAwarePaginator
    {
        $query = Company::query()->orderBy('created_at')->orderBy('id');

        if (! $user->is_super_admin) {
            $query->whereHas('memberships', static fn (Builder $memberships): Builder => $memberships
                ->where('user_id', $user->getKey()))
                ->with(['memberships' => static fn (HasMany $memberships): HasMany => $memberships
                    ->where('user_id', $user->getKey())]);
        }

        return $query->paginate($perPage);
    }

    public function asController(IndexCompanyRequest $request): CompanyCollection
    {
        $user = $request->user();
        assert($user instanceof User);

        return new CompanyCollection($this->handle($user, (int) ($request->validated()['per_page'] ?? 25)));
    }
}
