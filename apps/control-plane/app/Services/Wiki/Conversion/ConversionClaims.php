<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\ChatAttachment;
use App\Models\ConversionSource;
use App\Models\FileConversionJob;
use App\Services\Billing\Integration\BillingIntegrationService;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class ConversionClaims
{
    public function __construct(private BillingIntegrationService $billing) {}

    public function acquire(string $id): ?FileConversionJob
    {
        $lookup = FileConversionJob::query()->findOrFail($id);

        return DB::transaction(function () use ($lookup): ?FileConversionJob {
            $source = ConversionOwner::find($lookup);
            ConversionOwner::lock($source);
            $source = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            $job = FileConversionJob::query()->lockForUpdate()->findOrFail($lookup->id);
            $databaseNow = $this->databaseNow();
            if ($job->status === 'completed' || ($job->status === 'withdrawn' && ($job->metadata['withdrawn_output_deleted'] ?? false)) || ($job->claim_token !== null && $job->lease_expires_at?->gt($databaseNow))) {
                return null;
            }
            if ($job->next_retry_at?->gt($databaseNow) || ($job->metadata['technical_retry_exhausted'] ?? false) || ($job->status === 'failed' && $job->next_retry_at === null)) {
                return null;
            }
            $previous = clone $job;
            $job->update(['claim_token' => (string) Str::uuid(), 'lease_expires_at' => $databaseNow->addSeconds((int) config('wiki_conversion.claim_seconds', 600)), 'fence' => $job->fence + 1, 'attempt_count' => $job->attempt_count + 1, 'status' => 'running', 'error_code' => null, 'next_retry_at' => null]);
            if (! $this->withdrawn($source)) {
                $source->update(['conversion_status' => 'running']);
            }
            $current = $job->fresh();
            $this->billing->refreshPreparedMistralOcrOwnership($source, $previous, $current, $databaseNow);

            return $current->fresh();
        });
    }

    public function renew(FileConversionJob $claim): void
    {
        DB::transaction(function () use ($claim): void {
            $current = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
            $databaseNow = $this->assertCurrent($claim, $current);
            $current->update(['lease_expires_at' => $databaseNow->addSeconds((int) config('wiki_conversion.claim_seconds', 600))]);
        });
    }

    public function assertCurrent(FileConversionJob $claim, FileConversionJob $current): CarbonImmutable
    {
        $databaseNow = $this->databaseNow();
        if ($current->claim_token !== $claim->claim_token || $current->fence !== $claim->fence || ! $current->lease_expires_at?->gt($databaseNow)) {
            throw new ConversionException('conversion_claim_lost', true);
        }

        return $databaseNow;
    }

    public function databaseNow(): CarbonImmutable
    {
        return CarbonImmutable::parse(DB::scalar(DB::getDriverName() === 'pgsql' ? 'SELECT clock_timestamp()' : 'SELECT CURRENT_TIMESTAMP'));
    }

    public function withdrawn(ConversionSource $source): bool
    {
        return $source->withdrawn_at !== null || in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true) || $source instanceof ChatAttachment && $source->expires_at->isPast();
    }
}
