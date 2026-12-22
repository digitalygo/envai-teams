<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ConversionFixtures.php';

use App\Jobs\Wiki\ConvertWikiSource;
use App\Services\Wiki\Conversion\AudioPreparer;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionRunner;
use App\Services\Wiki\Conversion\ConvertedDocument;
use App\Services\Wiki\Conversion\ElevenLabsProvider;
use App\Services\Wiki\Conversion\MistralOcrProvider;
use App\Services\Wiki\Conversion\PdfPageInspector;
use App\Services\Wiki\Conversion\SourceFormatInspector;
use App\Services\Wiki\Conversion\SourceUploadLimits;
use App\Services\Wiki\Conversion\TemporaryDocument;
use App\Services\Wiki\ManagedFilesystem;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Symfony\Component\Process\Process;

function conversionPdf(): string
{
    $objects = ['<< /Type /Catalog /Pages 2 0 R >>', '<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>', '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>', '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>'];
    $body = "%PDF-1.4\n";
    $offsets = [];
    foreach ($objects as $index => $object) {
        $offsets[] = strlen($body);
        $body .= ($index + 1)." 0 obj\n".$object."\nendobj\n";
    }
    $xref = strlen($body);
    $body .= "xref\n0 5\n0000000000 65535 f \n";
    foreach ($offsets as $offset) {
        $body .= sprintf("%010d 00000 n \n", $offset);
    }

    return $body."trailer\n<< /Size 5 /Root 1 0 R >>\nstartxref\n".$xref."\n%%EOF\n";
}

it('checks original PDF page count and refuses an incomplete otherwise successful OCR response', function () {
    Storage::fake('s3');
    Queue::fake();
    $filesystem = new ConversionTestFilesystem;
    app()->instance(ManagedFilesystem::class, $filesystem);
    config(['wiki_conversion.mistral.api_key' => 'ocr-key', 'wiki_conversion.mistral.account_id' => 'ocr-account']);
    $pdf = conversionPdf();
    $path = conversionFixture($pdf);
    expect(app(PdfPageInspector::class)->pages($path))->toBe(2)
        ->and(app(SourceFormatInspector::class)->inspect($path, 'document.pdf')['format'])->toBe('pdf');
    unlink($path);
    [$source, $job] = conversionSource($pdf, 'pdf');
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn () => 'https://signed.example/pdf');
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'ocr-resolved', 'pages' => [['index' => 0, 'markdown' => 'only one page']], 'usage_info' => ['pages_processed' => 1]])]);
    (new ConvertWikiSource($job->id))->handle(app(ConversionRunner::class));
    expect($job->fresh()->error_code)->toBe('incomplete_ocr_original_pages')->and($source->fresh()->conversion_status)->toBe('failed')->and($filesystem->writes)->toBe([]);
    Http::assertSentCount(1);
});

it('rejects corrupt PDFs before invoking OCR', function () {
    $path = conversionFixture('%PDF-invalid');
    expect(fn () => app(PdfPageInspector::class)->pages($path))->toThrow(ConversionException::class, 'invalid_or_encrypted_pdf');
    unlink($path);
});

