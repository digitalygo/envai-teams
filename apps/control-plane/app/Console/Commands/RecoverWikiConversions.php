<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionOwner;
use App\Services\Wiki\Conversion\ConversionSpool;
use Illuminate\Console\Command;

final class RecoverWikiConversions extends Command
{
    protected $signature = 'wiki:recover-conversions';

    protected $description = 'Dispatch durable conversion obligations without resubmitting uncertain provider calls';

    public function handle(): int
    {
        if (! ConvertWikiSource::hasDurableQueue()) {
            $this->error('async_queue_required');

            return self::FAILURE;
        }
        FileConversionAttempt::query()->where('status', 'completed')->whereNotNull('callback_storage_key')->orderBy('id')->chunkById(100, function ($attempts): void {
            foreach ($attempts as $attempt) {
                $job = FileConversionJob::query()->find($attempt->conversion_job_id);
                $source = $job === null ? null : ConversionOwner::find($job);
                if ($source !== null) {
                    app(ConversionSpool::class)->remove($source, $attempt);
                    $attempt->update(['callback_storage_key' => null]);
                }
            }
        });
        $databaseNow = app(ConversionClaims::class)->databaseNow();
        FileConversionJob::query()->where(function ($query) use ($databaseNow): void {
            $query->where('status', 'queued')
                ->orWhere(function ($expired) use ($databaseNow): void {
                    $expired->whereIn('status', ['running', 'outcome_unknown', 'withdrawn'])->whereNotNull('claim_token')->where('lease_expires_at', '<=', $databaseNow);
                })
                ->orWhereExists(function ($received): void {
                    $received->selectRaw('1')->from('file_conversion_attempts')->whereColumn('file_conversion_attempts.conversion_job_id', 'file_conversion_jobs.id')->where('file_conversion_attempts.status', 'result_received')->whereIn('file_conversion_jobs.status', ['queued', 'running', 'outcome_unknown']);
                })
                ->orWhere(function ($due) use ($databaseNow): void {
                    $due->whereIn('status', ['running', 'outcome_unknown', 'failed', 'withdrawn'])->whereNotNull('next_retry_at')->where('next_retry_at', '<=', $databaseNow);
                });
        })->where(function ($query) use ($databaseNow): void {
            $query->whereNull('next_retry_at')->orWhere('next_retry_at', '<=', $databaseNow);
        })->where(function ($query) use ($databaseNow): void {
            $query->whereNull('claim_token')->orWhere('lease_expires_at', '<=', $databaseNow);
        })->orderBy('id')->chunkById(100, function ($jobs): void {
            foreach ($jobs as $job) {
                ConvertWikiSource::dispatchDurably($job->id);
            }
        });

        return self::SUCCESS;
    }
}
