<?php

declare(strict_types=1);

use App\Services\Wiki\Conversion\AudioPreparer;
use App\Services\Wiki\Conversion\ConversionCostEvidence;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConvertedDocument;
use App\Services\Wiki\Conversion\ElevenLabsProvider;
use App\Services\Wiki\Conversion\ElevenLabsWebhook;
use App\Services\Wiki\Conversion\MistralOcrProvider;
use App\Services\Wiki\Conversion\MistralOcrRenderer;
use App\Services\Wiki\Conversion\TemporaryDocument;
use App\Services\Wiki\Conversion\TranscriptRenderer;
use Illuminate\Support\Facades\Http;
use Symfony\Component\Process\Process;

beforeEach(function () {
    config(['wiki_conversion.elevenlabs.api_key' => 'test-secret', 'wiki_conversion.elevenlabs.account_id' => 'account-one', 'wiki_conversion.elevenlabs.webhook_id' => 'webhook-one', 'wiki_conversion.elevenlabs.webhook_secret' => 'callback-secret', 'wiki_conversion.mistral.api_key' => 'test-mistral', 'wiki_conversion.mistral.account_id' => 'account-ocr']);
    Http::preventStrayRequests();
});

function signedConversionPayload(array $payload, int $timestamp = 10000): array
{
    $body = json_encode($payload, JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR);

    return [$body, 't='.$timestamp.',v0='.hash_hmac('sha256', $timestamp.'.'.$body, 'callback-secret')];
}

it('verifies raw bytes timestamps and both documented success callback variants', function (array $payload) {
    [$body, $signature] = signedConversionPayload($payload);
    $result = (new ElevenLabsWebhook)->verify($body, $signature, 'callback-secret', 10000);
    expect($result['request_id'])->toBe('req-1')->and($result['transcript']['text'])->toBe('hello Ω')
        ->and($result['transcription_id'])->toBeNull();
})->with([
    [['type' => 'speech_to_text_transcription', 'data' => ['request_id' => 'req-1', 'transcription' => ['text' => 'hello Ω'], 'webhook_metadata' => ['file_id' => 'x']]]],
    [['type' => 'speech_to_text.completed', 'data' => ['requestId' => 'req-1', 'status' => 'completed', 'text' => 'hello Ω', 'webhook_metadata' => '{"file_id":"x"}']]],
]);

it('rejects altered raw bytes stale future missing malformed and duplicate timestamps', function () {
    [$body, $signature] = signedConversionPayload(['type' => 'speech_to_text_transcription', 'data' => ['request_id' => 'req-1', 'transcription' => ['text' => 'hello']]]);
    $verifier = new ElevenLabsWebhook;
    expect(fn () => $verifier->verify($body.' ', $signature, 'callback-secret', 10000))->toThrow(ConversionException::class, 'callback_signature_invalid')
        ->and(fn () => $verifier->verify($body, $signature, 'callback-secret', 11801))->toThrow(ConversionException::class, 'callback_timestamp_invalid')
        ->and(fn () => $verifier->verify($body, $signature, 'callback-secret', 8199))->toThrow(ConversionException::class, 'callback_timestamp_invalid')
        ->and(fn () => $verifier->verify($body, '', 'callback-secret', 10000))->toThrow(ConversionException::class, 'callback_signature_missing')
        ->and(fn () => $verifier->verify($body, $signature.',t=10000', 'callback-secret', 10000))->toThrow(ConversionException::class, 'callback_timestamp_invalid')
        ->and(fn () => $verifier->verify($body, 't=x,v0=abc', 'callback-secret', 10000))->toThrow(ConversionException::class, 'callback_timestamp_invalid');
});

it('rejects undocumented failure types missing transcript and malformed metadata', function (array $event, string $reason) {
    expect(fn () => (new ElevenLabsWebhook)->decode($event))->toThrow(ConversionException::class, $reason);
})->with([
    [['type' => 'invented.failed', 'data' => []], 'unsupported_callback_variant'],
    [['type' => 'speech_to_text.completed', 'data' => ['requestId' => '', 'text' => '']], 'callback_invalid_request'],
    [['type' => 'speech_to_text.completed', 'data' => ['requestId' => 'x']], 'callback_missing_transcript'],
    [['type' => 'speech_to_text.completed', 'data' => ['requestId' => 'x', 'text' => '', 'webhook_metadata' => '{']], 'callback_invalid_metadata'],
    [['type' => 'speech_to_text.completed', 'data' => ['requestId' => 'x', 'text' => '', 'transcription_id' => 4]], 'callback_invalid_transcription_id'],
]);

