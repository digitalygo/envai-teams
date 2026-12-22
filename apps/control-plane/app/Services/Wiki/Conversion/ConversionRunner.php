<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\ChatAttachment;
use App\Models\ConversionSource;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Services\Billing\BillingException;
use App\Services\Billing\Integration\BillingIntegrationService;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;

final class ConversionRunner
{
    public function __construct(
        private ConversionClaims $claims,
        private ConversionAttempts $attempts,
        private ConversionCompletion $completion,
        private ConversionSpool $spool,
        private NativeTextConverter $text,
        private CsvConverter $csv,
        private XlsxConverter $xlsx,
        private AudioPreparer $audio,
        private ElevenLabsProvider $elevenlabs,
        private ElevenLabsWebhook $webhook,
        private TranscriptRenderer $transcripts,
        private MistralOcrProvider $mistral,
        private MistralOcrRenderer $ocr,
        private PdfPageInspector $pdf,
        private UsageRecorder $usage,
        private OriginalSourceStorage $originals,
        private BillingIntegrationService $billing,
    ) {}

    public function run(string $jobId): void
    {
        $claim = $this->claims->acquire($jobId);
        if ($claim === null) {
            return;
        }
        $source = ConversionOwner::find($claim);
        $inputPath = null;
        $document = null;
        try {
            $attempt = $this->attempts->latest($claim);
            if ($attempt !== null) {
                $this->spool->recover($source, $attempt);
                $attempt->refresh();
            }
            if ($attempt?->callback_storage_key !== null && in_array($attempt->status, ['result_received', 'completed', 'failed'], true)) {
                $document = $this->result($source, $attempt);
            }
            $receipt = $this->completion->receipt($source, $claim);
            if ($receipt !== null) {
                $this->completion->completeReceipt($source, $claim, $receipt, $document?->metadata ?? []);
                $this->cleanSpool($source, $attempt);

                return;
            }
            if ($this->claims->withdrawn($source->fresh())) {
                $this->completion->withdraw($source, $claim);
                $this->cleanSpool($source, $attempt);

                return;
            }
            if ($document !== null) {
                $this->completion->publish($source, $claim, $document);
                $this->cleanSpool($source, $attempt);

                return;
            }
            if ($attempt !== null && $attempt->status !== 'prepared') {
                if ($attempt->status === 'failed') {
                    throw new ConversionException('provider_attempt_failed_requires_explicit_retry');
                }
                if ($attempt->provider === 'elevenlabs' && $attempt->transcription_id !== null && config('wiki_conversion.elevenlabs.enable_logging', true)) {
                    $retrieved = $this->elevenlabs->retrieve($attempt->transcription_id);
                    $this->persistResult($source, $attempt, ['retrieved_transcript' => $retrieved]);
                    $document = $this->result($source, $attempt->fresh());
                    $this->completion->publish($source, $claim, $document);
                    $this->cleanSpool($source, $attempt->fresh());

                    return;
                }
                if (in_array($attempt->status, ['submitting', 'outcome_unknown'], true)) {
                    $this->attempts->unknown($attempt);
                }
                $this->waitForResult($claim, $attempt->status === 'accepted' ? 'provider_callback_pending' : 'provider_submission_outcome_unknown');

                return;
            }
            $format = $source->metadata['format'] ?? strtolower(pathinfo($source->original_name, PATHINFO_EXTENSION));
            $inputPath = $this->download($source, $claim, SourceUploadLimits::bytes($format, $source instanceof WikiSource));
            if (in_array($format, ['md', 'txt', 'csv', 'xlsx'], true)) {
                $heartbeat = $this->heartbeat($source, $claim);
                $document = match ($format) {
                    'md', 'txt' => $this->text->convert($inputPath, $source->metadata['encoding'] ?? null, $heartbeat),
                    'csv' => $this->csv->convert($inputPath, $source->metadata['encoding'] ?? null, $source->metadata['delimiter'] ?? null, $heartbeat),
                    'xlsx' => $this->xlsx->convert($inputPath, $heartbeat),
                };
                $this->completion->publish($source, $claim, $document);

                return;
            }
            if (in_array($format, ['pdf', 'docx'], true)) {
                $document = $this->submitOcr($source, $claim, $inputPath, $format);
                $this->completion->publish($source, $claim, $document);
                $this->cleanSpool($source, $this->attempts->latest($claim->fresh()));

                return;
            }
            if (! in_array($format, ['mp3', 'mp4'], true)) {
                throw new ConversionException('unsupported_source_format');
            }
            $this->submitAudio($source, $claim, $inputPath, $format);
        } catch (BillingException $exception) {
            $attempt = $this->attempts->latest($claim);

            if ($attempt !== null && $attempt->status !== 'prepared') {
                throw $exception;
            }

            if ($exception->status === 402) {
                $this->billing->recordDenial(
                    $exception,
                    (string) $source->project_id,
                    (string) $source->api_key_id,
                    (string) $source->workspace_id,
                    $source instanceof ChatAttachment ? (string) $source->chat_id : null,
                    null,
                );
            }
            $this->fail($source, $claim, new ConversionException($exception->errorCode));
        } catch (ConversionException|WikiException $exception) {
            $this->fail($source, $claim, $exception);
        } catch (\Throwable $exception) {
            $attempt = $this->attempts->latest($claim);
            if ($attempt !== null && $attempt->status === 'submitting') {
                $this->attempts->unknown($attempt);
            }
            $this->fail($source, $claim, new ConversionException('conversion_infrastructure_failure', true));
            throw $exception;
        } finally {
            if ($inputPath !== null && is_file($inputPath)) {
                unlink($inputPath);
            }
            $document?->remove();
        }
    }

