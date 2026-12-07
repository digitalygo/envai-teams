<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConvertedDocument;
use App\Services\Wiki\Conversion\CsvConverter;
use App\Services\Wiki\Conversion\PdfPageInspector;
use App\Services\Wiki\Conversion\SourceFormatInspector;
use App\Services\Wiki\Conversion\XlsxConverter;

final class SpreadsheetOcrPreparer
{
    public function __construct(
        private SourceFormatInspector $inspector,
        private CsvConverter $csv,
        private XlsxConverter $xlsx,
        private SpreadsheetPdfRenderer $renderer,
        private PdfPageInspector $pdfPages,
    ) {}

    public function prepare(string $stagedPath, string $kind, string $expectedSha256, int $expectedBytes, ?\Closure $heartbeat = null): ConvertedDocument
    {
        if (! in_array($kind, ['csv', 'xlsx'], true)) {
            throw new ConversionException('unsupported_source_format');
        }
        $this->assertSnapshot($stagedPath, $expectedSha256, $expectedBytes);
        $inspection = $this->inspector->inspect($stagedPath, 'source.'.$kind);
        if (($inspection['format'] ?? null) !== $kind || ($inspection['byte_size'] ?? null) !== $expectedBytes) {
            throw new ConversionException('source_mime_mismatch');
        }
        $canonical = null;
        $pdfPath = null;
        try {
            $canonical = $kind === 'csv'
                ? $this->csv->convert($stagedPath, null, null, $heartbeat)
                : $this->xlsx->convert($stagedPath, $heartbeat);
            $pdfPath = $this->renderer->render($canonical->path, $kind, $canonical->metadata);
            $pdfInspection = $this->pdfPages->inspect($pdfPath);
            if (($pdfInspection['encrypted'] ?? false) === true || ($pdfInspection['pages'] ?? 0) < 1) {
                throw new ConversionException('invalid_or_encrypted_pdf');
            }
            $preparedSha256 = hash_file('sha256', $pdfPath);
            $preparedBytes = filesize($pdfPath);
            if ($preparedSha256 === false || $preparedBytes === false || $preparedBytes < 1) {
                throw new ConversionException('pdf_preparation_incomplete');
            }
            $document = new ConvertedDocument($pdfPath, [
                ...$canonical->metadata,
                'kind' => $kind,
                'format' => $kind,
                'mime_type' => 'application/pdf',
                'source_sha256' => $expectedSha256,
                'source_bytes' => $expectedBytes,
                'pages' => $pdfInspection['pages'],
                'prepared_sha256' => $preparedSha256,
                'prepared_bytes' => $preparedBytes,
                'complete' => true,
            ]);
            $pdfPath = null;

            return $document;
        } finally {
            $canonical?->remove();
            if ($pdfPath !== null && is_file($pdfPath)) {
                unlink($pdfPath);
            }
        }
    }

    private function assertSnapshot(string $stagedPath, string $expectedSha256, int $expectedBytes): void
    {
        if (! is_file($stagedPath)) {
            throw new ConversionException('original_unavailable', true);
        }
        if (preg_match('/^[a-f0-9]{64}$/D', $expectedSha256) !== 1 || $expectedBytes < 1) {
            throw new ConversionException('original_checksum_mismatch');
        }
        $bytes = filesize($stagedPath);
        if ($bytes === false || $bytes !== $expectedBytes) {
            throw new ConversionException('original_checksum_mismatch');
        }
        $sha256 = hash_file('sha256', $stagedPath);
        if ($sha256 === false || ! hash_equals($expectedSha256, $sha256)) {
            throw new ConversionException('original_checksum_mismatch');
        }
    }
}