it('preserves original MP3 bytes and reports their measured audio provenance', function () {
    $path = TemporaryDocument::create();
    (new Process(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i', 'sine=frequency=440:duration=0.5', '-c:a', 'libmp3lame', '-f', 'mp3', '-y', $path]))->mustRun();
    $audio = app(AudioPreparer::class)->prepare($path, 'mp3');
    expect($audio->checksum())->toBe(hash_file('sha256', $path))->and($audio->metadata['normalization'])->toBe('none')
        ->and(app(SourceFormatInspector::class)->inspect($path, 'voice.mp3')['format'])->toBe('mp3');
    $audio->remove();
    unlink($path);
});

it('mixes every audio track deterministically without analyzing MP4 video frames', function () {
    $path = TemporaryDocument::create();
    (new Process(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i', 'sine=frequency=440:duration=0.3', '-f', 'lavfi', '-i', 'sine=frequency=880:duration=0.5', '-map', '0:a', '-map', '1:a', '-c:a', 'aac', '-f', 'mp4', '-y', $path]))->mustRun();
    $audio = app(AudioPreparer::class)->prepare($path, 'mp4');
    expect($audio->metadata['audio_track_count'])->toBe(2)->and($audio->metadata['track_policy'])->toBe('all_audio_tracks_mixed')
        ->and($audio->metadata['source_audio_start_times'])->toHaveCount(2)->and((float) $audio->metadata['duration_seconds'])->toBeGreaterThanOrEqual(0.5)
        ->and(app(SourceFormatInspector::class)->inspect($path, 'recording.mp4')['format'])->toBe('mp4');
    $audio->remove();
    unlink($path);
});

it('rejects silent containers without an audio stream and corrupt media', function () {
    $video = TemporaryDocument::create();
    (new Process(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i', 'color=c=black:s=16x16:d=0.1', '-c:v', 'mpeg4', '-f', 'mp4', '-y', $video]))->mustRun();
    expect(fn () => app(AudioPreparer::class)->prepare($video, 'mp4'))->toThrow(ConversionException::class, 'audio_track_missing');
    unlink($video);
    $corrupt = conversionFixture('not media');
    expect(fn () => app(AudioPreparer::class)->prepare($corrupt, 'mp3'))->toThrow(ConversionException::class, 'audio_probe_failed');
    unlink($corrupt);
});

it('bounds provider response memory and never retries a rejected or ambiguous OCR submission', function () {
    config(['wiki_conversion.mistral.api_key' => 'ocr-key', 'wiki_conversion.mistral.account_id' => 'ocr-account', 'wiki_conversion.provider_response_max_bytes' => 4]);
    Http::fake(['api.mistral.ai/*' => Http::sequence()->push(['oversized' => 'response'])->push([], 503)->push([], 422)]);
    expect(fn () => app(MistralOcrProvider::class)->submit('https://signed.example/private', 10))->toThrow(ConversionException::class, 'provider_response_resource_limit');
    Http::assertSentCount(1);
    expect(fn () => app(MistralOcrProvider::class)->submit('https://signed.example/private', 10))->toThrow(ConversionException::class, 'provider_submission_outcome_unknown');
    expect(fn () => app(MistralOcrProvider::class)->submit('https://signed.example/private', 10))->toThrow(ConversionException::class, 'mistral_ocr_http_422');
});

it('rejects incomplete OCR configuration provider size limits and unencrypted signed URLs', function () {
    config(['wiki_conversion.mistral.api_key' => null]);
    expect(fn () => app(MistralOcrProvider::class)->assertConfigured(10))->toThrow(ConversionException::class, 'mistral_configuration_unverified');
    config(['wiki_conversion.mistral.api_key' => 'test', 'wiki_conversion.mistral.account_id' => 'account']);
    expect(fn () => app(MistralOcrProvider::class)->assertConfigured(50000001))->toThrow(ConversionException::class, 'provider_limit_exceeded')
        ->and(fn () => app(MistralOcrProvider::class)->submit('http://insecure.example', 1))->toThrow(ConversionException::class, 'ocr_private_document_url_invalid');
});

it('rejects malformed provider JSON without classifying a partial payload as complete', function (string $body) {
    config(['wiki_conversion.mistral.api_key' => 'test', 'wiki_conversion.mistral.account_id' => 'account']);
    Http::fake(['api.mistral.ai/*' => Http::response($body, 200)]);
    expect(fn () => app(MistralOcrProvider::class)->submit('https://signed.example/file', 1))->toThrow(ConversionException::class, 'provider_submission_outcome_unknown');
})->with(['{broken', 'null']);

it('raises only the Wiki conversion input bound for MP3 and MP4', function () {
    expect(SourceUploadLimits::bytes('MP3', true))->toBe(3_000_000_000)
        ->and(SourceUploadLimits::bytes('mp4', true))->toBe(3_000_000_000)
        ->and(SourceUploadLimits::bytes('pdf', true))->toBe(1_000_000_000)
        ->and(SourceUploadLimits::bytes('mp4', false))->toBe(1_000_000_000);
});

it('bounds prepared audio at 3 GB without reading a large fixture into memory', function () {
    $path = TemporaryDocument::create();
    $stream = fopen($path, 'r+b');
    try {
        expect(ftruncate($stream, 3_000_000_000))->toBeTrue();
        clearstatcache(true, $path);
        $audio = new ConvertedDocument($path, ['duration_seconds' => '36000']);
        app(ElevenLabsProvider::class)->assertWithinLimits($audio);

        expect(ftruncate($stream, 3_000_000_001))->toBeTrue();
        clearstatcache(true, $path);
        expect(fn () => app(ElevenLabsProvider::class)->assertWithinLimits($audio))
            ->toThrow(ConversionException::class, 'provider_limit_exceeded');
    } finally {
        fclose($stream);
        unlink($path);
    }
});