    private function submitAudio(ConversionSource $source, FileConversionJob $claim, string $path, string $format): void
    {
        $this->elevenlabs->assertConfigured();
        $audio = $this->audio->prepare($path, $format, $this->heartbeat($source, $claim));
        try {
            $this->elevenlabs->assertWithinLimits($audio);
            $attempt = $this->attempts->prepare($source, $claim, 'elevenlabs', ['audio' => $audio->metadata]);
            $this->attempts->begin($source, $claim, $attempt);
            $acknowledgement = $this->elevenlabs->submit($audio, ['conversion_attempt_id' => $attempt->id, 'file_id' => $source->id, 'invocation_id' => $attempt->invocation_id, 'nonce' => $attempt->metadata['callback_nonce']], $attempt->metadata['requested_model'] ?? ElevenLabsProvider::LEGACY_MODEL);
            $this->attempts->acknowledge($attempt, $acknowledgement);
            $fresh = $attempt->fresh();
            if ($fresh->status === 'result_received') {
                $document = $this->result($source, $fresh);
                try {
                    $this->completion->publish($source, $claim, $document);
                    $this->cleanSpool($source, $fresh);
                } finally {
                    $document->remove();
                }
            } else {
                $this->waitForResult($claim, 'provider_callback_pending', $acknowledgement);
            }
        } finally {
            $audio->remove();
        }
    }

    private function submitOcr(ConversionSource $source, FileConversionJob $claim, string $path, string $format): ConvertedDocument
    {
        $this->mistral->assertConfigured($source->byte_size);
        $prepared = $format === 'pdf' ? app(PdfDocumentPreparer::class)->prepare($path) : null;
        try {
            $expectedPages = $prepared?->metadata['pages'];
            $providerBytes = $prepared?->bytes() ?? $source->byte_size;
            $this->mistral->assertConfigured($providerBytes);
            $url = ($prepared?->metadata['prepared'] ?? false) ? $this->originals->preparedUrl($source, $prepared) : $this->originals->temporaryUrl($source);
        } finally {
            $prepared?->remove();
        }
        $attempt = $this->attempts->prepare($source, $claim, 'mistral', ['expected_pdf_pages' => $expectedPages, 'completeness_basis' => $expectedPages === null ? 'provider_all_pages' : 'original_pdf_page_count']);
        $this->attempts->begin($source, $claim, $attempt);
        $response = $this->mistral->submit($url, $providerBytes);
        $this->persistResult($source, $attempt, ['ocr_response' => $response['response'], 'provider_request_id' => $response['request_id']]);

        return $this->result($source, $attempt->fresh());
    }