it('uses direct asynchronous Scribe v3 multipart with an explicit dedicated webhook', function () {
    $sentBody = '';
    Http::fake(function ($request) use (&$sentBody) {
        $sentBody = $request->body();

        return Http::response(['request_id' => 'request-only', 'transcription_id' => null], 202);
    });
    $path = TemporaryDocument::create();
    file_put_contents($path, 'audio');
    $audio = new ConvertedDocument($path, ['media_type' => 'audio/mpeg', 'duration_seconds' => '5.1']);
    $result = app(ElevenLabsProvider::class)->submit($audio, ['conversion_attempt_id' => 'attempt']);
    expect($result)->toBe(['request_id' => 'request-only', 'transcription_id' => null]);
    Http::assertSent(function ($request) use ($sentBody): bool {
        $body = $sentBody;
        preg_match_all('/name="([^\"]+)"\r\n(?:[^\r\n]+\r\n)*\r\n([^\r\n]*)/', $body, $parts, PREG_SET_ORDER);
        $fields = array_column($parts, 2, 1);

        return str_starts_with($request->url(), 'https://api.elevenlabs.io/v1/speech-to-text?')
            && $request->hasHeader('xi-api-key', 'test-secret')
            && ($fields['model_id'] ?? null) === 'scribe_v3'
            && ($fields['webhook'] ?? null) === 'true'
            && ($fields['webhook_id'] ?? null) === 'webhook-one'
            && ($fields['use_multi_channel'] ?? null) === 'false'
            && ($fields['no_verbatim'] ?? null) === 'false'
            && ! str_contains($body, 'transcript_edit');
    });
    $audio->remove();
});

it('submits providers configured without manual limit attestations', function () {
    expect(config('wiki_conversion.mistral'))->not->toHaveKey('limits_verified')
        ->and(config('wiki_conversion.elevenlabs'))->not->toHaveKey('limits_verified');
    Http::fake([
        'api.mistral.ai/*' => Http::response(['pages' => [['index' => 0, 'markdown' => 'text']], 'usage_info' => ['pages_processed' => 1]], 200, ['x-request-id' => 'ocr-attested']),
        'api.elevenlabs.io/*' => Http::response(['request_id' => 'eleven-attested', 'transcription_id' => null], 202),
    ]);
    $path = TemporaryDocument::create();
    file_put_contents($path, 'audio');
    $audio = new ConvertedDocument($path, ['media_type' => 'audio/mpeg', 'duration_seconds' => '5']);
    expect(app(MistralOcrProvider::class)->submit('https://signed.example/document', 10)['request_id'])->toBe('ocr-attested')
        ->and(app(ElevenLabsProvider::class)->submit($audio, [])['request_id'])->toBe('eleven-attested');
    $audio->remove();
    Http::assertSentCount(2);
});

it('refuses incomplete provider credentials before any HTTP request', function (string $setting, string $reason) {
    config([$setting => null]);
    if (str_starts_with($setting, 'wiki_conversion.mistral.')) {
        expect(fn () => app(MistralOcrProvider::class)->submit('https://signed.example/document', 10))->toThrow(ConversionException::class, $reason);
    } else {
        $path = TemporaryDocument::create();
        $audio = new ConvertedDocument($path, ['media_type' => 'audio/mpeg', 'duration_seconds' => '5']);
        expect(fn () => app(ElevenLabsProvider::class)->submit($audio, []))->toThrow(ConversionException::class, $reason);
        $audio->remove();
    }
    Http::assertNothingSent();
})->with([
    'mistral api key' => ['wiki_conversion.mistral.api_key', 'mistral_configuration_unverified'],
    'mistral account' => ['wiki_conversion.mistral.account_id', 'mistral_configuration_unverified'],
    'elevenlabs api key' => ['wiki_conversion.elevenlabs.api_key', 'elevenlabs_configuration_missing'],
    'elevenlabs account' => ['wiki_conversion.elevenlabs.account_id', 'elevenlabs_configuration_missing'],
    'elevenlabs webhook id' => ['wiki_conversion.elevenlabs.webhook_id', 'elevenlabs_configuration_missing'],
    'elevenlabs webhook secret' => ['wiki_conversion.elevenlabs.webhook_secret', 'elevenlabs_configuration_missing'],
]);

