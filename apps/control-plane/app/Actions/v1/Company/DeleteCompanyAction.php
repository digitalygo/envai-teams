<?php

declare(strict_types=1);

namespace App\Actions\v1\Company;

use App\Http\Requests\v1\Company\DeleteCompanyRequest;
use App\Http\Resources\v1\Cleanup\CleanupResource;
use App\Jobs\ProcessContentCleanup;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use Illuminate\Support\Facades\DB;
use Lorisleiva\Actions\Concerns\AsAction;

final class DeleteCompanyAction
{
    use AsAction;

    public function __construct(
        private readonly ContentCutService $cut,
        private readonly ContentCleanupService $cleanup,
        private readonly AuditLogger $audit,
    ) {}

    public function handle(User $user, string $companyId): array
    {
        return DB::transaction(function () use ($user, $companyId): array {
            $intents = $this->cut->deleteCompany($user, $companyId);

            $this->audit->record(
                AuditLogger::ACTION_COMPANY_DELETED,
                AuditLogger::RESULT_SUCCESS,
                AuditLogger::ACTOR_USER,
                (string) $user->getKey(),
                'company',
                $companyId,
                $companyId,
                null,
            );

            DB::afterCommit(static fn () => ProcessContentCleanup::dispatch());

            return $intents;
        });
    }

    public function asController(DeleteCompanyRequest $request, string $company): CleanupResource
    {
        $user = $request->user();
        assert($user instanceof User);

        $intents = $this->handle($user, $company);

        return new CleanupResource([
            'resource_type' => 'company',
            'resource_id' => $company,
            'cleanup' => $this->cleanup->describe($intents),
        ]);
    }
}