    private function result(ConversionSource $source, FileConversionAttempt $attempt): ConvertedDocument
    {
        $payload = $this->spool->read($source, $attempt);
        if ($attempt->provider === 'mistral') {
            $response = $payload['ocr_response'] ?? [];
            $this->recordOcrUsage($attempt, $response);
            if (isset($attempt->metadata['expected_pdf_pages']) && count($response['pages'] ?? []) !== $attempt->metadata['expected_pdf_pages']) {
                throw new ConversionException('incomplete_ocr_original_pages');
            }

            return $this->ocr->convert($response);
        }
        $transcript = $payload['retrieved_transcript'] ?? $this->webhook->decode($payload)['transcript'];
        $duration = $transcript['audio_duration_secs'] ?? null;
        $usage = is_numeric($duration) && is_finite((float) $duration) && $duration >= 0 ? ['audio_duration_secs' => (string) $duration, 'duration_provenance' => 'provider_reported'] : [];
        $requestedModel = $attempt->metadata['requested_model'] ?? ElevenLabsProvider::LEGACY_MODEL;
        $this->attempts->recordResult($attempt, $usage, $transcript['model_id'] ?? $requestedModel);

        return $this->transcripts->convert($transcript, $attempt->metadata['audio'] ?? [], $requestedModel);
    }

    private function recordOcrUsage(FileConversionAttempt $attempt, array $response): void
    {
        $usage = is_array($response['usage_info'] ?? null) ? array_intersect_key($response['usage_info'], array_flip(['pages_processed', 'doc_size_bytes'])) : [];
        $this->attempts->recordResult($attempt, $usage, $response['model'] ?? null);
    }

    private function persistResult(ConversionSource $source, FileConversionAttempt $attempt, array $result): void
    {
        $stored = $this->spool->store($source, $attempt, json_encode($result, JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR));
        $attempt->update(['status' => 'result_received', 'callback_storage_key' => $stored['key'], 'callback_sha256' => $stored['sha256'], 'callback_received_at' => now(), 'request_id' => $result['provider_request_id'] ?? $attempt->request_id]);
    }

    private function download(ConversionSource $source, FileConversionJob $claim, int $maximumBytes): string
    {
        $input = $this->originals->readStream($source);
        if (! is_resource($input)) {
            throw new ConversionException('original_unavailable', true);
        }
        $path = TemporaryDocument::create();
        $output = fopen($path, 'wb');
        $hash = hash_init('sha256');
        $size = 0;
        $heartbeat = 0;
        try {
            while (! feof($input)) {
                $chunk = fread($input, 1048576);
                if ($chunk === false) {
                    throw new ConversionException('original_read_failed', true);
                }
                $size += strlen($chunk);
                if ($size > $maximumBytes || $size > $source->byte_size) {
                    throw new ConversionException('original_size_mismatch');
                }
                hash_update($hash, $chunk);
                TemporaryDocument::write($output, $chunk);
                if (time() - $heartbeat >= 10) {
                    $this->claims->renew($claim);
                    $heartbeat = time();
                }
            }
            if ($size !== $source->byte_size || ! hash_equals($source->original_sha256, hash_final($hash))) {
                throw new ConversionException('original_checksum_mismatch');
            }
        } catch (\Throwable $exception) {
            unlink($path);
            throw $exception;
        } finally {
            fclose($input);
            fclose($output);
        }

        return $path;
    }

    private function waitForResult(FileConversionJob $claim, string $reason, array $identifiers = []): void
    {
        DB::transaction(function () use ($claim, $reason, $identifiers): void {
            $job = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
            $this->claims->assertCurrent($claim, $job);
            $transcriptionId = $identifiers['transcription_id'] ?? $job->transcription_id;
            $job->update(['status' => $reason === 'provider_callback_pending' ? 'running' : 'outcome_unknown', 'error_code' => $reason, 'provider_request_id' => $identifiers['request_id'] ?? $job->provider_request_id, 'transcription_id' => $transcriptionId, 'claim_token' => null, 'lease_expires_at' => null, 'next_retry_at' => $transcriptionId === null ? null : $this->claims->databaseNow()->addSeconds((int) config('wiki_conversion.callback_wait_seconds', 900))]);
        });
    }