it('never retries an uncertain paid transcription submit and refuses missing credentials after that call', function () {
    Http::fake(['api.elevenlabs.io/*' => Http::response([], 503)]);
    $path = TemporaryDocument::create();
    $audio = new ConvertedDocument($path, ['media_type' => 'audio/mpeg', 'duration_seconds' => '5']);
    expect(fn () => app(ElevenLabsProvider::class)->submit($audio, []))->toThrow(ConversionException::class, 'provider_submission_outcome_unknown');
    Http::assertSentCount(1);
    config(['wiki_conversion.elevenlabs.webhook_secret' => null]);
    expect(fn () => app(ElevenLabsProvider::class)->submit($audio, []))->toThrow(ConversionException::class, 'elevenlabs_configuration_missing');
    Http::assertSentCount(1);
    $audio->remove();
});

it('reports provider duration limits explicitly without truncating or submitting a partial audio', function () {
    $path = TemporaryDocument::create();
    $audio = new ConvertedDocument($path, ['media_type' => 'audio/mpeg', 'duration_seconds' => '36001']);
    expect(fn () => app(ElevenLabsProvider::class)->submit($audio, []))->toThrow(ConversionException::class, 'provider_limit_exceeded');
    Http::assertNothingSent();
    $audio->remove();
});

it('retrieves only a known transcript id and treats missing storage as an explicit error', function () {
    Http::fake(['api.elevenlabs.io/*' => Http::response([], 404)]);
    expect(fn () => app(ElevenLabsProvider::class)->retrieve('transcript-id'))->toThrow(ConversionException::class, 'transcript_not_retrievable');
    Http::assertSent(fn ($request) => $request->url() === 'https://api.elevenlabs.io/v1/speech-to-text/transcripts/transcript-id');
    config(['wiki_conversion.elevenlabs.enable_logging' => false]);
    expect(fn () => app(ElevenLabsProvider::class)->retrieve('transcript-id'))->toThrow(ConversionException::class, 'transcript_retrieval_unavailable');
    Http::assertSentCount(1);
});

it('pins the exact Mistral OCR 4.1 model and requests all pages with embedded durable images', function () {
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'mistral-ocr-4-1', 'pages' => [['index' => 0, 'markdown' => 'text', 'images' => []]], 'usage_info' => ['pages_processed' => 1]], 200, ['x-request-id' => 'ocr-request'])]);
    $result = app(MistralOcrProvider::class)->submit('https://private.example/document?signature=x', 50);
    expect($result['request_id'])->toBe('ocr-request');
    Http::assertSent(fn ($request) => $request['model'] === 'mistral-ocr-4-1' && $request['include_image_base64'] === true && ! isset($request['pages']) && $request['document']['type'] === 'document_url');
});

it('preserves OCR ordering text and image assets and refuses incomplete pages', function () {
    $response = ['model' => 'ocr-resolved', 'pages' => [['index' => 1, 'markdown' => 'second ![image](img.png)', 'images' => [['id' => 'img.png', 'image_base64' => base64_encode('png-bytes')]]], ['index' => 0, 'markdown' => 'first', 'images' => []]], 'usage_info' => ['pages_processed' => 2, 'doc_size_bytes' => 80]];
    $document = app(MistralOcrRenderer::class)->convert($response);
    expect(file_get_contents($document->path))->toBe('first'."\n\n".'second ![image](data:image/png;base64,'.base64_encode('png-bytes').')')
        ->and($document->metadata['requested_model'])->toBe('mistral-ocr-4-1')
        ->and($document->metadata['resolved_model'])->toBe('ocr-resolved')->and($document->usage['pages_processed'])->toBe(2);
    $document->remove();
    $response['pages'][0]['index'] = 3;
    expect(fn () => app(MistralOcrRenderer::class)->convert($response))->toThrow(ConversionException::class, 'incomplete_ocr_pages');
});

