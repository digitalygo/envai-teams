<?php

declare(strict_types=1);

use App\Services\ChatAttachments\ProtectedPdfInspector;
use App\Services\Wiki\Conversion\TemporaryDocument;
use App\Services\Wiki\WikiException;
use Symfony\Component\Process\Process;

require_once __DIR__.'/../../Support/ChatAttachmentFixtures.php';

function writeProtectedPdf(array $pages): string
{
    require_once __DIR__.'/../../Support/ChatAttachmentFixtures.php';
    $path = TemporaryDocument::create();
    file_put_contents($path, protectedPdfContents($pages));

    return $path;
}

it('accepts digital pdfs with extractable text on every page', function (): void {
    $path = writeProtectedPdf([['text' => 'First page'], ['text' => 'Second page']]);
    try {
        expect(app(ProtectedPdfInspector::class)->inspect($path))->toBe(['pages' => 2]);
    } finally {
        unlink($path);
    }
});

it('rejects pdfs without extractable text on a page', function (array $pages): void {
    $path = writeProtectedPdf($pages);
    try {
        app(ProtectedPdfInspector::class)->inspect($path);
        $this->fail('A pdf without extractable text was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_text_pdf_invalid')->and($error->status)->toBe(422);
    } finally {
        unlink($path);
    }
})->with([
    'scanned' => [[[]]],
    'mixed' => [[['text' => 'First page'], []]],
]);

it('rejects pdfs with raster images over the page limit and malformed bytes', function (): void {
    $image = writeProtectedPdf([['text' => 'Image page', 'image' => 1]]);
    try {
        app(ProtectedPdfInspector::class)->inspect($image);
        $this->fail('A pdf with a raster image was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_text_pdf_invalid');
    } finally {
        unlink($image);
    }
    $many = writeProtectedPdf([['text' => 'First'], ['text' => 'Second']]);
    config(['chat_attachments.max_protected_pages' => 1]);
    try {
        app(ProtectedPdfInspector::class)->inspect($many);
        $this->fail('An oversize protected pdf was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_text_pdf_invalid');
    } finally {
        unlink($many);
    }
    $corrupt = TemporaryDocument::create();
    file_put_contents($corrupt, '%PDF-1.4\nnot a document');
    try {
        app(ProtectedPdfInspector::class)->inspect($corrupt);
        $this->fail('A malformed pdf was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_text_pdf_invalid');
    } finally {
        unlink($corrupt);
    }
});

it('rejects non pdf bytes and oversize protected payloads', function (): void {
    $notPdf = TemporaryDocument::create();
    file_put_contents($notPdf, 'Complete source text');
    try {
        app(ProtectedPdfInspector::class)->inspect($notPdf);
        $this->fail('A non pdf was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_text_pdf_invalid');
    } finally {
        unlink($notPdf);
    }
    $oversize = writeProtectedPdf([['text' => 'Oversize source']]);
    config(['chat_attachments.max_protected_bytes' => 8]);
    try {
        app(ProtectedPdfInspector::class)->inspect($oversize);
        $this->fail('An oversize protected pdf was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_text_pdf_invalid');
    } finally {
        unlink($oversize);
    }
    $extracted = writeProtectedPdf([['text' => 'Extracted source text']]);
    config(['chat_attachments.max_protected_bytes' => 5242880, 'chat_attachments.max_protected_extracted_bytes' => 2]);
    try {
        app(ProtectedPdfInspector::class)->inspect($extracted);
        $this->fail('An oversize extracted text was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_text_pdf_invalid');
    } finally {
        unlink($extracted);
    }
});

it('rejects encrypted protected pdfs', function (): void {
    $input = writeProtectedPdf([['text' => 'Encrypted source']]);
    $output = TemporaryDocument::create();
    (new Process(['qpdf', '--encrypt', 'owner-password-fixture', 'owner-password-fixture', '256', '--', $input, $output]))->mustRun();
    try {
        app(ProtectedPdfInspector::class)->inspect($output);
        $this->fail('An encrypted pdf was accepted');
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('protected_text_pdf_invalid')->and($error->status)->toBe(422);
    } finally {
        unlink($input);
        unlink($output);
    }
});
