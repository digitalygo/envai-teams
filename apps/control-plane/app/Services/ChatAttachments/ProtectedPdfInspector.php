<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\WikiException;
use finfo;

final class ProtectedPdfInspector
{
    private const PROCESS_TIMEOUT_SECONDS = 30;

    private const MAX_INFO_OUTPUT_BYTES = 65536;

    private const MAX_IMAGES_OUTPUT_BYTES = 1048576;

    private const MAX_STDERR_BYTES = 8192;

    public function inspect(string $path): array
    {
        $this->assertPdf($path);
        $info = $this->runBounded([(string) config('wiki_conversion.pdfinfo', 'pdfinfo'), '-upw', '', '--', $path], self::MAX_INFO_OUTPUT_BYTES);
        if (preg_match('/^Encrypted:\s+yes/m', $info) === 1) {
            throw $this->invalid();
        }
        if (preg_match('/^Pages:\s+([1-9][0-9]*)\s*$/m', $info, $matches) !== 1) {
            throw $this->invalid();
        }
        $pages = (int) $matches[1];
        if ($pages < 1 || $pages > (int) config('chat_attachments.max_protected_pages')) {
            throw $this->invalid();
        }
        $this->assertExtractableText($path, $pages);
        $this->assertNoRasterImages($path);

        return ['pages' => $pages];
    }

    private function assertPdf(string $path): void
    {
        $bytes = filesize($path);
        if ($bytes === false || $bytes > (int) config('chat_attachments.max_protected_bytes')) {
            throw $this->invalid();
        }
        $mime = (new finfo(FILEINFO_MIME_TYPE))->file($path);
        if ($mime !== 'application/pdf') {
            throw $this->invalid();
        }
    }

    private function assertExtractableText(string $path, int $pages): void
    {
        $text = $this->runBounded([(string) config('wiki_conversion.pdftotext', 'pdftotext'), '--', $path, '-'], (int) config('chat_attachments.max_protected_extracted_bytes'));
        $segments = explode("\f", $text);
        if (count($segments) < $pages) {
            throw $this->invalid();
        }
        for ($page = 0; $page < $pages; $page++) {
            $stripped = preg_replace('/\s+/u', '', $segments[$page]);
            if (! is_string($stripped) || $stripped === '') {
                throw $this->invalid();
            }
        }
        $remainder = implode('', array_slice($segments, $pages));
        $remainderStripped = preg_replace('/\s+/u', '', $remainder);
        if (! is_string($remainderStripped) || $remainderStripped !== '') {
            throw $this->invalid();
        }
    }

    private function assertNoRasterImages(string $path): void
    {
        $output = $this->runBounded([(string) config('wiki_conversion.pdfimages', 'pdfimages'), '-list', '--', $path], self::MAX_IMAGES_OUTPUT_BYTES);
        foreach (preg_split('/\r?\n/', $output) as $line) {
            $line = trim((string) $line);
            if ($line === '' || str_starts_with($line, 'page') || preg_match('/^-+$/', $line) === 1) {
                continue;
            }
            throw $this->invalid();
        }
    }

    private function runBounded(array $command, int $maxStdoutBytes): string
    {
        $descriptors = [0 => ['pipe', 'r'], 1 => ['pipe', 'w'], 2 => ['pipe', 'w']];
        $process = proc_open($command, $descriptors, $pipes, null, ['LC_ALL' => 'C']);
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
                if (microtime(true) - $started > self::PROCESS_TIMEOUT_SECONDS) {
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
                        if (strlen($stdout) + strlen($chunk) > $maxStdoutBytes) {
                            throw $this->invalid();
                        }
                        $stdout .= $chunk;
                    } else {
                        if (strlen($stderr) + strlen($chunk) > self::MAX_STDERR_BYTES) {
                            throw $this->invalid();
                        }
                        $stderr .= $chunk;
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
                                if (strlen($stdout) + strlen($chunk) > $maxStdoutBytes) {
                                    throw $this->invalid();
                                }
                                $stdout .= $chunk;
                            } else {
                                if (strlen($stderr) + strlen($chunk) > self::MAX_STDERR_BYTES) {
                                    throw $this->invalid();
                                }
                                $stderr .= $chunk;
                            }
                        }
                    }
                    break;
                }
            }
        } catch (\Throwable $error) {
            proc_terminate($process);
            if ($error instanceof WikiException) {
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
        if ($exitCode !== 0 || $stderr !== '') {
            throw $this->invalid();
        }

        return $stdout;
    }

    private function invalid(): WikiException
    {
        return new WikiException('protected_text_pdf_invalid', 422);
    }
}