it('refuses OCR missing assets missing usage and page gaps instead of silently completing', function (array $response, string $reason) {
    expect(fn () => app(MistralOcrRenderer::class)->convert($response))->toThrow(ConversionException::class, $reason);
})->with([
    [['pages' => []], 'invalid_ocr_response'],
    [['pages' => [['index' => 0, 'markdown' => 'text']]], 'incomplete_ocr_pages'],
    [['pages' => [['index' => 0, 'markdown' => '![x](img.png)', 'images' => []]], 'usage_info' => ['pages_processed' => 1]], 'ocr_image_asset_unresolved'],
    [['pages' => [['index' => 0, 'markdown' => '![x](img.png)', 'images' => [['id' => 'img.png']]]], 'usage_info' => ['pages_processed' => 1]], 'ocr_image_asset_missing'],
]);

it('preserves transcript verbatim text timeline and provider duration without guessing billing', function () {
    $document = app(TranscriptRenderer::class)->convert(['text' => "Hello, um…\nworld.", 'language_code' => 'en', 'audio_duration_secs' => 75.25, 'words' => [['text' => 'Hello', 'start' => 2.0, 'end' => 2.5, 'speaker_id' => 'speaker_0']]], ['conversion_mode' => 'audio_only', 'visual_analysis' => false]);
    expect(file_get_contents($document->path))->toStartWith("Hello, um…\nworld.")->toContain('"start":2', 'speaker_0')
        ->and($document->usage['audio_duration_secs'])->toBe('75.25')
        ->and($document->metadata['resolved_model'])->toBeNull();
    $document->remove();
    $withoutDuration = app(TranscriptRenderer::class)->convert(['text' => 'done', 'words' => [['text' => 'done', 'start' => 0, 'end' => 10]]]);
    expect($withoutDuration->usage)->toBe([]);
    $withoutDuration->remove();
});

it('rejects invalid transcript timelines and multi-channel partial shapes', function (array $transcript, string $reason) {
    expect(fn () => app(TranscriptRenderer::class)->convert($transcript))->toThrow(ConversionException::class, $reason);
})->with([
    [['text' => '', 'transcripts' => []], 'invalid_transcript_response'],
    [['text' => 'x', 'words' => 'bad'], 'invalid_transcript_words'],
    [['text' => 'x', 'words' => [[]]], 'invalid_transcript_word'],
    [['text' => 'x', 'words' => [['text' => 'x', 'start' => 4, 'end' => 3]]], 'invalid_transcript_timeline'],
    [['text' => 'x', 'audio_duration_secs' => -1], 'invalid_provider_duration'],
]);

it('calculates decimal tariff costs only with matching account model units and version', function () {
    $calculator = new ConversionCostEvidence;
    $tariff = ['provider_account' => 'account', 'model' => 'scribe_v2', 'unit' => 'audio_duration_secs', 'id' => 'contracted', 'version' => '2026-10-13', 'currency' => 'USD', 'unit_price' => '0.000027777777', 'minimum_units' => '10', 'rounding_step' => '1'];
    $evidence = $calculator->evidence('elevenlabs', 'account', ['audio_duration_secs' => '3.01', 'duration_provenance' => 'provider_reported'], null, $tariff);
    expect($evidence['provenance'])->toBe('tariff_calculated')->and($evidence['amount'])->toBe('0.000277777770')
        ->and($evidence['formula']['billable_units'])->toBe('10.000000000000')
        ->and($evidence['formula']['price_unit_denominator'])->toBe('1')
        ->and($calculator->evidence('elevenlabs', 'other-account', ['audio_duration_secs' => '3.01'], null, $tariff)['amount'])->toBeNull()
        ->and($calculator->evidence('elevenlabs', 'account', [], null, $tariff)['reason'])->toBe('provider_units_unavailable');
});

