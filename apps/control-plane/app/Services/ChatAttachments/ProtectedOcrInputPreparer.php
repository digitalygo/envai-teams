<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConvertedDocument;
use App\Services\Wiki\Conversion\PdfDocumentPreparer;
use App\Services\Wiki\Conversion\SourceFormatInspector;
use App\Services\Wiki\Conversion\TemporaryDocument;
use finfo;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\Storage;

final class ProtectedOcrInputPreparer
{
    public function __construct(
        private readonly ProtectedOcrAttemptService $attempts,
        private readonly SpreadsheetOcrPreparer $spreadsheet,
        private readonly PdfDocumentPreparer $pdf,
        private readonly SourceFormatInspector $inspector,
        private readonly DocxPdfRenderer $docxRenderer,
        private readonly DocxRenderedPdfInspector $docxPdfInspector,
    ) {}

    public function prepare(#[\SensitiveParameter] array $proof): ConvertedDocument
    {
        return $this->prepareSnapshot($this->attempts->snapshotLocatorForReservedAttempt($proof));
    }

    public function prepareSnapshot(#[\SensitiveParameter] array $locator): ConvertedDocument
    {
        $sourceFormat = $locator['source_format'] ?? null;
        if (! in_array($sourceFormat, ['pdf', 'docx', 'csv', 'xlsx'], true)) {
            throw new ConversionException('unsupported_source_format');
        }
        $stagedPath = $this->stage($locator);
        try {
            if ($sourceFormat === 'pdf') {
                return $this->preparePdf($locator, $stagedPath);
            }
            if ($sourceFormat === 'docx') {
                return $this->prepareDocx($locator, $stagedPath);
            }

            return $this->prepareSpreadsheet($locator, $stagedPath, $sourceFormat);
        } finally {
            if (is_file($stagedPath)) {
                unlink($stagedPath);
            }
        }
    }

    private function stage(array $locator): string
    {
        $expectedSha = $locator['original_sha256'] ?? null;
        $expectedBytes = $locator['original_bytes'] ?? null;
        $diskName = $locator['storage_disk'] ?? null;
        $storageKey = $locator['storage_key'] ?? null;
        $versionId = $locator['storage_version_id'] ?? null;
        if (! is_string($expectedSha) || preg_match('/^[0-9a-f]{64}$/D', $expectedSha) !== 1 || ! is_int($expectedBytes) || $expectedBytes < 1 || $expectedBytes > (int) config('chat_attachments.max_original_bytes')) {
            throw new ConversionException('original_size_mismatch', true);
        }
        if (! is_string($diskName) || $diskName === '' || str_contains($diskName, "\0") || ! is_string($storageKey) || $storageKey === '' || str_contains($storageKey, "\0")) {
            throw new ConversionException('original_unavailable', true);
        }
        if ($versionId !== null && (! is_string($versionId) || $versionId === '' || str_contains($versionId, "\0"))) {
            throw new ConversionException('original_unavailable', true);
        }
        $expectedKey = $this->expectedStorageKey($locator);
        if ($expectedKey === null || ! hash_equals($expectedKey, $storageKey)) {
            throw new ConversionException('original_unavailable', true);
        }
        $expectedMime = match ($locator['source_format'] ?? null) {
            'pdf' => 'application/pdf',
            'docx' => 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
            'csv' => 'text/csv',
            'xlsx' => 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
            default => null,
        };
        if ($expectedMime === null) {
            throw new ConversionException('unsupported_source_format');
        }
        $sourceMime = $locator['source_mime_type'] ?? null;
        $privateMime = $locator['private_mime_type'] ?? null;
        if (! is_string($sourceMime) || ! hash_equals($expectedMime, $sourceMime) || ! is_string($privateMime) || ! hash_equals($expectedMime, $privateMime)) {
            throw new ConversionException('source_mime_mismatch');
        }
        try {
            $storage = Storage::disk($diskName);
        } catch (\Throwable) {
            throw new ConversionException('original_storage_unavailable', true);
        }
        if (! app()->environment('testing') && ! $storage instanceof AwsS3V3Adapter) {
            throw new ConversionException('original_storage_unavailable', true);
        }
        $stagedPath = TemporaryDocument::create();
        $stream = null;
        $output = null;
        try {
            if ($storage instanceof AwsS3V3Adapter) {
                $result = $storage->getClient()->getObject(['Bucket' => $storage->getConfig()['bucket'], 'Key' => $storage->path($storageKey), ...($versionId !== null ? ['VersionId' => $versionId] : []), '@http' => ['stream' => true]]);
                $body = $result['Body'] ?? null;
                if (! is_object($body) || ! method_exists($body, 'detach')) {
                    throw new ConversionException('original_storage_unavailable', true);
                }
                $stream = $body->detach();
                if (! is_resource($stream)) {
                    if (method_exists($body, 'close')) {
                        $body->close();
                    }
                    throw new ConversionException('original_storage_unavailable', true);
                }
            } elseif (app()->environment('testing') && $versionId === null) {
                $stream = $storage->readStream($storageKey);
            } else {
                throw new ConversionException('original_storage_unavailable', true);
            }
            if (! is_resource($stream)) {
                throw new ConversionException('original_storage_unavailable', true);
            }
            $output = fopen($stagedPath, 'wb');
            if ($output === false) {
                throw new ConversionException('temporary_storage_unavailable', true);
            }
            $hash = hash_init('sha256');
            $size = 0;
            $emptyReads = 0;
            $deadline = hrtime(true) + 60 * 1_000_000_000;
            while (! feof($stream)) {
                if (hrtime(true) >= $deadline) {
                    throw new ConversionException('original_read_failed', true);
                }
                stream_set_timeout($stream, max(1, min(5, (int) (($deadline - hrtime(true)) / 1_000_000_000))));
                $chunk = fread($stream, 65_536);
                if ($chunk === false || (stream_get_meta_data($stream)['timed_out'] ?? false)) {
                    throw new ConversionException('original_read_failed', true);
                }
                if ($chunk === '') {
                    $emptyReads++;
                    if ($emptyReads >= 100) {
                        throw new ConversionException('original_read_failed', true);
                    }

                    continue;
                }
                $emptyReads = 0;
                $size += strlen($chunk);
                if ($size > $expectedBytes) {
                    throw new ConversionException('original_size_mismatch');
                }
                hash_update($hash, $chunk);
                TemporaryDocument::write($output, $chunk);
            }
            if ($size !== $expectedBytes) {
                throw new ConversionException('original_size_mismatch');
            }
            if (! hash_equals($expectedSha, hash_final($hash))) {
                throw new ConversionException('original_checksum_mismatch');
            }
        } catch (\Throwable $error) {
            if (is_resource($output)) {
                fclose($output);
            }
            if (is_resource($stream)) {
                fclose($stream);
            }
            if (is_file($stagedPath)) {
                unlink($stagedPath);
            }
            if ($error instanceof ConversionException) {
                throw $error;
            }
            throw new ConversionException('original_storage_unavailable', true);
        }
        fclose($output);
        fclose($stream);
        if (! is_file($stagedPath) || ! chmod($stagedPath, 0600)) {
            if (is_file($stagedPath)) {
                unlink($stagedPath);
            }
            throw new ConversionException('temporary_storage_unavailable', true);
        }
        $stagedBytes = filesize($stagedPath);
        $stagedSha = hash_file('sha256', $stagedPath);
        if ($stagedBytes !== $expectedBytes || $stagedSha === false || ! hash_equals($expectedSha, $stagedSha)) {
            unlink($stagedPath);
            throw new ConversionException('original_checksum_mismatch');
        }

        return $stagedPath;
    }

    private function expectedStorageKey(array $locator): ?string
    {
        foreach (['project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id'] as $key) {
            $value = $locator[$key] ?? null;
            if (! is_string($value) || $value === '' || str_contains($value, "\0") || str_contains($value, '/')) {
                return null;
            }
        }

        return 'chat-message-inputs/'.$locator['project_id'].'/'.$locator['workspace_id'].'/'.$locator['chat_id'].'/'.$locator['input_id'].'/'.$locator['attachment_id'];
    }

    private function preparePdf(array $locator, string $stagedPath): ConvertedDocument
    {
        $inner = $this->pdf->prepare($stagedPath);
        try {
            $pages = $inner->metadata['pages'] ?? null;
            if (! is_int($pages) || $pages < 1) {
                throw new ConversionException('pdf_preparation_incomplete');
            }
            $preparedSha = $inner->checksum();
            $preparedBytes = $inner->bytes();
            if ($preparedBytes < 1) {
                throw new ConversionException('pdf_preparation_incomplete');
            }
            $metadata = [
                ...$inner->metadata,
                'attempt_id' => $locator['attempt_id'],
                'input_id' => $locator['input_id'],
                'attachment_id' => $locator['attachment_id'],
                'revision' => $locator['revision'],
                'turn_id' => $locator['turn_id'],
                'source_format' => 'pdf',
                'source_mime_type' => $locator['source_mime_type'] ?? 'application/pdf',
                'provider_format' => 'pdf',
                'provider_mime_type' => 'application/pdf',
                'format' => 'pdf',
                'mime_type' => 'application/pdf',
                'source_sha256' => $locator['original_sha256'],
                'source_bytes' => $locator['original_bytes'],
                'original_sha256' => $locator['original_sha256'],
                'original_bytes' => $locator['original_bytes'],
                'prepared_sha256' => $preparedSha,
                'prepared_bytes' => $preparedBytes,
                'pages' => $pages,
                'expected_pages' => $pages,
                'prepared_kind' => 'direct',
            ];

            return new ConvertedDocument($inner->path, $metadata);
        } catch (\Throwable $error) {
            $inner->remove();
            throw $error;
        }
    }

    private function prepareDocx(array $locator, string $stagedPath): ConvertedDocument
    {
        $inspection = $this->inspector->inspect($stagedPath, 'source.docx');
        if (($inspection['format'] ?? null) !== 'docx' || ($inspection['byte_size'] ?? null) !== $locator['original_bytes']) {
            throw new ConversionException('source_mime_mismatch');
        }
        $mime = $inspection['mime_type'] ?? null;
        if (! is_string($mime) || $mime !== 'application/vnd.openxmlformats-officedocument.wordprocessingml.document') {
            throw new ConversionException('source_mime_mismatch');
        }
        $rendered = null;
        try {
            $rendered = $this->docxRenderer->render($stagedPath);
            if (! is_file($rendered->path)) {
                throw new ConversionException('pdf_preparation_incomplete');
            }
            $stagedSha = hash_file('sha256', $stagedPath);
            if ($stagedSha === false || ! hash_equals((string) $locator['original_sha256'], $stagedSha)) {
                throw new ConversionException('original_checksum_mismatch');
            }
            $preparedBytes = filesize($rendered->path);
            if ($preparedBytes === false || $preparedBytes < 1 || $preparedBytes > (int) config('chat_attachments.max_protected_bytes') || $preparedBytes > (int) config('wiki_conversion.mistral.max_document_bytes', 50000000)) {
                throw new ConversionException('pdf_preparation_incomplete');
            }
            if ($this->pdf->prefixBytes($rendered->path) !== 0 || (new finfo(FILEINFO_MIME_TYPE))->file($rendered->path) !== 'application/pdf' || ! $this->hasCompletePdfTrailer($rendered->path, $preparedBytes)) {
                throw new ConversionException('invalid_or_encrypted_pdf');
            }
            $pdfInspection = $this->docxPdfInspector->inspect($rendered->path);
            $pages = $pdfInspection['pages'] ?? null;
            if (($pdfInspection['encrypted'] ?? false) === true || ! is_int($pages) || $pages < 1 || $pages > (int) config('chat_attachments.max_protected_pages')) {
                throw new ConversionException('invalid_or_encrypted_pdf');
            }
            $this->docxPdfInspector->assertHasTextOrImage($rendered->path);
            $preparedSha = hash_file('sha256', $rendered->path);
            if ($preparedSha === false) {
                throw new ConversionException('pdf_preparation_incomplete');
            }
            if (hash_equals((string) $locator['original_sha256'], $preparedSha)) {
                throw new ConversionException('original_checksum_mismatch');
            }
            $metadata = [
                'attempt_id' => $locator['attempt_id'],
                'input_id' => $locator['input_id'],
                'attachment_id' => $locator['attachment_id'],
                'revision' => $locator['revision'],
                'turn_id' => $locator['turn_id'],
                'source_format' => 'docx',
                'source_mime_type' => $mime,
                'provider_format' => 'pdf',
                'provider_mime_type' => 'application/pdf',
                'format' => 'pdf',
                'mime_type' => 'application/pdf',
                'source_sha256' => $locator['original_sha256'],
                'source_bytes' => $locator['original_bytes'],
                'original_sha256' => $locator['original_sha256'],
                'original_bytes' => $locator['original_bytes'],
                'prepared_sha256' => $preparedSha,
                'prepared_bytes' => $preparedBytes,
                'pages' => $pages,
                'expected_pages' => $pages,
                'prepared_kind' => 'docx_pdf',
            ];

            return new ConvertedDocument($rendered->path, $metadata);
        } catch (\Throwable $error) {
            $rendered?->remove();
            if ($error instanceof ConversionException) {
                throw $error;
            }
            throw new ConversionException('invalid_or_encrypted_pdf');
        }
    }

    private function hasCompletePdfTrailer(string $path, int $bytes): bool
    {
        $handle = fopen($path, 'rb');
        if ($handle === false) {
            return false;
        }
        try {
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

    private function prepareSpreadsheet(array $locator, string $stagedPath, string $kind): ConvertedDocument
    {
        $inner = $this->spreadsheet->prepare($stagedPath, $kind, $locator['original_sha256'], $locator['original_bytes']);
        try {
            $pages = $inner->metadata['pages'] ?? null;
            if (! is_int($pages) || $pages < 1) {
                throw new ConversionException('pdf_preparation_incomplete');
            }
            $preparedSha = $inner->checksum();
            $preparedBytes = $inner->bytes();
            if ($preparedBytes < 1) {
                throw new ConversionException('pdf_preparation_incomplete');
            }
            $metadata = [
                'attempt_id' => $locator['attempt_id'],
                'input_id' => $locator['input_id'],
                'attachment_id' => $locator['attachment_id'],
                'revision' => $locator['revision'],
                'turn_id' => $locator['turn_id'],
                'source_format' => $kind,
                'source_mime_type' => $locator['source_mime_type'],
                'provider_format' => 'pdf',
                'provider_mime_type' => 'application/pdf',
                'format' => 'pdf',
                'mime_type' => 'application/pdf',
                'source_sha256' => $locator['original_sha256'],
                'source_bytes' => $locator['original_bytes'],
                'original_sha256' => $locator['original_sha256'],
                'original_bytes' => $locator['original_bytes'],
                'prepared_sha256' => $preparedSha,
                'prepared_bytes' => $preparedBytes,
                'pages' => $pages,
                'expected_pages' => $pages,
                'prepared_kind' => 'spreadsheet_pdf',
            ];

            return new ConvertedDocument($inner->path, $metadata);
        } catch (\Throwable $error) {
            $inner->remove();
            throw $error;
        }
    }
}
