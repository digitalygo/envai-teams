<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConvertedDocument;
use App\Services\Wiki\Conversion\TemporaryDocument;
use finfo;

final class DocxPdfRenderer
{
    private const DOCX_MIME = 'application/vnd.openxmlformats-officedocument.wordprocessingml.document';

    private const PDF_MIME = 'application/pdf';

    private const UPLOAD_FILENAME = 'source.docx';

    public function render(string $sourcePath): ConvertedDocument
    {
        $maxInputBytes = $this->limit('docx_pdf_max_input_bytes', 5242880, 1, PHP_INT_MAX);
        $maxOutputBytes = $this->limit('docx_pdf_max_output_bytes', 67108864, 1, PHP_INT_MAX);
        $timeoutSeconds = $this->limit('docx_pdf_timeout_seconds', 120, 1, 600);
        $endpoint = $this->endpoint();
        $this->assertStagedDocx($sourcePath, $maxInputBytes);
        if (! function_exists('curl_init')) {
            throw $this->failed();
        }

        $outputPath = TemporaryDocument::create();
        $handle = fopen($outputPath, 'wb+');
        if ($handle === false) {
            $this->removeQuietly($outputPath);
            throw $this->failed();
        }

        $overflow = false;
        $writtenBytes = 0;
        $statusCode = 0;
        $contentType = '';
        try {
            $curl = curl_init($endpoint);
            if ($curl === false) {
                throw $this->failed();
            }
            try {
                curl_setopt_array($curl, [
                    CURLOPT_POST => true,
                    CURLOPT_POSTFIELDS => ['files' => new \CURLFile($sourcePath, self::DOCX_MIME, self::UPLOAD_FILENAME)],
                    CURLOPT_HTTPHEADER => ['Expect:'],
                    CURLOPT_FOLLOWLOCATION => false,
                    CURLOPT_MAXREDIRS => 0,
                    CURLOPT_PROTOCOLS => CURLPROTO_HTTP | CURLPROTO_HTTPS,
                    CURLOPT_PROXY => '',
                    CURLOPT_CONNECTTIMEOUT => min(5, $timeoutSeconds),
                    CURLOPT_TIMEOUT => $timeoutSeconds,
                    CURLOPT_HEADERFUNCTION => static function ($connection, string $header) use (&$statusCode, &$contentType, &$overflow, $maxOutputBytes): int {
                        $length = strlen($header);
                        $trimmed = trim($header);
                        if (preg_match('#^HTTP/\S+\s+(\d{3})\b#', $trimmed, $matches) === 1) {
                            $statusCode = (int) $matches[1];
                            if ($statusCode >= 100 && $statusCode < 200) {
                                return $length;
                            }
                            if ($statusCode !== 200) {
                                $overflow = true;

                                return 0;
                            }

                            return $length;
                        }
                        if (preg_match('/^content-length:\s*(\d+)\s*$/i', $trimmed, $matches) === 1 && (int) $matches[1] > $maxOutputBytes) {
                            $overflow = true;

                            return 0;
                        }
                        if (preg_match('/^content-type:\s*([^\s;]+)/i', $trimmed, $matches) === 1) {
                            $contentType = strtolower($matches[1]);
                        }

                        return $length;
                    },
                    CURLOPT_WRITEFUNCTION => static function ($connection, string $chunk) use ($handle, &$writtenBytes, &$overflow, $maxOutputBytes): int {
                        $chunkLength = strlen($chunk);
                        if ($chunkLength === 0) {
                            return 0;
                        }
                        if ($writtenBytes + $chunkLength > $maxOutputBytes) {
                            $overflow = true;

                            return 0;
                        }
                        $offset = 0;
                        while ($offset < $chunkLength) {
                            $written = fwrite($handle, substr($chunk, $offset));
                            if ($written === false || $written === 0) {
                                $overflow = true;

                                return 0;
                            }
                            $offset += $written;
                        }
                        $writtenBytes += $chunkLength;

                        return $chunkLength;
                    },
                ]);
                curl_exec($curl);
                $error = curl_errno($curl);
                $httpCode = (int) curl_getinfo($curl, CURLINFO_RESPONSE_CODE);
            } finally {
                curl_close($curl);
            }
        } catch (\Throwable) {
            $this->removeQuietly($outputPath);
            throw $this->failed();
        } finally {
            fclose($handle);
        }

        if (($error ?? 1) !== 0 || $overflow || $statusCode !== 200 || $httpCode !== 200 || $writtenBytes < 1 || $writtenBytes > $maxOutputBytes) {
            $this->removeQuietly($outputPath);
            throw $this->failed();
        }
        if ($contentType !== '' && $contentType !== self::PDF_MIME) {
            $this->removeQuietly($outputPath);
            throw $this->failed();
        }
        if (! $this->assertRenderedPdf($outputPath, $writtenBytes)) {
            $this->removeQuietly($outputPath);
            throw $this->failed();
        }
        if (! chmod($outputPath, 0600)) {
            $this->removeQuietly($outputPath);
            throw $this->failed();
        }

        return new ConvertedDocument($outputPath, [
            'converter' => 'docx_pdf_libreoffice',
            'version' => '1',
            'complete' => true,
            'source_format' => 'docx',
            'source_mime_type' => self::DOCX_MIME,
            'format' => 'pdf',
            'mime_type' => self::PDF_MIME,
            'macro_execution' => false,
            'external_fetch' => false,
        ]);
    }

