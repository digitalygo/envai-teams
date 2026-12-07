<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Http;

final class MistralOcrProvider
{
    public function assertConfigured(int $bytes): void
    {
        if (! config('wiki_conversion.mistral.api_key') || ! config('wiki_conversion.mistral.account_id')) {
            throw new ConversionException('mistral_configuration_unverified', true);
        }
        if ($bytes > (int) config('wiki_conversion.mistral.max_document_bytes', 50000000)) {
            throw new ConversionException('provider_limit_exceeded', true);
        }
    }

    public function submit(string $documentUrl, int $bytes): array
    {
        return $this->submitOcr($documentUrl, $bytes, true);
    }

    public function submitTextOnly(string $documentUrl, int $bytes): array
    {
        return $this->submitOcr($documentUrl, $bytes, false);
    }

    private function submitOcr(string $documentUrl, int $bytes, bool $includeImageBase64): array
    {
        $this->assertConfigured($bytes);
        if (parse_url($documentUrl, PHP_URL_SCHEME) !== 'https') {
            throw new ConversionException('ocr_private_document_url_invalid');
        }
        try {
            $response = Http::withToken((string) config('wiki_conversion.mistral.api_key'))
                ->acceptJson()->connectTimeout(15)->timeout(300)->withOptions(['allow_redirects' => false, 'stream' => true])
                ->post('https://api.mistral.ai/v1/ocr', [
                    'model' => 'mistral-ocr-4-1',
                    'document' => ['type' => 'document_url', 'document_url' => $documentUrl],
                    'include_image_base64' => $includeImageBase64,
                    'extract_header' => false,
                    'extract_footer' => false,
                ]);
        } catch (ConnectionException) {
            throw new ConversionException('provider_submission_outcome_unknown', true);
        }
        if ($response->serverError() || $response->redirect()) {
            throw new ConversionException('provider_submission_outcome_unknown', true, ProviderResponse::failureEvidence($response, 'mistral'));
        }
        if (! $response->successful()) {
            throw new ConversionException('mistral_ocr_http_'.$response->status(), in_array($response->status(), [408, 429], true), ProviderResponse::failureEvidence($response, 'mistral'));
        }

        return ['response' => ProviderResponse::json($response), 'request_id' => $response->header('x-request-id') ?: null];
    }
}
