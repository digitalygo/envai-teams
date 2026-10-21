<?php

declare(strict_types=1);

namespace App\Actions\v1\Company;

use App\Enums\CompanyRole;
use App\Http\Requests\v1\Company\StoreCompanyRequest;
use App\Http\Resources\v1\Company\CompanyResource;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Database\Eloquent\Collection as EloquentCollection;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\RateLimiter;
use Lorisleiva\Actions\Concerns\AsAction;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

final class StoreCompanyAction
{
    use AsAction;

    public function __construct(
        private readonly AuditLogger $audit,
    ) {}

    public function handle(Collection $data, User $user): Company
    {
        $rateLimitKey = 'company-create:'.$user->getKey();

        if (RateLimiter::tooManyAttempts($rateLimitKey, 10)) {
            $this->audit->record(
                AuditLogger::ACTION_COMPANY_CREATED,
                AuditLogger::RESULT_FAILURE,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                metadata: ['reason' => 'throttled'],
            );

            throw new TooManyRequestsHttpException(RateLimiter::availableIn($rateLimitKey));
        }

        RateLimiter::hit($rateLimitKey, 3600);

        [$company, $membership] = DB::transaction(function () use ($data, $user): array {
            $company = Company::query()->create([
                'name' => (string) $data->get('name'),
            ]);
            $company->forceFill(['created_by_user_id' => $user->getKey()])->save();

            $membership = CompanyMembership::query()->create([
                'company_id' => $company->getKey(),
                'user_id' => $user->getKey(),
                'role' => CompanyRole::Admin,
            ]);

            $this->audit->record(
                AuditLogger::ACTION_COMPANY_CREATED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company',
                (string) $company->getKey(),
                (string) $company->getKey(),
                metadata: ['role' => CompanyRole::Admin->value],
            );

            return [$company, $membership];
        });

        $company->setRelation('memberships', new EloquentCollection([$membership]));

        return $company;
    }

    public function asController(StoreCompanyRequest $request): JsonResponse
    {
        $user = $request->user();
        assert($user instanceof User);

        return (new CompanyResource($this->handle(collect($request->validated()), $user)))
            ->response()
            ->setStatusCode(201);
    }
}
