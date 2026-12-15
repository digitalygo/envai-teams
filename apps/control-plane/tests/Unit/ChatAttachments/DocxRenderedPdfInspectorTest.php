<?php

declare(strict_types=1);

use App\Services\ChatAttachments\DocxRenderedPdfInspector;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\TemporaryDocument;

require_once __DIR__.'/../../Support/ChatAttachmentFixtures.php';

function docxRenderedPdfFixturePath(array $pages): string
{
    $path = TemporaryDocument::create();
    file_put_contents($path, protectedPdfContents($pages));

    return $path;
}

function docxRenderedStubBinary(string $body): string
{
    $path = TemporaryDocument::create().'.sh';
    file_put_contents($path, "#!/bin/sh\n".$body."\n");
    chmod($path, 0755);

    return $path;
}

function docxRenderedExpectFailure(string $reason, callable $callback): void
{
    try {
        $callback();
    } catch (ConversionException $error) {
        expect($error->reason)->toBe($reason);

        return;
    }
    $this->fail('Expected a '.$reason.' failure');
}

it('inspects rendered pdfs with text and accepts them', function (): void {
    $path = docxRenderedPdfFixturePath([['text' => 'Rendered DOCX text']]);
    try {
        $inspector = app(DocxRenderedPdfInspector::class);
        expect($inspector->inspect($path))->toBe(['pages' => 1, 'encrypted' => false]);
        $inspector->assertHasTextOrImage($path);
    } finally {
        unlink($path);
    }
});

it('accepts a rendered pdf whose page carries only an image', function (): void {
    $path = docxRenderedPdfFixturePath([['image' => 1]]);
    try {
        $inspector = app(DocxRenderedPdfInspector::class);
        expect($inspector->inspect($path))->toBe(['pages' => 1, 'encrypted' => false]);
        $inspector->assertHasTextOrImage($path);
    } finally {
        unlink($path);
    }
});

it('rejects blank and malformed rendered pdfs before any acceptance', function (): void {
    $inspector = app(DocxRenderedPdfInspector::class);
    $blank = docxRenderedPdfFixturePath([[[]]]);
    $corrupt = TemporaryDocument::create();
    file_put_contents($corrupt, '%PDF-1.4 garbage without a document');
    try {
        docxRenderedExpectFailure('pdf_preparation_incomplete', static fn () => $inspector->assertHasTextOrImage($blank));
        docxRenderedExpectFailure('invalid_or_encrypted_pdf', static fn () => $inspector->inspect($corrupt));
        docxRenderedExpectFailure('invalid_or_encrypted_pdf', static fn () => $inspector->assertHasTextOrImage($corrupt));
    } finally {
        unlink($blank);
        unlink($corrupt);
    }
});

it('bounds pdfinfo stdout and stderr while reading', function (): void {
    $loudStdout = docxRenderedStubBinary("printf 'Pages: 1\\n'; head -c 200000 /dev/zero | tr '\\0' 'x'");
    $loudStderr = docxRenderedStubBinary("printf 'Pages: 1\\n'; head -c 200000 /dev/zero | tr '\\0' 'x' >&2");
    try {
        config(['wiki_conversion.pdfinfo' => $loudStdout]);
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => (new DocxRenderedPdfInspector(maxInfoOutputBytes: 1024))->inspect(__FILE__),
        );
        config(['wiki_conversion.pdfinfo' => $loudStderr]);
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => (new DocxRenderedPdfInspector(maxStderrBytes: 1024))->inspect(__FILE__),
        );
    } finally {
        unlink($loudStdout);
        unlink($loudStderr);
    }
});

it('preserves the password failure reason for pdfinfo', function (): void {
    $stub = docxRenderedStubBinary("printf 'Incorrect password\\n' >&2; exit 1");
    try {
        config(['wiki_conversion.pdfinfo' => $stub]);
        docxRenderedExpectFailure(
            'pdf_password_required',
            static fn () => app(DocxRenderedPdfInspector::class)->inspect(__FILE__),
        );
    } finally {
        unlink($stub);
    }
});

