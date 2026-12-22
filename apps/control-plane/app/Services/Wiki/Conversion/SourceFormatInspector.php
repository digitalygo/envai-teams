<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use finfo;

final class SourceFormatInspector
{
    public function inspect(string $path, string $originalName): array
    {
        $bytes = filesize($path);
        if ($bytes === false || $bytes > SourceUploadLimits::bytes(pathinfo($originalName, PATHINFO_EXTENSION), true)) {
            throw new ConversionException('upload_too_large');
        }
        $format = strtolower(pathinfo($originalName, PATHINFO_EXTENSION));
        $mime = (new finfo(FILEINFO_MIME_TYPE))->file($path);
        $prefix = file_get_contents($path, false, null, 0, 512);
        if (! in_array($format, ['md', 'txt', 'csv', 'xlsx', 'pdf', 'docx', 'mp3', 'mp4'], true)) {
            throw new ConversionException('unsupported_source_format');
        }
        if (in_array($format, ['md', 'txt', 'csv'], true)) {
            $bomText = str_starts_with($prefix, "\xFF\xFE") || str_starts_with($prefix, "\xFE\xFF") || str_starts_with($prefix, "\x00\x00\xFE\xFF");
            if (! str_starts_with($mime, 'text/') && ! in_array($mime, ['application/x-empty', 'inode/x-empty', 'application/csv'], true) && ! $bomText) {
                throw new ConversionException('source_mime_mismatch');
            }
            $mime = $format === 'csv' ? 'text/csv' : ($format === 'md' ? 'text/markdown' : 'text/plain');
        } elseif (in_array($format, ['xlsx', 'docx'], true)) {
            $archive = new SafeOoxmlArchive($path);
            try {
                $expected = $format === 'xlsx' ? 'xl/workbook.xml' : 'word/document.xml';
                $other = $format === 'xlsx' ? 'word/document.xml' : 'xl/workbook.xml';
                if (! $archive->has('[Content_Types].xml') || ! $archive->has($expected) || $archive->has($other)) {
                    throw new ConversionException('source_mime_mismatch');
                }
            } finally {
                $archive->close();
            }
            $mime = $format === 'xlsx' ? 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' : 'application/vnd.openxmlformats-officedocument.wordprocessingml.document';
        } elseif ($format === 'pdf') {
            $prepared = app(PdfDocumentPreparer::class)->prepare($path);
            $prepared->remove();
            $mime = 'application/pdf';
        } elseif ($format === 'mp3' && (! in_array($mime, ['audio/mpeg', 'audio/mp3'], true) || (! str_starts_with($prefix, 'ID3') && (strlen($prefix) < 2 || ord($prefix[0]) !== 255 || (ord($prefix[1]) & 224) !== 224)))) {
            throw new ConversionException('source_mime_mismatch');
        } elseif ($format === 'mp4' && (! in_array($mime, ['video/mp4', 'audio/mp4', 'application/mp4'], true) || substr($prefix, 4, 4) !== 'ftyp')) {
            throw new ConversionException('source_mime_mismatch');
        }

        return ['format' => $format, 'mime_type' => $mime, 'byte_size' => $bytes, 'converter' => match ($format) {
            'md', 'txt' => 'native_text', 'csv' => 'native_csv', 'xlsx' => 'native_xlsx', 'pdf', 'docx' => 'mistral_ocr', 'mp3', 'mp4' => 'elevenlabs_scribe',
        }, 'converter_version' => '1'];
    }
}
