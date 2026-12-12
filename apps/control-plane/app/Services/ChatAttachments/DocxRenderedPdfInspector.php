<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\Conversion\ConversionException;

final class DocxRenderedPdfInspector
{
    public function __construct(
        private readonly int $timeoutSeconds = 60,
        private readonly int $maxInfoOutputBytes = 65536,
        private readonly int $maxImagesOutputBytes = 1048576,
        private readonly int $maxStderrBytes = 8192,
    ) {}

    public function inspect(string $path): array
    {
        $result = $this->runBounded(
            [$this->binary('wiki_conversion.pdfinfo', 'pdfinfo'), '-upw', '', '--', $path],
            $this->maxInfoOutputBytes,
        );
        if ($result['exitCode'] !== 0) {
            if (preg_match('/incorrect password|password required/i', $result['stderr']) === 1) {
                throw new ConversionException('pdf_password_required');
            }
            throw $this->invalid();
        }
        if (preg_match('/^Pages:\s+([1-9][0-9]*)\s*$/m', $result['stdout'], $matches) !== 1) {
            throw new ConversionException('pdf_page_count_unavailable', true);
        }

        return ['pages' => (int) $matches[1], 'encrypted' => preg_match('/^Encrypted:\s+yes/m', $result['stdout']) === 1];
    }

    public function assertHasTextOrImage(string $path): void
    {
        $images = $this->runBounded(
            [$this->binary('wiki_conversion.pdfimages', 'pdfimages'), '-list', '--', $path],
            $this->maxImagesOutputBytes,
        );
        if ($images['exitCode'] === 0) {
            foreach (preg_split('/\r?\n/', $images['stdout']) as $line) {
                $line = trim((string) $line);
                if ($line === '' || str_starts_with($line, 'page') || preg_match('/^-+$/', $line) === 1) {
                    continue;
                }

                return;
            }
        }
        $maxTextBytes = (int) config('chat_attachments.max_protected_extracted_bytes', 16777216);
        if ($maxTextBytes < 1) {
            throw $this->invalid();
        }
        $text = $this->runBounded(
            [$this->binary('wiki_conversion.pdftotext', 'pdftotext'), '--', $path, '-'],
            $maxTextBytes,
        );
        if ($text['exitCode'] !== 0) {
            throw $this->invalid();
        }
        $stripped = preg_replace('/\s+/u', '', $text['stdout']);
        if (! is_string($stripped) || $stripped === '') {
            throw new ConversionException('pdf_preparation_incomplete');
        }
    }

    private function binary(string $configKey, string $fallback): string
    {
        $binary = (string) config($configKey, $fallback);
        if ($binary === '') {
            throw $this->invalid();
        }

        return $binary;
    }

    private function runBounded(array $command, int $maxStdoutBytes): array
    {
        if ($this->timeoutSeconds < 1 || $maxStdoutBytes < 1 || $this->maxStderrBytes < 1) {
            throw $this->invalid();
        }
        $descriptors = [0 => ['pipe', 'r'], 1 => ['pipe', 'w'], 2 => ['pipe', 'w']];
        $pipes = [];
        $process = @proc_open($command, $descriptors, $pipes, null, ['LC_ALL' => 'C']);
        if (! is_resource($process)) {
            throw $this->invalid();
        }
        fclose($pipes[0]);
        stream_set_blocking($pipes[1], false);
        stream_set_blocking($pipes[2], false);
        $stdout = '';
        $stderr = '';
        $started = microtime(true);
        $exitCode = null;
        try {
            while (true) {
                if (microtime(true) - $started > $this->timeoutSeconds) {
                    throw $this->invalid();
                }
                $read = [$pipes[1], $pipes[2]];
                $write = null;
                $except = null;
                $ready = stream_select($read, $write, $except, 0, 200000);
                if ($ready === false) {
                    throw $this->invalid();
                }
                foreach ($read as $stream) {
                    $chunk = fread($stream, 8192);
                    if ($chunk === false || $chunk === '') {
                        continue;
                    }
                    if ($stream === $pipes[1]) {
                        $stdout = $this->appendBounded($stdout, $chunk, $maxStdoutBytes);
                    } else {
                        $stderr = $this->appendBounded($stderr, $chunk, $this->maxStderrBytes);
                    }
                }
                $status = proc_get_status($process);
                if (! $status['running']) {
                    $exitCode = $status['exitcode'];
                    foreach ([$pipes[1], $pipes[2]] as $stream) {
                        while (! feof($stream)) {
                            $chunk = fread($stream, 8192);
                            if ($chunk === false || $chunk === '') {
                                break;
                            }
                            if ($stream === $pipes[1]) {
                                $stdout = $this->appendBounded($stdout, $chunk, $maxStdoutBytes);
                            } else {
                                $stderr = $this->appendBounded($stderr, $chunk, $this->maxStderrBytes);
                            }
                        }
                    }
                    break;
                }
            }
        } catch (\Throwable $error) {
            $this->stopProcess($process);
            if ($error instanceof ConversionException) {
                throw $error;
            }
            throw $this->invalid();
        } finally {
            foreach ([$pipes[1] ?? null, $pipes[2] ?? null] as $stream) {
                if (is_resource($stream)) {
                    fclose($stream);
                }
            }
            proc_close($process);
        }

        return ['stdout' => $stdout, 'stderr' => $stderr, 'exitCode' => $exitCode ?? 1];
    }

    private function appendBounded(string $buffer, string $chunk, int $maxBytes): string
    {
        if (strlen($chunk) > $maxBytes - strlen($buffer)) {
            throw $this->invalid();
        }

        return $buffer.$chunk;
    }

    private function stopProcess($process): void
    {
        if (! is_resource($process)) {
            return;
        }
        proc_terminate($process);
        $deadline = microtime(true) + 2;
        while (microtime(true) < $deadline) {
            $status = proc_get_status($process);
            if (! $status['running']) {
                return;
            }
            usleep(50000);
        }
        proc_terminate($process, 9);
        $deadline = microtime(true) + 2;
        while (microtime(true) < $deadline) {
            $status = proc_get_status($process);
            if (! $status['running']) {
                return;
            }
            usleep(50000);
        }
    }

    private function invalid(): ConversionException
    {
        return new ConversionException('invalid_or_encrypted_pdf');
    }
}
