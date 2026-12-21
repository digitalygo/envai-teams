<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class TranscriptRenderer
{
    public function convert(array $transcript, array $audioMetadata = [], string $requestedModel = ElevenLabsProvider::MODEL): ConvertedDocument
    {
        if (! is_string($transcript['text'] ?? null) || preg_match('//u', $transcript['text']) !== 1 || isset($transcript['transcripts'])) {
            throw new ConversionException('invalid_transcript_response');
        }
        if (trim($transcript['text']) === '') {
            throw new ConversionException('audio_no_transcribable_speech');
        }
        $path = TemporaryDocument::create();
        $output = fopen($path, 'wb');
        try {
            TemporaryDocument::write($output, $transcript['text']);
            $words = $transcript['words'] ?? [];
            if (! is_array($words)) {
                throw new ConversionException('invalid_transcript_words');
            }
            if ($words !== []) {
                TemporaryDocument::write($output, "\n\n## Provider word timeline\n\n");
            }
            $lastStart = 0.0;
            foreach ($words as $word) {
                if (! is_array($word) || ! is_string($word['text'] ?? null)) {
                    throw new ConversionException('invalid_transcript_word');
                }
                $start = $word['start'] ?? null;
                $end = $word['end'] ?? null;
                if ((! is_int($start) && ! is_float($start)) || (! is_int($end) && ! is_float($end)) || ! is_finite((float) $start) || ! is_finite((float) $end) || $start < 0 || $start < $lastStart || $end < $start) {
                    throw new ConversionException('invalid_transcript_timeline');
                }
                $lastStart = (float) $start;
                TemporaryDocument::write($output, json_encode(array_intersect_key($word, array_flip(['text', 'start', 'end', 'type', 'speaker_id', 'channel_index', 'logprob'])), JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR)."\n");
            }
        } catch (\Throwable $exception) {
            unlink($path);
            throw $exception;
        } finally {
            fclose($output);
        }
        $duration = $transcript['audio_duration_secs'] ?? null;
        if ($duration !== null && ((! is_int($duration) && ! is_float($duration)) || ! is_finite((float) $duration) || $duration < 0)) {
            unlink($path);
            throw new ConversionException('invalid_provider_duration');
        }

        return new ConvertedDocument($path, [...$audioMetadata, 'converter' => 'elevenlabs_scribe', 'version' => '1', 'complete' => true, 'requested_model' => $requestedModel, 'resolved_model' => $transcript['model_id'] ?? null, 'language_code' => $transcript['language_code'] ?? null, 'language_probability' => $transcript['language_probability'] ?? null, 'word_count' => count($words), 'speaker_scope' => 'provider_request', 'text_empty' => $transcript['text'] === ''], $duration === null ? [] : ['audio_duration_secs' => (string) $duration, 'duration_provenance' => 'provider_reported']);
    }
}
