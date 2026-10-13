<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use Symfony\Component\Process\Process;

final class PdfPageInspector
{
    public function pages(string $path): int
    {
        $process = new Process([(string) config('wiki_conversion.pdfinfo', 'pdfinfo'), $path], null, ['LC_ALL' => 'C']);
        $process->setTimeout(60);
        $process->run();
        $output = $process->getOutput();
        if (! $process->isSuccessful() || preg_match('/^Encrypted:\s+yes/m', $output) === 1) {
            throw new ConversionException('invalid_or_encrypted_pdf');
        }
        if (preg_match('/^Pages:\s+([1-9][0-9]*)\s*$/m', $output, $matches) !== 1) {
            throw new ConversionException('pdf_page_count_unavailable', true);
        }

        return (int) $matches[1];
    }
}
