<?php

declare(strict_types=1);

namespace App\Services\Pdf;

use App\Services\Pdf\Contracts\PdfConverter;
use App\Services\Pdf\Exceptions\PdfConversionException;
use Closure;
use FilesystemIterator;
use RecursiveDirectoryIterator;
use RecursiveIteratorIterator;
use Symfony\Component\Process\Exception\ProcessStartFailedException;
use Symfony\Component\Process\Exception\ProcessTimedOutException;
use Symfony\Component\Process\Process;
use Throwable;

final class PandocPdfConverter implements PdfConverter
{
    private const MAX_OUTPUT_BYTES = 10 * 1024 * 1024;

    /**
     * @param  Closure(list<string>): Process|null  $processFactory
     */
    public function __construct(
        private readonly ?Closure $processFactory = null,
    ) {}

    public function convert(string $content, string $filename): string
    {
        $directory = sys_get_temp_dir().'/envai-pdf-'.uniqid('', true);

        if (! @mkdir($directory, 0700, true) && ! is_dir($directory)) {
            throw PdfConversionException::executionFailure();
        }

        try {
            $this->writeInput($directory, $content);
            $exitCode = $this->process($this->command($directory))->run();

            if ($exitCode !== 0) {
                $this->throwForExitCode($exitCode);
            }

            return $this->readOutput($directory);
        } catch (ProcessTimedOutException $e) {
            throw PdfConversionException::timeout();
        } catch (ProcessStartFailedException $e) {
            throw PdfConversionException::missingBinary();
        } catch (PdfConversionException $e) {
            throw $e;
        } catch (Throwable $e) {
            throw PdfConversionException::executionFailure();
        } finally {
            $this->removeDirectory($directory);
        }
    }

    /**
     * @return list<string>
     */
    private function command(string $directory): array
    {
        return [
            $this->pandocBinary(),
            '--sandbox',
            '--from=commonmark_x-raw_html-raw_attribute-attributes-bracketed_spans-fenced_divs-yaml_metadata_block',
            '--to=pdf',
            '--pdf-engine='.$this->pdfEngine(),
            '--lua-filter='.$this->luaFilter(),
            '--output='.$directory.'/out.pdf',
            $directory.'/in.md',
        ];
    }

    private function process(array $command): Process
    {
        $process = $this->processFactory === null
            ? new Process($command)
            : ($this->processFactory)($command);

        $process->setTimeout($this->timeoutSeconds());

        return $process;
    }

    private function writeInput(string $directory, string $content): void
    {
        if (@file_put_contents($directory.'/in.md', $content) === false) {
            throw PdfConversionException::executionFailure();
        }
    }

    private function readOutput(string $directory): string
    {
        $path = $directory.'/out.pdf';

        if (! is_file($path)) {
            throw PdfConversionException::invalidOutput();
        }

        $pdf = @file_get_contents($path);

        if ($pdf === false) {
            throw PdfConversionException::invalidOutput();
        }

        if (! str_starts_with($pdf, '%PDF-')) {
            throw PdfConversionException::invalidOutput();
        }

        if (strlen($pdf) > $this->maxOutputBytes()) {
            throw PdfConversionException::oversizedOutput();
        }

        return $pdf;
    }

    private function throwForExitCode(int $exitCode): never
    {
        if ($exitCode === 127) {
            throw PdfConversionException::missingBinary();
        }

        throw PdfConversionException::executionFailure();
    }

    private function removeDirectory(string $directory): void
    {
        if (! is_dir($directory)) {
            return;
        }

        $iterator = new RecursiveIteratorIterator(
            new RecursiveDirectoryIterator($directory, FilesystemIterator::SKIP_DOTS),
            RecursiveIteratorIterator::CHILD_FIRST,
        );

        foreach ($iterator as $item) {
            if ($item->isDir()) {
                @rmdir($item->getPathname());
            } else {
                @unlink($item->getPathname());
            }
        }

        @rmdir($directory);
    }

    private function pandocBinary(): string
    {
        return (string) config('envai.fake_filesystem.pandoc_binary', '/usr/bin/pandoc');
    }

    private function pdfEngine(): string
    {
        return (string) config('envai.fake_filesystem.pdf_engine', '/usr/bin/weasyprint');
    }

    private function luaFilter(): string
    {
        return (string) base_path('resources/pandoc/reject-active-content.lua');
    }

    private function timeoutSeconds(): float
    {
        return (float) config('envai.fake_filesystem.limits.pdf_timeout_seconds', 20);
    }

    private function maxOutputBytes(): int
    {
        return (int) config('envai.fake_filesystem.limits.pdf_max_output_bytes', self::MAX_OUTPUT_BYTES);
    }
}
