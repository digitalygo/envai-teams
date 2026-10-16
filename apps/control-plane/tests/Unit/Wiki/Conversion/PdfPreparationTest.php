<?php

declare(strict_types=1);

use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\PdfDocumentPreparer;
use App\Services\Wiki\Conversion\SourceFormatInspector;
use App\Services\Wiki\Conversion\TemporaryDocument;
use Symfony\Component\Process\Process;

function preparationPdf(): string
{
    $body = "%PDF-1.4\n";
    $objects = ['<< /Type /Catalog /Pages 2 0 R >>', '<< /Type /Pages /Kids [3 0 R] /Count 1 >>', '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>'];
    $offsets = [];
    foreach ($objects as $index => $object) {
        $offsets[] = strlen($body);
        $body .= ($index + 1)." 0 obj\n".$object."\nendobj\n";
    }
    $xref = strlen($body);
    $body .= "xref\n0 4\n0000000000 65535 f \n";
    foreach ($offsets as $offset) {
        $body .= sprintf("%010d 00000 n \n", $offset);
    }

    return $body."trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n".$xref."\n%%EOF\n";
}

it('validates bounded PDF prefixes structurally and preserves original bytes', function (string $prefix): void {
    $path = TemporaryDocument::create();
    $bytes = $prefix.preparationPdf();
    file_put_contents($path, $bytes);
    $prepared = app(PdfDocumentPreparer::class)->prepare($path);
    expect(file_get_contents($path))->toBe($bytes)->and(file_get_contents($prepared->path))->toStartWith('%PDF-');
    expect($prepared->metadata['pages'])->toBe(1)->and($prepared->metadata['prefix_removed_bytes'])->toBe(strlen($prefix));
    expect(app(SourceFormatInspector::class)->inspect($path, 'source.pdf')['mime_type'])->toBe('application/pdf');
    $prepared->remove();
    unlink($path);
})->with(['', " \n\t", "\xEF\xBB\xBF\r\n", str_repeat(' ', 1024)]);

it('rejects arbitrary preambles excessive prefixes and structurally corrupt PDFs', function (string $bytes): void {
    $path = TemporaryDocument::create();
    file_put_contents($path, $bytes);
    expect(fn () => app(PdfDocumentPreparer::class)->prepare($path))->toThrow(ConversionException::class);
    unlink($path);
})->with(['html'.preparationPdf(), str_repeat(' ', 1025).preparationPdf(), "%PDF-1.4\nnot a document"]);

it('decrypts empty-password PDFs and distinguishes password-protected inputs', function (): void {
    $input = TemporaryDocument::create();
    $encrypted = TemporaryDocument::create();
    file_put_contents($input, preparationPdf());
    (new Process(['qpdf', '--encrypt', '', 'owner-password-fixture', '256', '--', $input, $encrypted]))->mustRun();
    $sha = hash_file('sha256', $encrypted);
    $prepared = app(PdfDocumentPreparer::class)->prepare($encrypted);
    expect($prepared->metadata['empty_password_removed'])->toBeTrue()->and(hash_file('sha256', $encrypted))->toBe($sha);
    $prepared->remove();
    (new Process(['qpdf', '--encrypt', 'required-password-fixture', 'owner-password-fixture', '256', '--', $input, $encrypted]))->mustRun();
    expect(fn () => app(PdfDocumentPreparer::class)->prepare($encrypted))->toThrow(ConversionException::class, 'pdf_password_required');
    unlink($input);
    unlink($encrypted);
});
