<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Http;

final class ElevenLabsProvider
{
    public const MODEL = 'scribe_v3';

    public const LEGACY_MODEL = 'scribe_v2';

    public function assertConfigured(): void
    {
        foreach (['api_key', 'webhook_id', 'webhook_secret', 'account_id'] as $key) {
            if (! is_string(config('wiki_conversion.elevenlabs.'.$key)) || config('wiki_conversion.elevenlabs.'.$key) === '') {
                throw new ConversionException('elevenlabs_configuration_missing', true);
            }
        }
    }

    public function assertWithinLimits(ConvertedDocument $audio): void
    {
        $maximumBytes = (int) config('wiki_conversion.elevenlabs.max_audio_bytes', SourceUploadLimits::TRANSCRIPTION_BYTES);
        $maximumSeconds = (float) config('wiki_conversion.elevenlabs.max_audio_seconds', 36000);
        if ($maximumBytes <= 0 || $maximumSeconds <= 0 || $audio->bytes() > $maximumBytes || (float) ($audio->metadata['duration_seconds'] ?? INF) > $maximumSeconds) {
            throw new ConversionException('provider_limit_exceeded', true);
        }
    }

    public function submit(ConvertedDocument $audio, array $correlation, string $model = self::MODEL): array
    {
        $this->assertConfigured();
        $this->assertWithinLimits($audio);
        $stream = fopen($audio->path, 'rb');
        try {
            $response = Http::withHeaders(['xi-api-key' => (string) config('wiki_conversion.elevenlabs.api_key')])
                ->acceptJson()->connectTimeout(15)->timeout($audio->bytes() > SourceUploadLimits::STANDARD_BYTES ? 540 : 300)
                ->withOptions(['allow_redirects' => false, 'stream' => true])
                ->attach('file', $stream, $audio->metadata['media_type'] === 'audio/mpeg' ? 'audio.mp3' : 'audio.flac', ['Content-Type' => $audio->metadata['media_type']])
                ->post('https://api.elevenlabs.io/v1/speech-to-text?enable_logging='.(config('wiki_conversion.elevenlabs.enable_logging', true) ? 'true' : 'false'), [
                    'model_id' => $model,
                    'webhook' => 'true',
                    'webhook_id' => (string) config('wiki_conversion.elevenlabs.webhook_id'),
                    'webhook_metadata' => json_encode($correlation, JSON_THROW_ON_ERROR),
                    'use_multi_channel' => 'false',
                    'no_verbatim' => 'false',
                    'diarize' => 'false',
                    'tag_audio_events' => 'true',
                    'timestamps_granularity' => 'word',
                ]);
        } catch (ConnectionException) {
            throw new ConversionException('provider_submission_outcome_unknown', true);
        } finally {
            fclose($stream);
        }
        if ($response->serverError() || $response->redirect()) {
            throw new ConversionException('provider_submission_outcome_unknown', true, ProviderResponse::failureEvidence($response, 'elevenlabs'));
        }
        if (! in_array($response->status(), [200, 202], true)) {
            throw new ConversionException('elevenlabs_submit_http_'.$response->status(), in_array($response->status(), [408, 429], true), ProviderResponse::failureEvidence($response, 'elevenlabs'));
        }
        $body = ProviderResponse::json($response);
        if (! is_array($body) || ! is_string($body['request_id'] ?? null) || $body['request_id'] === '') {
            throw new ConversionException('provider_submission_outcome_unknown', true);
        }
        $transcriptionId = $body['transcription_id'] ?? null;
        if ($transcriptionId !== null && ! is_string($transcriptionId)) {
            throw new ConversionException('provider_submission_outcome_unknown', true);
        }

        return ['request_id' => $body['request_id'], 'transcription_id' => $transcriptionId];
    }

    public function retrieve(string $transcriptionId): array
    {
        $this->assertConfigured();
        if ($transcriptionId === '' || ! config('wiki_conversion.elevenlabs.enable_logging', true)) {
            throw new ConversionException('transcript_retrieval_unavailable', true);
        }
        $response = Http::withHeaders(['xi-api-key' => (string) config('wiki_conversion.elevenlabs.api_key')])
            ->acceptJson()->connectTimeout(15)->timeout(120)->withOptions(['allow_redirects' => false, 'stream' => true])
            ->get('https://api.elevenlabs.io/v1/speech-to-text/transcripts/'.rawurlencode($transcriptionId));
        if ($response->status() === 404) {
            throw new ConversionException('transcript_not_retrievable', true);
        }
        if (! $response->successful()) {
            throw new ConversionException('transcript_retrieval_failed', true);
        }

        return ProviderResponse::json($response);
    }
}
