<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use Symfony\Component\Process\Process;

final class PdfDocumentPreparer
{
    public function prefixBytes(string $path): int
    {
        $prefix = file_get_contents($path, false, null, 0, 1033);
        if (! is_string($prefix) || preg_match('/\A(?:\xEF\xBB\xBF)?[\x09\x0A\x0C\x0D\x20]{0,1024}(?=%PDF-[12]\.[0-9])/', $prefix, $match) !== 1 || strlen($match[0]) > 1024) {
            throw new ConversionException('source_mime_mismatch');
        }

        return strlen($match[0]);
    }

    public function prepare(string $path): ConvertedDocument
    {
        $prefix = $this->prefixBytes($path);
        $inspection = app(PdfPageInspector::class)->inspect($path);
        $output = TemporaryDocument::create();
        try {
            if ($prefix > 0 || $inspection['encrypted']) {
                $process = new Process([(string) config('wiki_conversion.qpdf', 'qpdf'), '--password=', '--decrypt', '--deterministic-id', $path, $output]);
                $process->setTimeout(60);
                $process->run();
                if (! in_array($process->getExitCode(), [0, 3], true)) {
                    throw new ConversionException('pdf_preparation_failed');
                }
            } elseif (! copy($path, $output)) {
                throw new ConversionException('temporary_storage_unavailable', true);
            }
            $prepared = app(PdfPageInspector::class)->inspect($output);
            if ($prepared['encrypted'] || $prepared['pages'] !== $inspection['pages'] || $this->prefixBytes($output) !== 0) {
                throw new ConversionException('pdf_preparation_incomplete');
            }

            return new ConvertedDocument($output, ['pages' => $prepared['pages'], 'prepared' => $prefix > 0 || $inspection['encrypted'], 'prefix_removed_bytes' => $prefix, 'empty_password_removed' => $inspection['encrypted']]);
        } catch (\Throwable $error) {
            unlink($output);
            throw $error;
        }
    }
}
