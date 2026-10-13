<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class ElevenLabsWebhook
{
    public function verify(string $rawBody, string $signatureHeader, string $secret, int $now, int $toleranceSeconds = 1800): array
    {
        if ($secret === '' || $signatureHeader === '') {
            throw new ConversionException('callback_signature_missing');
        }
        $timestamps = [];
        $signatures = [];
        foreach (explode(',', $signatureHeader) as $part) {
            [$name, $value] = array_pad(explode('=', trim($part), 2), 2, '');
            if ($name === 't') {
                $timestamps[] = $value;
            } elseif ($name === 'v0') {
                $signatures[] = $value;
            }
        }
        if (count($timestamps) !== 1 || preg_match('/^[0-9]{1,12}$/D', $timestamps[0]) !== 1 || abs($now - (int) $timestamps[0]) > $toleranceSeconds) {
            throw new ConversionException('callback_timestamp_invalid');
        }
        $expected = hash_hmac('sha256', $timestamps[0].'.'.$rawBody, $secret);
        $valid = false;
        foreach ($signatures as $signature) {
            $valid = (preg_match('/^[a-f0-9]{64}$/D', $signature) === 1 && hash_equals($expected, $signature)) || $valid;
        }
        if (! $valid) {
            throw new ConversionException('callback_signature_invalid');
        }
        try {
            $payload = json_decode($rawBody, true, 64, JSON_THROW_ON_ERROR);
        } catch (\JsonException) {
            throw new ConversionException('callback_invalid_json');
        }
        if (! is_array($payload)) {
            throw new ConversionException('callback_invalid_payload');
        }

        return $this->decode($payload);
    }

    public function decode(array $payload): array
    {
        $type = $payload['type'] ?? null;
        $data = $payload['data'] ?? null;
        if (! in_array($type, ['speech_to_text_transcription', 'speech_to_text.completed'], true) || ! is_array($data)) {
            throw new ConversionException('unsupported_callback_variant');
        }
        $requestId = $data['request_id'] ?? $data['requestId'] ?? null;
        if (! is_string($requestId) || $requestId === '' || strlen($requestId) > 255 || (isset($data['status']) && ! in_array($data['status'], ['completed', 'success'], true))) {
            throw new ConversionException('callback_invalid_request');
        }
        $transcript = $type === 'speech_to_text_transcription' ? ($data['transcription'] ?? null) : ($data['transcription'] ?? $data);
        if (! is_array($transcript) || ! is_string($transcript['text'] ?? null)) {
            throw new ConversionException('callback_missing_transcript');
        }
        $metadata = $data['webhook_metadata'] ?? [];
        if (is_string($metadata)) {
            try {
                $metadata = json_decode($metadata, true, 8, JSON_THROW_ON_ERROR);
            } catch (\JsonException) {
                throw new ConversionException('callback_invalid_metadata');
            }
        }
        if (! is_array($metadata)) {
            throw new ConversionException('callback_invalid_metadata');
        }
        $transcriptionId = $data['transcription_id'] ?? $transcript['transcription_id'] ?? null;
        if ($transcriptionId !== null && (! is_string($transcriptionId) || $transcriptionId === '' || strlen($transcriptionId) > 255)) {
            throw new ConversionException('callback_invalid_transcription_id');
        }

        return ['type' => $type, 'request_id' => $requestId, 'transcription_id' => $transcriptionId, 'metadata' => $metadata, 'transcript' => $transcript];
    }
}
