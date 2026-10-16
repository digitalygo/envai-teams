<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\ConversionSource;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use Illuminate\Support\Facades\DB;

final class ElevenLabsCallbackService
{
    public function __construct(private ElevenLabsWebhook $webhook, private ConversionSpool $spool) {}

    public function receive(string $rawBody, string $signature): array
    {
        if (strlen($rawBody) > ConversionMemory::limit((int) config('wiki_conversion.callback_max_bytes', 8388608), 32)) {
            throw new ConversionException('callback_body_too_large');
        }
        $event = $this->webhook->verify($rawBody, $signature, (string) config('wiki_conversion.elevenlabs.webhook_secret'), time(), (int) config('wiki_conversion.elevenlabs.signature_tolerance_seconds', 1800));
        $account = (string) config('wiki_conversion.elevenlabs.account_id');
        $attemptId = $event['metadata']['conversion_attempt_id'] ?? null;
        $attempt = is_string($attemptId) ? FileConversionAttempt::query()->whereKey($attemptId)->where('provider', 'elevenlabs')->where('provider_account', $account)->first() : null;
        if ($attempt === null) {
            throw new ConversionException('callback_attempt_not_found');
        }
        $job = FileConversionJob::query()->findOrFail($attempt->conversion_job_id);
        $source = ConversionOwner::find($job);
        $this->assertCorrelation($event, $attempt, $source);
        $hash = hash('sha256', $rawBody);
        $resultHash = hash('sha256', json_encode($event['transcript'], JSON_THROW_ON_ERROR));
        if ($attempt->callback_sha256 !== null) {
            if (! hash_equals($attempt->callback_sha256, $hash) && ! hash_equals($attempt->metadata['callback_result_sha256'] ?? '', $resultHash)) {
                throw new ConversionException('callback_result_conflict');
            }

            return ['accepted' => true, 'duplicate' => true];
        }
        $stored = $this->spool->store($source, $attempt, $rawBody);
        DB::transaction(function () use ($event, $source, $job, $attempt, $stored, $resultHash): void {
            ConversionOwner::lock($source);
            $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            $currentJob = FileConversionJob::query()->lockForUpdate()->findOrFail($job->id);
            $current = FileConversionAttempt::query()->lockForUpdate()->findOrFail($attempt->id);
            $this->assertCorrelation($event, $current, $source);
            if ($currentJob->active_attempt_id !== null && $currentJob->active_attempt_id !== $current->id) {
                throw new ConversionException('callback_attempt_superseded');
            }
            if ($current->callback_sha256 !== null) {
                if (! hash_equals($current->callback_sha256, $stored['sha256']) && ! hash_equals($current->metadata['callback_result_sha256'] ?? '', $resultHash)) {
                    throw new ConversionException('callback_result_conflict');
                }

                return;
            }
            $current->update(['request_id' => $event['request_id'], 'transcription_id' => $event['transcription_id'] ?? $current->transcription_id, 'status' => 'result_received', 'callback_storage_key' => $stored['key'], 'callback_sha256' => $stored['sha256'], 'callback_received_at' => now(), 'metadata' => [...$current->metadata, 'callback_type' => $event['type'], 'callback_result_sha256' => $resultHash]]);
            $databaseNow = app(ConversionClaims::class)->databaseNow();
            $currentJob->update(['provider_request_id' => $event['request_id'], 'transcription_id' => $event['transcription_id'] ?? $currentJob->transcription_id, 'next_retry_at' => $databaseNow, 'status' => $currentJob->claim_token !== null && $currentJob->lease_expires_at?->gt($databaseNow) ? $currentJob->status : 'queued', 'metadata' => [...$currentJob->metadata, 'failure_count' => 0, 'technical_retry_exhausted' => false]]);
            ConvertWikiSource::dispatchDurably($currentJob->id);
        });

        return ['accepted' => true, 'duplicate' => false];
    }

    private function assertCorrelation(array $event, FileConversionAttempt $attempt, ConversionSource $source): void
    {
        $metadata = $event['metadata'];
        $allowedStatus = in_array($attempt->status, ['submitting', 'accepted', 'outcome_unknown', 'result_received', 'completed'], true) || ($attempt->status === 'failed' && $attempt->callback_sha256 !== null);
        if (($metadata['file_id'] ?? null) !== $source->id || ($metadata['invocation_id'] ?? null) !== $attempt->invocation_id || ! is_string($metadata['nonce'] ?? null) || ! hash_equals($attempt->metadata['callback_nonce'] ?? '', $metadata['nonce']) || ! $allowedStatus) {
            throw new ConversionException('callback_correlation_invalid');
        }
        if ($attempt->request_id !== null && $attempt->request_id !== $event['request_id']) {
            throw new ConversionException('provider_request_identity_conflict');
        }
        if ($attempt->transcription_id !== null && $event['transcription_id'] !== null && $attempt->transcription_id !== $event['transcription_id']) {
            throw new ConversionException('provider_transcript_identity_conflict');
        }
    }
}