    private function fail(ConversionSource $source, FileConversionJob $claim, ConversionException|WikiException $exception): void
    {
        $reason = $exception instanceof ConversionException ? $exception->reason : $exception->errorCode;
        if ($reason === 'conversion_claim_lost') {
            return;
        }
        try {
            DB::transaction(function () use ($source, $claim, $reason, $exception): void {
                ConversionOwner::lock($source);
                $currentSource = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
                $job = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
                $attempt = FileConversionAttempt::query()->where('conversion_job_id', $job->id)->orderByDesc('id')->lockForUpdate()->first();
                $this->claims->assertCurrent($claim, $job);
                if ($attempt !== null && $attempt->status === 'submitting') {
                    if (preg_match('/_http_4[0-9]{2}$/D', $reason) === 1 && ! str_ends_with($reason, '_408')) {
                        $attempt->update(['status' => 'failed']);
                        $this->usage->mark($attempt->invocation_id, 'failed', ['error_code' => $reason]);
                    } else {
                        $this->attempts->unknown($attempt);
                    }
                }
                if ($attempt !== null && $exception instanceof ConversionException && $exception->providerEvidence !== []) {
                    $evidence = $exception->providerEvidence;
                    $this->usage->observe($attempt->invocation_id, 'partial_error:'.hash('sha256', json_encode($evidence, JSON_THROW_ON_ERROR)), ['provenance' => 'unknown', 'amount' => null, 'units' => $evidence['usage'], 'reason' => 'partial_usage_on_provider_error']);
                    $this->usage->mark($attempt->invocation_id, $attempt->fresh()->status === 'failed' ? 'failed' : 'outcome_unknown', ['usage' => $evidence['usage'], 'resolved_model' => $evidence['resolved_model'], 'error_code' => $reason]);
                }
                $unknown = $attempt !== null && in_array($attempt->fresh()->status, ['submitting', 'accepted', 'outcome_unknown'], true);
                $withdrawn = $this->claims->withdrawn($currentSource);
                $recoverable = $exception instanceof ConversionException ? $exception->recoverable : $exception->status >= 500;
                if (! $recoverable && $attempt?->fresh()->status === 'result_received') {
                    $attempt->update(['status' => 'failed']);
                }
                $failureCount = ($job->metadata['failure_count'] ?? 0) + 1;
                $knownRetrieval = $attempt?->transcription_id !== null && in_array($reason, ['transcript_retrieval_failed', 'conversion_infrastructure_failure'], true);
                $retry = $recoverable && (! $withdrawn || $job->output_handle !== null || isset($job->metadata['result_sha256'])) && (! $unknown || $knownRetrieval) && $failureCount < (int) config('wiki_conversion.max_technical_attempts', 3) && $reason !== 'transcript_not_retrievable';
                if (! $retry) {
                    $this->attempts->cancelUnsubmitted($job);
                    $this->usage->closeScope('upload', ConversionOwner::scopeId($source));
                }
                $this->claims->assertCurrent($claim, $job);
                $job->update(['status' => $withdrawn ? 'withdrawn' : ($unknown ? 'outcome_unknown' : 'failed'), 'error_code' => $reason, 'claim_token' => null, 'lease_expires_at' => null, 'next_retry_at' => $retry ? $this->claims->databaseNow()->addSeconds(15 * (2 ** min($failureCount - 1, 6))) : null, 'metadata' => [...$job->metadata, 'recoverable' => $recoverable, 'failure_count' => $failureCount, 'technical_retry_exhausted' => $recoverable && $failureCount >= (int) config('wiki_conversion.max_technical_attempts', 3)]]);
                if (! $withdrawn) {
                    $currentSource->update($currentSource instanceof ChatAttachment ? ['conversion_status' => $unknown ? 'running' : 'failed'] : ['conversion_status' => $unknown ? 'running' : 'failed', 'indexing_status' => $unknown ? 'pending_conversion' : 'failed']);
                }
            });
        } catch (ConversionException $failure) {
            if ($failure->reason !== 'conversion_claim_lost') {
                throw $failure;
            }
        }
    }

    private function cleanSpool(ConversionSource $source, ?FileConversionAttempt $attempt): void
    {
        if ($attempt?->callback_storage_key !== null) {
            $this->spool->remove($source, $attempt);
            $attempt->update(['callback_storage_key' => null, 'status' => 'completed']);
        }
    }

    private function heartbeat(ConversionSource $source, FileConversionJob $claim): \Closure
    {
        $lastHeartbeat = 0;

        return function () use ($source, $claim, &$lastHeartbeat): void {
            if (time() - $lastHeartbeat >= 10) {
                $this->claims->renew($claim);
                if ($this->claims->withdrawn($source->fresh())) {
                    throw new ConversionException('source_withdrawn');
                }
                $lastHeartbeat = time();
            }
        };
    }
}
