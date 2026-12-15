<?php

declare(strict_types=1);

use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\MistralOcrProvider;
use App\Services\Wiki\Conversion\MistralTextOnlyOcrProjection;
use Illuminate\Support\Facades\Http;

beforeEach(function () {
    config(['wiki_conversion.mistral.api_key' => 'test-mistral', 'wiki_conversion.mistral.account_id' => 'account-ocr']);
    Http::preventStrayRequests();
});

it('sends a text-only OCR request and returns the same bounded receipt shape as submit', function () {
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'mistral-ocr-4-1', 'pages' => [['index' => 0, 'markdown' => 'ordinary page', 'images' => []]], 'usage_info' => ['pages_processed' => 1, 'doc_size_bytes' => 42]], 200, ['x-request-id' => 'text-only-request'])]);
    $receipt = app(MistralOcrProvider::class)->submitTextOnly('https://private.example/document?signature=x', 50);
    expect(array_keys($receipt))->toBe(['response', 'request_id'])
        ->and($receipt['request_id'])->toBe('text-only-request')
        ->and($receipt['response']['model'])->toBe('mistral-ocr-4-1')
        ->and($receipt['response']['usage_info'])->toBe(['pages_processed' => 1, 'doc_size_bytes' => 42])
        ->and(json_encode($receipt))->not->toContain('signature=x');
    Http::assertSent(fn ($request) => $request['model'] === 'mistral-ocr-4-1' && $request['include_image_base64'] === false && ! isset($request['pages']) && ! isset($request['table_format']) && $request['extract_header'] === false && $request['extract_footer'] === false && $request['document']['type'] === 'document_url' && $request['document']['document_url'] === 'https://private.example/document?signature=x');
    $text = app(MistralTextOnlyOcrProjection::class)->project($receipt['response'], 1, 'https://private.example/document?signature=x');
    expect($text)->toBe('ordinary page')->and($text)->not->toContain('signature=x', 'private.example');
});

it('keeps the legacy submission requesting embedded images', function () {
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'mistral-ocr-4-1', 'pages' => [['index' => 0, 'markdown' => 'text', 'images' => []]], 'usage_info' => ['pages_processed' => 1]], 200, ['x-request-id' => 'legacy-request'])]);
    $receipt = app(MistralOcrProvider::class)->submit('https://private.example/document', 50);
    expect(array_keys($receipt))->toBe(['response', 'request_id'])->and($receipt['request_id'])->toBe('legacy-request');
    Http::assertSent(fn ($request) => $request['include_image_base64'] === true && ! isset($request['pages']) && ! isset($request['table_format']));
});

it('projects out-of-order pages while preserving paragraphs and inline table rows', function () {
    $response = ['model' => 'ocr-resolved', 'pages' => [['index' => 1, 'markdown' => "Second page with ![chart](chart.png) embedded and [guide](guide.md) reference.\n\n| label | value |\n| --- | ---: |\n| visits | 4 |", 'images' => []], ['index' => 0, 'markdown' => "First ordinary paragraph.\ncontinued line of the same paragraph.", 'images' => []]], 'usage_info' => ['pages_processed' => 2, 'doc_size_bytes' => 64]];
    $text = app(MistralTextOnlyOcrProjection::class)->project($response, 2);
    expect($text)->toBe("First ordinary paragraph.\ncontinued line of the same paragraph.\n\nSecond page with chart embedded and guide reference.\n\n| label | value |\n| --- | ---: |\n| visits | 4 |")
        ->and($text)->not->toContain('](', '![', 'chart.png', 'guide.md');
});

