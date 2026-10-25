<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\ConversionSource;
use App\Models\FileConversionAttempt;
use Illuminate\Support\Facades\Storage;

final class ConversionSpool
{
    public function store(ConversionSource $source, FileConversionAttempt $attempt, string $body): array
    {
        $hash = hash('sha256', $body);
        $key = 'wiki-conversion-spool/'.$source->workspace_id.'/'.$source->id.'/'.$attempt->id.'/'.$hash.'.json';
        if (! Storage::disk($source->storage_disk)->put($key, $body, ['visibility' => 'private'])) {
            throw new ConversionException('conversion_spool_unavailable', true);
        }

        return ['key' => $key, 'sha256' => $hash];
    }

    public function read(ConversionSource $source, FileConversionAttempt $attempt): array
    {
        if ($attempt->callback_storage_key === null || $attempt->callback_sha256 === null) {
            throw new ConversionException('conversion_result_unavailable', true);
        }
        $disk = Storage::disk($source->storage_disk);
        if ($disk->size($attempt->callback_storage_key) > ConversionMemory::limit((int) config('wiki_conversion.provider_response_max_bytes', 8388608), 32)) {
            throw new ConversionException('conversion_spool_resource_limit', true);
        }
        $body = $disk->get($attempt->callback_storage_key);
        if (! is_string($body) || ! hash_equals($attempt->callback_sha256, hash('sha256', $body))) {
            throw new ConversionException('conversion_spool_checksum_mismatch', true);
        }
        try {
            $payload = json_decode($body, true, 64, JSON_THROW_ON_ERROR);
        } catch (\JsonException) {
            throw new ConversionException('conversion_spool_invalid');
        }
        if (! is_array($payload)) {
            throw new ConversionException('conversion_spool_invalid');
        }

        return $payload;
    }

    public function remove(ConversionSource $source, FileConversionAttempt $attempt): void
    {
        if ($attempt->callback_storage_key !== null && ! Storage::disk($source->storage_disk)->delete($attempt->callback_storage_key)) {
            throw new ConversionException('conversion_spool_cleanup_pending', true);
        }
    }

    public function recover(ConversionSource $source, FileConversionAttempt $attempt): bool
    {
        if ($attempt->callback_storage_key !== null || ! in_array($attempt->status, ['submitting', 'accepted', 'outcome_unknown'], true)) {
            return false;
        }
        $prefix = 'wiki-conversion-spool/'.$source->workspace_id.'/'.$source->id.'/'.$attempt->id;
        $files = Storage::disk($source->storage_disk)->files($prefix);
        if ($files === []) {
            return false;
        }
        if (count($files) !== 1 || preg_match('/\/([a-f0-9]{64})\.json$/D', $files[0], $match) !== 1) {
            throw new ConversionException('conversion_spool_result_conflict');
        }
        $attempt->callback_storage_key = $files[0];
        $attempt->callback_sha256 = $match[1];
        $payload = $this->read($source, $attempt);
        $values = ['status' => 'result_received', 'callback_storage_key' => $files[0], 'callback_sha256' => $match[1], 'callback_received_at' => now()];
        if ($attempt->provider === 'mistral') {
            $values['request_id'] = $payload['provider_request_id'] ?? $attempt->request_id;
        }
        if ($attempt->provider === 'elevenlabs' && ! isset($payload['retrieved_transcript'])) {
            $event = app(ElevenLabsWebhook::class)->decode($payload);
            if (($event['metadata']['invocation_id'] ?? null) !== $attempt->invocation_id || ($event['metadata']['file_id'] ?? null) !== $source->id || ($event['metadata']['conversion_attempt_id'] ?? null) !== $attempt->id || ! hash_equals($attempt->metadata['callback_nonce'] ?? '', $event['metadata']['nonce'] ?? '') || ($attempt->request_id !== null && $attempt->request_id !== $event['request_id'])) {
                throw new ConversionException('conversion_spool_correlation_invalid');
            }
            $values['request_id'] = $event['request_id'];
            $values['transcription_id'] = $event['transcription_id'];
        }
        $attempt->update($values);

        return true;
    }
}
