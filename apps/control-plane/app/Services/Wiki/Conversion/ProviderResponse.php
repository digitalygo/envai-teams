<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use Illuminate\Http\Client\Response;

final class ProviderResponse
{
    public static function failureEvidence(Response $response, string $provider): array
    {
        try {
            $body = self::json($response);
        } catch (ConversionException) {
            return [];
        }
        $usage = [];
        if ($provider === 'mistral' && is_array($body['usage_info'] ?? null)) {
            foreach (['pages_processed', 'doc_size_bytes'] as $unit) {
                if (isset($body['usage_info'][$unit]) && is_numeric($body['usage_info'][$unit]) && $body['usage_info'][$unit] >= 0) {
                    $usage[$unit] = (string) $body['usage_info'][$unit];
                }
            }
        } elseif ($provider === 'elevenlabs' && isset($body['audio_duration_secs']) && is_numeric($body['audio_duration_secs']) && $body['audio_duration_secs'] >= 0) {
            $usage = ['audio_duration_secs' => (string) $body['audio_duration_secs'], 'duration_provenance' => 'provider_reported'];
        }
        $model = $body['model'] ?? $body['model_id'] ?? null;

        return $usage === [] ? [] : ['usage' => $usage, 'resolved_model' => is_string($model) && strlen($model) <= 255 ? $model : null];
    }

    public static function json(Response $response): array
    {
        $limit = ConversionMemory::limit((int) config('wiki_conversion.provider_response_max_bytes', 8388608), 32);
        $body = $response->toPsrResponse()->getBody();
        $payload = '';
        try {
            while (! $body->eof()) {
                $chunk = $body->read(min(65536, max(1, $limit - strlen($payload) + 1)));
                $payload .= $chunk;
                if (strlen($payload) > $limit) {
                    throw new ConversionException('provider_response_resource_limit', true);
                }
                if ($chunk === '' && ! $body->eof()) {
                    throw new ConversionException('provider_response_incomplete', true);
                }
            }
        } finally {
            $body->close();
        }
        try {
            $decoded = json_decode($payload, true, 64, JSON_THROW_ON_ERROR);
        } catch (\JsonException) {
            throw new ConversionException('provider_submission_outcome_unknown', true);
        }
        if (! is_array($decoded)) {
            throw new ConversionException('provider_submission_outcome_unknown', true);
        }

        return $decoded;
    }
}