it('divides metered audio seconds by the hourly unit denominator without drift', function (string $seconds, string $amount) {
    $calculator = new ConversionCostEvidence;
    $tariff = ['provider_account' => 'account', 'model' => 'scribe_v2', 'unit' => 'audio_duration_secs', 'id' => 'scribe-hourly', 'version' => 'scribe-v2-file-2026-11-v1', 'currency' => 'USD', 'unit_price' => '0.22', 'price_unit_denominator' => '3600', 'minimum_units' => '1', 'rounding_step' => '1'];
    $evidence = $calculator->evidence('elevenlabs', 'account', ['audio_duration_secs' => $seconds, 'duration_provenance' => 'provider_reported'], 'scribe_v2', $tariff);
    expect($evidence['provenance'])->toBe('tariff_calculated')
        ->and($evidence['amount'])->toBe($amount)
        ->and($evidence['formula']['price_unit_denominator'])->toBe('3600');
})->with([
    'exact hour' => ['3600', '0.220000000000'],
    'metered seconds including silence' => ['3631', '0.221894444444'],
    'fractional seconds ceiled to the step' => ['3.01', '0.000244444444'],
]);

it('treats an invalid denominator as an unpriceable tariff', function (string $denominator) {
    $calculator = new ConversionCostEvidence;
    $tariff = ['provider_account' => 'account', 'model' => 'scribe_v2', 'unit' => 'audio_duration_secs', 'id' => 'scribe-hourly', 'version' => 'scribe-v2-file-2026-11-v1', 'currency' => 'USD', 'unit_price' => '0.22', 'price_unit_denominator' => $denominator, 'minimum_units' => '1', 'rounding_step' => '1'];
    $evidence = $calculator->evidence('elevenlabs', 'account', ['audio_duration_secs' => '3600'], 'scribe_v2', $tariff);
    expect($evidence['provenance'])->toBe('unknown')->and($evidence['reason'])->toBe('invalid_tariff_configuration');
})->with(['0', '-3600', 'abc']);

it('keeps the pinned OCR model in calculated evidence', function () {
    $calculator = new ConversionCostEvidence;
    $tariff = ['provider_account' => 'account-ocr', 'model' => 'mistral-ocr-4-1', 'unit' => 'pages_processed', 'id' => 'mistral-ocr-4-1-pages', 'version' => 'ocr41-standard-2026-11-v1', 'currency' => 'USD', 'unit_price' => '0.004', 'minimum_units' => '1', 'rounding_step' => '1'];
    $matching = $calculator->evidence('mistral', 'account-ocr', ['pages_processed' => 5], 'mistral-ocr-4-1', $tariff);
    expect($matching['provenance'])->toBe('tariff_calculated')
        ->and($matching['amount'])->toBe('0.020000000000')
        ->and($calculator->evidence('mistral', 'account-ocr', ['pages_processed' => 5], 'mistral-ocr-latest', $tariff)['provenance'])->toBe('unknown')
        ->and($calculator->evidence('mistral', 'account-ocr', ['pages_processed' => 5], null, $tariff)['provenance'])->toBe('unknown');
});

it('extracts only audio from MP4 and terminates when the durable claim is lost', function () {
    $source = TemporaryDocument::create();
    $command = new Process(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i', 'color=c=black:s=16x16:d=0.5', '-f', 'lavfi', '-i', 'sine=frequency=440:duration=0.5', '-c:v', 'mpeg4', '-c:a', 'aac', '-f', 'mp4', '-y', $source]);
    $command->mustRun();
    $audio = app(AudioPreparer::class)->prepare($source, 'mp4');
    expect($audio->metadata['visual_analysis'])->toBeFalse()->and($audio->metadata['conversion_mode'])->toBe('audio_only')->and($audio->metadata['media_type'])->toBe('audio/flac')->and((float) $audio->metadata['duration_seconds'])->toBeGreaterThan(0);
    $audio->remove();
    expect(fn () => app(AudioPreparer::class)->prepare($source, 'mp4', fn () => throw new ConversionException('conversion_claim_lost')))->toThrow(ConversionException::class, 'conversion_claim_lost');
    unlink($source);
});

it('uses the pinned Scribe v3 list tariff only for the matching model', function () {
    $tariff = config('wiki_conversion.elevenlabs.tariff');
    $tariff['provider_account'] = 'account';
    $calculator = new ConversionCostEvidence;
    $usage = ['audio_duration_secs' => '3600'];

    expect($calculator->evidence('elevenlabs', 'account', $usage, 'scribe_v3', $tariff)['amount'])->toBe('0.200000000000')
        ->and($calculator->evidence('elevenlabs', 'account', $usage, 'scribe_v2', $tariff)['amount'])->toBeNull();
});