it('keeps ordinary document URLs and Metadata prose as text while reducing markup to neutral text', function () {
    $response = ['pages' => [['index' => 0, 'markdown' => "See https://example.com/guide for details.\nMetadata: source record 42.\n\nMore [guide](guide.md) and ![chart](chart.png) here.", 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    $text = app(MistralTextOnlyOcrProjection::class)->project($response, 1);
    expect($text)->toBe("See https://example.com/guide for details.\nMetadata: source record 42.\n\nMore guide and chart here.")
        ->and($text)->toContain('https://example.com/guide', 'Metadata:')
        ->and($text)->not->toContain('guide.md', 'chart.png', '](', '![');
});

it('accepts ordinary public URLs with valid punctuation and rejects an ordinary credential URL', function () {
    $projection = app(MistralTextOnlyOcrProjection::class);
    $publicResponse = ['pages' => [['index' => 0, 'markdown' => 'See https://example.com/guide_(v2)?lang=en, or https://example.com/search?q=hello,world for details.', 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    $text = $projection->project($publicResponse, 1);
    expect($text)->toContain('https://example.com/guide_(v2)?lang=en', 'https://example.com/search?q=hello,world');
    $credentialResponse = ['pages' => [['index' => 0, 'markdown' => 'See https://signed.example/file?token=synthetic for details.', 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    expect(fn () => $projection->project($credentialResponse, 1))->toThrow(ConversionException::class, 'text_only_ocr_private_url_leak');
});

it('accepts ordinary public URLs within the benign query scope', function (string $markdown) {
    $response = ['pages' => [['index' => 0, 'markdown' => $markdown, 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    expect(app(MistralTextOnlyOcrProjection::class)->project($response, 1))->toBe($markdown);
})->with([
    'plain path' => ['See https://example.com/guide for details.'],
    'http scheme' => ['See http://example.com/guide for details.'],
    'lang query' => ['See https://example.com/guide?lang=en for details.'],
    'q query' => ['See https://example.com/search?q=hello,world for details.'],
    'lang and q query' => ['See https://example.com/search?lang=it&q=wiki for details.'],
    'trailing sentence punctuation' => ['See https://example.com/guide_(v2)?lang=en.'],
    'plain path trailing punctuation' => ['See https://example.com/guide. Details follow.'],
    'whitespace delimited lines and tabs' => ["First\thttps://example.com/guide\nSecond\thttps://example.com/search?q=wiki"],
    'benign words in path and q value' => ['See https://example.com/token-guide?q=token for details.'],
]);

it('rejects standard credential URLs outside the benign query scope', function (string $markdown) {
    $response = ['pages' => [['index' => 0, 'markdown' => $markdown, 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($response, 1))->toThrow(ConversionException::class, 'text_only_ocr_private_url_leak');
})->with([
    'token query' => ['See https://example.com/file?token=synthetic for details.'],
    'signature query' => ['See https://example.com/file?signature=synthetic for details.'],
    'api key query' => ['See https://example.com/file?api_key=synthetic for details.'],
    'credential as second query' => ['See https://example.com/file?lang=en&token=synthetic for details.'],
    'userinfo' => ['See https://user:pass@example.com/file for details.'],
    'nonempty fragment' => ['See https://example.com/file#section for details.'],
    'path parameter' => ['See https://example.com/file;token=synthetic for details.'],
    'unknown query name' => ['See https://example.com/file?page=2 for details.'],
    'quoted suffix' => ['See https://example.com/guide"extra for details.'],
    'angle bracket suffix' => ['See https://example.com/guide<tag> for details.'],
    'backtick suffix' => ['See https://example.com/guide`extra for details.'],
]);

it('enforces ordinary public URL candidate and count bounds', function () {
    $projection = app(MistralTextOnlyOcrProjection::class);
    $atCandidateLimit = 'See https://example.com/'.str_repeat('a', 4076).' for details.';
    $atCandidateLimitResponse = ['pages' => [['index' => 0, 'markdown' => $atCandidateLimit, 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    expect($projection->project($atCandidateLimitResponse, 1))->toBe($atCandidateLimit);
    $beyondCandidateLimit = 'See https://example.com/'.str_repeat('a', 4096).' for details.';
    $beyondCandidateLimitResponse = ['pages' => [['index' => 0, 'markdown' => $beyondCandidateLimit, 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    expect(fn () => $projection->project($beyondCandidateLimitResponse, 1))->toThrow(ConversionException::class, 'text_only_ocr_private_url_leak');
    $atCountLimit = str_repeat('https://example.com/guide?lang=en ', 512);
    $atCountLimitResponse = ['pages' => [['index' => 0, 'markdown' => $atCountLimit, 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    expect($projection->project($atCountLimitResponse, 1))->toBe($atCountLimit);
    $beyondCountLimit = str_repeat('https://example.com/guide?lang=en ', 513);
    $beyondCountLimitResponse = ['pages' => [['index' => 0, 'markdown' => $beyondCountLimit, 'images' => []]], 'usage_info' => ['pages_processed' => 1]];
    expect(fn () => $projection->project($beyondCountLimitResponse, 1))->toThrow(ConversionException::class, 'text_only_ocr_private_url_leak');
});

it('enforces one shared URL candidate budget across multiple pages', function () {
    $projection = app(MistralTextOnlyOcrProjection::class);
    $firstPage = trim(str_repeat('https://example.com/guide?lang=en ', 256));
    $secondPageAtLimit = trim(str_repeat('https://example.com/guide?q=wiki ', 256));
    $atLimitResponse = [
        'pages' => [
            ['index' => 0, 'markdown' => $firstPage, 'images' => []],
            ['index' => 1, 'markdown' => $secondPageAtLimit, 'images' => []],
        ],
        'usage_info' => ['pages_processed' => 2],
    ];
    expect($projection->project($atLimitResponse, 2))->toBe($firstPage."\n\n".$secondPageAtLimit);
    $secondPageBeyondLimit = trim(str_repeat('https://example.com/guide?q=wiki ', 257));
    $beyondLimitResponse = [
        'pages' => [
            ['index' => 0, 'markdown' => $firstPage, 'images' => []],
            ['index' => 1, 'markdown' => $secondPageBeyondLimit, 'images' => []],
        ],
        'usage_info' => ['pages_processed' => 2],
    ];
    expect(fn () => $projection->project($beyondLimitResponse, 2))->toThrow(ConversionException::class, 'text_only_ocr_private_url_leak');
});

it('rejects mismatched strict page counts and non-contiguous zero-based page indices', function (array $response, ?int $expected, string $reason) {
    expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($response, $expected))->toThrow(ConversionException::class, $reason);
})->with([
    'reported count below pages' => [['pages' => [['index' => 0, 'markdown' => 'text']], 'usage_info' => ['pages_processed' => 2]], null, 'incomplete_text_only_ocr_pages'],
    'expected source pages above pages' => [['pages' => [['index' => 0, 'markdown' => 'text']], 'usage_info' => ['pages_processed' => 1]], 3, 'incomplete_text_only_ocr_pages'],
    'one-based indices' => [['pages' => [['index' => 1, 'markdown' => 'text']], 'usage_info' => ['pages_processed' => 1]], null, 'incomplete_text_only_ocr_pages'],
    'gap in indices' => [['pages' => [['index' => 0, 'markdown' => 'a'], ['index' => 2, 'markdown' => 'b']], 'usage_info' => ['pages_processed' => 2]], null, 'incomplete_text_only_ocr_pages'],
    'duplicate indices' => [['pages' => [['index' => 0, 'markdown' => 'a'], ['index' => 0, 'markdown' => 'b']], 'usage_info' => ['pages_processed' => 2]], null, 'incomplete_text_only_ocr_pages'],
    'expected below one' => [['pages' => [['index' => 0, 'markdown' => 'text']], 'usage_info' => ['pages_processed' => 1]], 0, 'invalid_text_only_ocr_response'],
]);

it('rejects untrusted OCR result shapes', function (array $response, string $reason) {
    expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($response))->toThrow(ConversionException::class, $reason);
})->with([
    'missing pages' => [['usage_info' => ['pages_processed' => 1]], 'invalid_text_only_ocr_response'],
    'empty pages' => [['pages' => [], 'usage_info' => ['pages_processed' => 0]], 'invalid_text_only_ocr_response'],
    'missing usage' => [['pages' => [['index' => 0, 'markdown' => 'text']]], 'invalid_text_only_ocr_response'],
    'string page count' => [['pages' => [['index' => 0, 'markdown' => 'text']], 'usage_info' => ['pages_processed' => '1']], 'incomplete_text_only_ocr_pages'],
    'non-array page' => [['pages' => ['text'], 'usage_info' => ['pages_processed' => 1]], 'invalid_text_only_ocr_response'],
    'string index' => [['pages' => [['index' => '0', 'markdown' => 'text']], 'usage_info' => ['pages_processed' => 1]], 'invalid_text_only_ocr_response'],
    'non-string markdown' => [['pages' => [['index' => 0, 'markdown' => 4]], 'usage_info' => ['pages_processed' => 1]], 'invalid_text_only_ocr_response'],
    'non-array images' => [['pages' => [['index' => 0, 'markdown' => 'text', 'images' => 'none']], 'usage_info' => ['pages_processed' => 1]], 'invalid_text_only_ocr_response'],
    'non-array image entry' => [['pages' => [['index' => 0, 'markdown' => 'text', 'images' => ['img.png']]], 'usage_info' => ['pages_processed' => 1]], 'invalid_text_only_ocr_response'],
]);

it('rejects image payloads data URIs raw markup and private signed URLs', function (array $response, string $reason) {
    expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($response, null, 'https://private.example/document?signature=x'))->toThrow(ConversionException::class, $reason);
})->with([
    'image base64 payload' => [['pages' => [['index' => 0, 'markdown' => 'text', 'images' => [['id' => 'img.png', 'image_base64' => 'aGVsbG8=']]]], 'usage_info' => ['pages_processed' => 1]], 'text_only_ocr_image_asset_present'],
    'data URI in text' => [['pages' => [['index' => 0, 'markdown' => 'see data:image/png;base64,aGVsbG8= here']], 'usage_info' => ['pages_processed' => 1]], 'text_only_ocr_link_rejected'],
    'raw HTML image markup' => [['pages' => [['index' => 0, 'markdown' => 'see <img src="chart.png"> here']], 'usage_info' => ['pages_processed' => 1]], 'text_only_ocr_link_rejected'],
    'unclosed image embed' => [['pages' => [['index' => 0, 'markdown' => '![chart](chart.png']], 'usage_info' => ['pages_processed' => 1]], 'text_only_ocr_link_rejected'],
    'private document URL echo' => [['pages' => [['index' => 0, 'markdown' => 'copied https://private.example/document?signature=x token']], 'usage_info' => ['pages_processed' => 1]], 'text_only_ocr_private_url_leak'],
    'credential bearing bare URL' => [['pages' => [['index' => 0, 'markdown' => 'see https://signed.example/file?token=synthetic']], 'usage_info' => ['pages_processed' => 1]], 'text_only_ocr_private_url_leak'],
]);

it('rejects wholly blank projection text', function (array $response) {
    expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($response))->toThrow(ConversionException::class, 'text_only_ocr_text_empty');
})->with([
    'empty page' => [['pages' => [['index' => 0, 'markdown' => '']], 'usage_info' => ['pages_processed' => 1]]],
    'whitespace page' => [['pages' => [['index' => 0, 'markdown' => " \n\t "]], 'usage_info' => ['pages_processed' => 1]]],
    'multiple whitespace pages' => [['pages' => [['index' => 0, 'markdown' => ' '], ['index' => 1, 'markdown' => "\n"]], 'usage_info' => ['pages_processed' => 2]]],
    'reference definition only' => [['pages' => [['index' => 0, 'markdown' => '[ref]: https://example.com/guide']], 'usage_info' => ['pages_processed' => 1]]],
]);

it('rejects invalid UTF-8 markdown', function () {
    $response = ['pages' => [['index' => 0, 'markdown' => "\xff\xfe ordinary"]], 'usage_info' => ['pages_processed' => 1]];
    expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($response))->toThrow(ConversionException::class, 'text_only_ocr_invalid_utf8');
});

it('bounds actual aggregate OCR text output', function () {
    $response = ['pages' => [['index' => 0, 'markdown' => str_repeat('a', 5000000)], ['index' => 1, 'markdown' => str_repeat('b', 5000000)]], 'usage_info' => ['pages_processed' => 2]];
    expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($response))->toThrow(ConversionException::class, 'text_only_ocr_output_limit_exceeded');
});

it('mirrors submission failure handling on the text-only path without retrying', function () {
    Http::fake(['api.mistral.ai/*' => Http::sequence()->push([], 503)->push([], 422)]);
    expect(fn () => app(MistralOcrProvider::class)->submitTextOnly('https://signed.example/private', 10))->toThrow(ConversionException::class, 'provider_submission_outcome_unknown');
    expect(fn () => app(MistralOcrProvider::class)->submitTextOnly('https://signed.example/private', 10))->toThrow(ConversionException::class, 'mistral_ocr_http_422');
    Http::assertSentCount(2);
});

it('refuses missing configuration and unencrypted URLs before any HTTP request on the text-only path', function () {
    config(['wiki_conversion.mistral.api_key' => null]);
    expect(fn () => app(MistralOcrProvider::class)->submitTextOnly('https://signed.example/private', 10))->toThrow(ConversionException::class, 'mistral_configuration_unverified');
    Http::assertNothingSent();
    config(['wiki_conversion.mistral.api_key' => 'test-mistral']);
    expect(fn () => app(MistralOcrProvider::class)->submitTextOnly('http://insecure.example', 1))->toThrow(ConversionException::class, 'ocr_private_document_url_invalid');
    Http::assertNothingSent();
});

it('preserves request id and original accounting evidence when projection later independently rejects invalid empty or whitespace text', function () {
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'mistral-ocr-4-1', 'pages' => [['index' => 0, 'markdown' => 'ordinary page', 'images' => []]], 'usage_info' => ['pages_processed' => 1, 'doc_size_bytes' => 42]], 200, ['x-request-id' => 'text-only-receipt'])]);
    $receipt = app(MistralOcrProvider::class)->submitTextOnly('https://private.example/document?signature=x', 50);
    $originalUsage = $receipt['response']['usage_info'];
    expect(array_keys($receipt))->toBe(['response', 'request_id'])
        ->and($receipt['request_id'])->toBe('text-only-receipt')
        ->and($originalUsage)->toBe(['pages_processed' => 1, 'doc_size_bytes' => 42]);
    $cases = [
        'invalid' => ['pages_processed' => 2, 'markdown' => 'ordinary page', 'reason' => 'incomplete_text_only_ocr_pages'],
        'empty' => ['pages_processed' => 1, 'markdown' => '', 'reason' => 'text_only_ocr_text_empty'],
        'whitespace' => ['pages_processed' => 1, 'markdown' => " \n\t", 'reason' => 'text_only_ocr_text_empty'],
    ];
    foreach ($cases as $case) {
        $response = $receipt['response'];
        $response['pages'][0]['markdown'] = $case['markdown'];
        $response['usage_info']['pages_processed'] = $case['pages_processed'];
        expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($response, 1, 'https://private.example/document?signature=x'))->toThrow(ConversionException::class, $case['reason']);
        expect($receipt['request_id'])->toBe('text-only-receipt')
            ->and($receipt['response']['usage_info'])->toBe($originalUsage)
            ->and($receipt['response']['pages'][0]['markdown'])->toBe('ordinary page');
    }
});

it('returns receipt before a later blank projection without losing request id or accounting evidence', function () {
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'mistral-ocr-4-1', 'pages' => [['index' => 0, 'markdown' => '', 'images' => []]], 'usage_info' => ['pages_processed' => 1, 'doc_size_bytes' => 7]], 200, ['x-request-id' => 'blank-receipt'])]);
    $receipt = app(MistralOcrProvider::class)->submitTextOnly('https://private.example/document?signature=x', 50);
    expect(array_keys($receipt))->toBe(['response', 'request_id'])
        ->and($receipt['request_id'])->toBe('blank-receipt')
        ->and($receipt['response']['usage_info'])->toBe(['pages_processed' => 1, 'doc_size_bytes' => 7]);
    expect(fn () => app(MistralTextOnlyOcrProjection::class)->project($receipt['response'], 1))->toThrow(ConversionException::class, 'text_only_ocr_text_empty');
    expect($receipt['request_id'])->toBe('blank-receipt')
        ->and($receipt['response']['usage_info'])->toBe(['pages_processed' => 1, 'doc_size_bytes' => 7]);
});

it('never includes the private signed URL in projection errors', function () {
    $privateUrl = 'https://private.example/document?signature=synthetic-secret';
    $response = ['pages' => [['index' => 0, 'markdown' => 'copied '.$privateUrl]], 'usage_info' => ['pages_processed' => 1]];
    $caught = null;
    try {
        app(MistralTextOnlyOcrProjection::class)->project($response, null, $privateUrl);
    } catch (ConversionException $exception) {
        $caught = $exception;
    }
    expect($caught)->not->toBeNull();
    expect($caught->getMessage())->toBe('text_only_ocr_private_url_leak')
        ->and($caught->getMessage())->not->toContain('synthetic-secret', 'private.example', $privateUrl)
        ->and($caught->providerEvidence)->toBe([]);
});
