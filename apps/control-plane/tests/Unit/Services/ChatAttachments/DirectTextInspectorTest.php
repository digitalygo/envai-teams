<?php

declare(strict_types=1);

use App\Services\ChatAttachments\DirectTextInspector;
use App\Services\Wiki\WikiException;

it('normalizes BOM and CRLF direct text', function (): void {
    $inspector = app(DirectTextInspector::class);

    expect($inspector->validate("\xEF\xBB\xBFhello\r\nworld\rend\n"))->toBe("hello\nworld\nend\n")
        ->and(mb_strlen($inspector->validate(str_repeat('é', 100000)), 'UTF-8'))->toBe(100000);
});

it('rejects invalid direct text', function (string $contents): void {
    try {
        app(DirectTextInspector::class)->validate($contents);
        $this->fail('Expected direct text rejection.');
    } catch (WikiException $exception) {
        expect($exception->errorCode)->toBe('attachment_direct_text_invalid')
            ->and($exception->status)->toBe(422);
    }
})->with([
    'empty' => [''],
    'only whitespace' => [" \t\r\n"],
    'only bom' => ["\xEF\xBB\xBF"],
    'nul byte' => ["ok\x00text"],
    'invalid utf8' => ["ok\xFFtext"],
    'control character' => ["ok\x07text"],
    'too many unicode chars' => [str_repeat('a', 100001)],
    'too many raw bytes' => [str_repeat('a', DirectTextInspector::MAX_RAW_BYTES + 1)],
]);