    private function assertStagedDocx(string $sourcePath, int $maxInputBytes): void
    {
        if (! is_file($sourcePath) || ! is_readable($sourcePath)) {
            throw $this->failed();
        }
        $bytes = filesize($sourcePath);
        if ($bytes === false || $bytes < 1 || $bytes > $maxInputBytes) {
            throw $this->failed();
        }
        $mime = (new finfo(FILEINFO_MIME_TYPE))->file($sourcePath);
        if ($mime === self::DOCX_MIME) {
            return;
        }
        if ($mime === 'application/zip' && $this->isWordProcessingPackage($sourcePath)) {
            return;
        }
        throw $this->failed();
    }

    private function isWordProcessingPackage(string $sourcePath): bool
    {
        $zip = new \ZipArchive;
        if ($zip->open($sourcePath, \ZipArchive::RDONLY) !== true) {
            return false;
        }
        try {
            return $zip->locateName('word/document.xml') !== false;
        } finally {
            $zip->close();
        }
    }

    private function assertRenderedPdf(string $path, int $writtenBytes): bool
    {
        $actualBytes = filesize($path);

        return $actualBytes !== false
            && $actualBytes === $writtenBytes
            && $actualBytes >= 5
            && (new finfo(FILEINFO_MIME_TYPE))->file($path) === self::PDF_MIME
            && $this->hasPdfMagicAndTrailer($path, $actualBytes);
    }

    private function hasPdfMagicAndTrailer(string $path, int $bytes): bool
    {
        $handle = fopen($path, 'rb');
        if ($handle === false) {
            return false;
        }
        try {
            $head = fread($handle, 5);
            if ($head !== '%PDF-') {
                return false;
            }
            $tailLength = min(1024, $bytes);
            if (fseek($handle, $bytes - $tailLength) !== 0) {
                return false;
            }
            $tail = fread($handle, $tailLength);

            return is_string($tail) && str_contains($tail, '%%EOF');
        } finally {
            fclose($handle);
        }
    }

    private function endpoint(): string
    {
        $base = trim((string) config('chat_attachments.docx_pdf_url', ''));
        if ($base === '' || preg_match('/[\s\x00-\x1F\x7F]/', $base) === 1) {
            throw $this->failed();
        }
        $parts = parse_url($base);
        if ($parts === false
            || ! in_array($parts['scheme'] ?? '', ['http', 'https'], true)
            || ($parts['host'] ?? '') === ''
            || isset($parts['user'])
            || isset($parts['pass'])
            || isset($parts['query'])
            || isset($parts['fragment'])) {
            throw $this->failed();
        }
        if (isset($parts['port']) && ($parts['port'] < 1 || $parts['port'] > 65535)) {
            throw $this->failed();
        }
        $authority = $parts['host'].(isset($parts['port']) ? ':'.$parts['port'] : '');
        $prefix = rtrim($parts['path'] ?? '', '/');

        return $parts['scheme'].'://'.$authority.$prefix.'/forms/libreoffice/convert';
    }

    private function limit(string $key, int $default, int $minimum, int $maximum): int
    {
        $value = config('chat_attachments.'.$key, $default);
        if (! is_int($value)) {
            $value = is_numeric($value) ? (int) $value : $default;
        }

        return max($minimum, min($maximum, $value));
    }

    private function removeQuietly(string $path): void
    {
        if (is_file($path)) {
            unlink($path);
        }
    }

    private function failed(): ConversionException
    {
        return new ConversionException('docx_pdf_render_failed');
    }
}