it('times out a slow pdfinfo within the configured bound', function (): void {
    $stub = docxRenderedStubBinary('sleep 10');
    try {
        config(['wiki_conversion.pdfinfo' => $stub]);
        $started = microtime(true);
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => (new DocxRenderedPdfInspector(timeoutSeconds: 1))->inspect(__FILE__),
        );
        expect(microtime(true) - $started)->toBeLessThan(4.0);
    } finally {
        unlink($stub);
    }
});

it('bounds the pdfimages listing while reading', function (): void {
    $stub = docxRenderedStubBinary("printf 'page image\\n'; head -c 200000 /dev/zero | tr '\\0' 'x'");
    try {
        config(['wiki_conversion.pdfimages' => $stub]);
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => (new DocxRenderedPdfInspector(maxImagesOutputBytes: 1024))->assertHasTextOrImage(__FILE__),
        );
    } finally {
        unlink($stub);
    }
});

it('bounds extracted text and its stderr while reading', function (): void {
    $images = docxRenderedStubBinary("printf 'page image\\n----\\n'");
    $loudText = docxRenderedStubBinary("head -c 200000 /dev/zero | tr '\\0' 'x'");
    $loudStderr = docxRenderedStubBinary("printf 'text'; head -c 200000 /dev/zero | tr '\\0' 'x' >&2");
    config(['wiki_conversion.pdfimages' => $images, 'chat_attachments.max_protected_extracted_bytes' => 1024]);
    try {
        config(['wiki_conversion.pdftotext' => $loudText]);
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => app(DocxRenderedPdfInspector::class)->assertHasTextOrImage(__FILE__),
        );
        config(['wiki_conversion.pdftotext' => $loudStderr]);
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => (new DocxRenderedPdfInspector(maxStderrBytes: 1024))->assertHasTextOrImage(__FILE__),
        );
    } finally {
        unlink($images);
        unlink($loudText);
        unlink($loudStderr);
    }
});

it('times out a slow pdftotext within the configured bound', function (): void {
    $images = docxRenderedStubBinary("printf 'page image\\n----\\n'");
    $slow = docxRenderedStubBinary('sleep 10');
    config(['wiki_conversion.pdfimages' => $images, 'wiki_conversion.pdftotext' => $slow]);
    try {
        $started = microtime(true);
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => (new DocxRenderedPdfInspector(timeoutSeconds: 1))->assertHasTextOrImage(__FILE__),
        );
        expect(microtime(true) - $started)->toBeLessThan(4.0);
    } finally {
        unlink($images);
        unlink($slow);
    }
});

it('fails closed for missing or empty inspection binaries', function (): void {
    config(['wiki_conversion.pdfinfo' => '/tmp/envai-missing-docx-pdfinfo']);
    docxRenderedExpectFailure(
        'invalid_or_encrypted_pdf',
        static fn () => app(DocxRenderedPdfInspector::class)->inspect(__FILE__),
    );
    config(['wiki_conversion.pdfinfo' => '']);
    docxRenderedExpectFailure(
        'invalid_or_encrypted_pdf',
        static fn () => app(DocxRenderedPdfInspector::class)->inspect(__FILE__),
    );
});

it('fails closed when pdfinfo omits the page count or limits are unusable', function (): void {
    $noPages = docxRenderedStubBinary("printf 'Title: synthetic\\n'");
    $images = docxRenderedStubBinary("printf 'page image\\n----\\n'");
    config(['wiki_conversion.pdfinfo' => $noPages, 'wiki_conversion.pdfimages' => $images]);
    try {
        docxRenderedExpectFailure(
            'pdf_page_count_unavailable',
            static fn () => app(DocxRenderedPdfInspector::class)->inspect(__FILE__),
        );
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => (new DocxRenderedPdfInspector(timeoutSeconds: 0))->inspect(__FILE__),
        );
        config(['chat_attachments.max_protected_extracted_bytes' => 0]);
        docxRenderedExpectFailure(
            'invalid_or_encrypted_pdf',
            static fn () => app(DocxRenderedPdfInspector::class)->assertHasTextOrImage(__FILE__),
        );
    } finally {
        unlink($noPages);
        unlink($images);
    }
});
