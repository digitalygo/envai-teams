<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\PdfPageInspector;
use App\Services\Wiki\Conversion\TemporaryDocument;
use App\Services\Wiki\WikiException;

final class SpreadsheetPdfRenderer
{
    private const JSON_DEPTH = 64;

    private const PHYSICAL_CHARS = 120;

    private const CONTINUATION_MARKER = '»';

    private const PROCESS_TIMEOUT_SECONDS = 30;

    private const MAX_STDERR_BYTES = 8192;

    public function projection(string $canonicalPath, string $kind, array $metadata = []): array
    {
        if (! in_array($kind, ['csv', 'xlsx'], true)) {
            throw $this->invalid();
        }
        $canonical = $this->readCanonical($canonicalPath);
        if ($kind === 'csv') {
            $lines = $this->csvLines($canonical, $metadata);
        } else {
            $lines = $this->xlsxLines($canonical, $metadata);
        }
        foreach ($lines as $line) {
            $this->assertLine($line);
        }
        if (count($lines) > $this->limit('max_lines', 10000)) {
            throw $this->invalid();
        }
        $physicalLines = $this->physicalLines($lines);
        $pageCount = intdiv(count($physicalLines) + $this->linesPerPage() - 1, $this->linesPerPage());
        if ($pageCount < 1 || $pageCount > $this->limit('max_pages', 200)) {
            throw $this->invalid();
        }

        return ['lines' => $lines, 'physical_lines' => $physicalLines, 'page_count' => $pageCount, 'line_count' => count($lines), 'physical_line_count' => count($physicalLines), 'kind' => $kind];
    }

    public function render(string $canonicalPath, string $kind, array $metadata = []): string
    {
        $projection = $this->projection($canonicalPath, $kind, $metadata);
        $inputPath = null;
        $outputPath = null;
        try {
            $inputPath = TemporaryDocument::create();
            $outputPath = TemporaryDocument::create();
            $this->writeLines($inputPath, $projection['physical_lines']);
            $this->runRenderer($inputPath, $outputPath);
            $this->assertRendered($outputPath, $projection['physical_lines'], $projection['page_count']);
        } catch (\Throwable $exception) {
            if ($outputPath !== null && is_file($outputPath)) {
                unlink($outputPath);
            }
            if ($exception instanceof WikiException) {
                throw $exception;
            }
            throw $this->invalid();
        } finally {
            if ($inputPath !== null && is_file($inputPath)) {
                unlink($inputPath);
            }
        }
        if ($outputPath === null || ! is_file($outputPath)) {
            throw $this->invalid();
        }

        return $outputPath;
    }

    private function physicalLines(array $lines): array
    {
        $physical = [];
        foreach ($lines as $line) {
            $characters = preg_split('//u', $line, -1, PREG_SPLIT_NO_EMPTY);
            if ($characters === false) {
                throw $this->invalid();
            }
            $total = count($characters);
            if ($total <= self::PHYSICAL_CHARS) {
                $physical[] = $line;
                if (count($physical) > $this->limit('max_lines', 10000)) {
                    throw $this->invalid();
                }

                continue;
            }
            $offset = 0;
            while ($offset < $total) {
                $remaining = $total - $offset;
                if ($remaining <= self::PHYSICAL_CHARS) {
                    $physical[] = implode('', array_slice($characters, $offset));
                    break;
                }
                $physical[] = implode('', array_slice($characters, $offset, self::PHYSICAL_CHARS - 1)).self::CONTINUATION_MARKER;
                $offset += self::PHYSICAL_CHARS - 1;
                if (count($physical) > $this->limit('max_lines', 10000)) {
                    throw $this->invalid();
                }
            }
            if (count($physical) > $this->limit('max_lines', 10000)) {
                throw $this->invalid();
            }
        }
        foreach ($physical as $line) {
            if (strlen($line) > $this->limit('max_line_bytes', 8192) || preg_match('//u', $line) !== 1 || str_contains($line, "\0") || str_contains($line, "\n") || str_contains($line, "\r") || str_contains($line, "\f")) {
                throw $this->invalid();
            }
        }

        return $physical;
    }

    private function csvLines(array $canonical, array $metadata): array
    {
        $delimiter = $metadata['delimiter'] ?? null;
        $delimiterSource = $metadata['delimiter_source'] ?? null;
        $rowCount = $metadata['row_count'] ?? null;
        $columnCounts = $metadata['column_counts'] ?? null;
        $ragged = $metadata['ragged_rows'] ?? null;
        $formulaExecution = $metadata['formula_execution'] ?? null;
        if (! in_array($delimiter, [',', ';', "\t", '|'], true)) {
            throw $this->invalid();
        }
        if (! in_array($delimiterSource, ['detected', 'declared'], true)) {
            throw $this->invalid();
        }
        if (! is_int($rowCount) || $rowCount < 0) {
            throw $this->invalid();
        }
        if (! is_array($columnCounts)) {
            throw $this->invalid();
        }
        foreach ($columnCounts as $count) {
            if (! is_int($count) || $count < 1) {
                throw $this->invalid();
            }
        }
        if (! is_bool($ragged) || $formulaExecution !== false) {
            throw $this->invalid();
        }
        if (count($canonical) < 4 || $canonical[0] !== '# CSV' || $canonical[1] !== '' || $canonical[2] !== 'Rows contain JSON-encoded strings. Row 1 is preserved without assuming a header.' || $canonical[3] !== '') {
            throw $this->invalid();
        }
        $rows = array_slice($canonical, 4);
        if (count($rows) !== $rowCount) {
            throw $this->invalid();
        }
        $widths = [];
        foreach ($rows as $index => $raw) {
            if (preg_match('/^Row (\d+): (.+)$/D', $raw, $matches) !== 1 || (int) $matches[1] !== $index + 1) {
                throw $this->invalid();
            }
            try {
                $decoded = json_decode($matches[2], true, self::JSON_DEPTH, JSON_THROW_ON_ERROR);
            } catch (\Throwable) {
                throw $this->invalid();
            }
            if (! is_array($decoded) || $decoded === [] || count($decoded) > 10000) {
                throw $this->invalid();
            }
            foreach ($decoded as $cell) {
                if (! is_string($cell) || preg_match('//u', $cell) !== 1 || str_contains($cell, "\0")) {
                    throw $this->invalid();
                }
            }
            $widths[count($decoded)] = true;
        }
        $expectedWidths = array_keys($widths);
        $givenWidths = $columnCounts;
        sort($expectedWidths);
        sort($givenWidths);
        if ($expectedWidths !== $givenWidths || $ragged !== (count($expectedWidths) > 1)) {
            throw $this->invalid();
        }
        $header = json_encode(['kind' => 'csv', 'delimiter' => $delimiter, 'delimiter_source' => $delimiterSource, 'row_count' => $rowCount, 'column_counts' => $columnCounts, 'ragged_rows' => $ragged, 'formula_execution' => false], JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR);

        return [$header, ...$rows];
    }

    private function xlsxLines(array $canonical, array $metadata): array
    {
        $sheetCount = $metadata['sheet_count'] ?? null;
        $cellCount = $metadata['cell_count'] ?? null;
        $formulaExecution = $metadata['formula_execution'] ?? null;
        if (! is_int($sheetCount) || $sheetCount < 0 || ! is_int($cellCount) || $cellCount < 0 || $formulaExecution !== false) {
            throw $this->invalid();
        }
        if (count($canonical) < 4 || $canonical[0] !== '# XLSX workbook' || $canonical[1] !== '' || $canonical[2] !== 'Values are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.' || $canonical[3] !== '') {
            throw $this->invalid();
        }
        $lines = array_slice($canonical, 4);
        $projection = [];
        $parsedSheets = 0;
        $parsedCells = 0;
        $currentSheet = -1;
        $seen = [];
        foreach ($lines as $raw) {
            if ($raw === '') {
                continue;
            }
            if (str_starts_with($raw, '## Sheet ')) {
                $payload = substr($raw, 9);
                try {
                    $decoded = json_decode($payload, true, self::JSON_DEPTH, JSON_THROW_ON_ERROR);
                } catch (\Throwable) {
                    throw $this->invalid();
                }
                if (! is_array($decoded) || array_keys($decoded) !== ['name', 'state']) {
                    throw $this->invalid();
                }
                if (! is_string($decoded['name']) || preg_match('//u', $decoded['name']) !== 1 || str_contains($decoded['name'], "\0") || ! in_array($decoded['state'], ['visible', 'hidden', 'veryHidden'], true)) {
                    throw $this->invalid();
                }
                $currentSheet++;
                $parsedSheets++;
                $seen[$currentSheet] = [];
                $projection[] = $raw;

                continue;
            }
            if (! str_starts_with($raw, '{') || $currentSheet < 0) {
                throw $this->invalid();
            }
            try {
                $cell = json_decode($raw, true, self::JSON_DEPTH, JSON_THROW_ON_ERROR);
            } catch (\Throwable) {
                throw $this->invalid();
            }
            if (! is_array($cell)) {
                throw $this->invalid();
            }
            $this->assertCell($cell);
            $coordinate = $cell['coordinate'];
            if (isset($seen[$currentSheet][$coordinate])) {
                throw $this->invalid();
            }
            $seen[$currentSheet][$coordinate] = true;
            $parsedCells++;
            $projection[] = $raw;
        }
        if ($parsedSheets !== $sheetCount || $parsedCells !== $cellCount) {
            throw $this->invalid();
        }
        $header = json_encode(['kind' => 'xlsx', 'sheet_count' => $sheetCount, 'cell_count' => $cellCount, 'formula_execution' => false], JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR);

        return [$header, ...$projection];
    }

    private function assertCell(array $cell): void
    {
        if (! is_string($cell['coordinate'] ?? null) || preg_match('/^[A-Z]{1,3}[1-9][0-9]{0,6}$/D', (string) $cell['coordinate']) !== 1) {
            throw $this->invalid();
        }
        $type = $cell['type'] ?? null;
        if (! is_string($type) || $type === '' || strlen($type) > 32 || preg_match('/^[A-Za-z0-9_]+$/D', $type) !== 1) {
            throw $this->invalid();
        }
        $style = $cell['style_index'] ?? null;
        if ($style !== null && (! is_string($style) || preg_match('/^\d+$/D', $style) !== 1)) {
            throw $this->invalid();
        }
        if (array_key_exists('value', $cell)) {
            if (count($cell) !== 4 || array_keys($cell) !== ['coordinate', 'type', 'style_index', 'value']) {
                throw $this->invalid();
            }
            $this->assertOptionalString($cell['value']);

            return;
        }
        if (count($cell) !== 7 || array_keys($cell) !== ['coordinate', 'type', 'style_index', 'formula', 'formula_attributes', 'cached_present', 'cached_value']) {
            throw $this->invalid();
        }
        $formula = $cell['formula'];
        if (! is_string($formula) || strlen($formula) > 8192 || preg_match('//u', $formula) !== 1 || str_contains($formula, "\0")) {
            throw $this->invalid();
        }
        $attributes = $cell['formula_attributes'];
        if (! is_array($attributes)) {
            throw $this->invalid();
        }
        foreach ($attributes as $key => $value) {
            if (! is_string($key) || ! is_string($value) || strlen($key) > 64 || strlen($value) > 256 || str_contains($key, "\0") || str_contains($value, "\0")) {
                throw $this->invalid();
            }
        }
        if (! is_bool($cell['cached_present'])) {
            throw $this->invalid();
        }
        $this->assertOptionalString($cell['cached_value']);
    }

    private function assertOptionalString(mixed $value): void
    {
        if ($value === null) {
            return;
        }
        if (! is_string($value) || strlen($value) > 1048576 || preg_match('//u', $value) !== 1 || str_contains($value, "\0")) {
            throw $this->invalid();
        }
    }

    private function readCanonical(string $path): array
    {
        if (! is_file($path)) {
            throw $this->invalid();
        }
        $bytes = filesize($path);
        if ($bytes === false || $bytes < 1 || $bytes > $this->limit('max_intermediate_bytes', 16777216)) {
            throw $this->invalid();
        }
        $maxLineBytes = $this->limit('max_line_bytes', 8192);
        if ($maxLineBytes < 1) {
            throw $this->invalid();
        }
        $handle = fopen($path, 'rb');
        if ($handle === false) {
            throw $this->invalid();
        }
        $lines = [];
        $readBytes = 0;
        try {
            while (($raw = fgets($handle, $maxLineBytes + 2)) !== false) {
                $readBytes += strlen($raw);
                if ($readBytes > $this->limit('max_intermediate_bytes', 16777216)) {
                    throw $this->invalid();
                }
                if (! str_ends_with($raw, "\n")) {
                    throw $this->invalid();
                }
                $line = substr($raw, 0, -1);
                if (strlen($line) > $maxLineBytes) {
                    throw $this->invalid();
                }
                if ($line !== '' && (preg_match('//u', $line) !== 1 || str_contains($line, "\0") || str_contains($line, "\r"))) {
                    throw $this->invalid();
                }
                $lines[] = $line;
                if (count($lines) > $this->limit('max_lines', 10000) + 10000) {
                    throw $this->invalid();
                }
            }
        } finally {
            fclose($handle);
        }
        if (count($lines) > $this->limit('max_lines', 10000) + 10000) {
            throw $this->invalid();
        }

        return $lines;
    }

    private function assertLine(string $line): void
    {
        if ($line === '' || strlen($line) > $this->limit('max_line_bytes', 8192) || preg_match('//u', $line) !== 1 || str_contains($line, "\0") || str_contains($line, "\n") || str_contains($line, "\r") || str_contains($line, "\f") || trim($line) !== $line) {
            throw $this->invalid();
        }
    }

    private function writeLines(string $path, array $lines): void
    {
        $handle = fopen($path, 'wb');
        if ($handle === false) {
            throw $this->invalid();
        }
        try {
            foreach ($lines as $line) {
                TemporaryDocument::write($handle, $line."\n");
            }
        } finally {
            fclose($handle);
        }
    }

    private function runRenderer(string $inputPath, string $outputPath): void
    {
        $python = (string) config('chat_attachments.spreadsheet_pdf_python', '/usr/bin/python3');
        $script = __DIR__.'/spreadsheet_pdf_renderer.py';
        if ($python === '' || ! is_file($python) || ! is_executable($python) || ! is_file($script)) {
            throw $this->invalid();
        }
        $stdout = $this->runBounded([$python, '-I', $script, $inputPath, $outputPath], 8192);
        if ($stdout !== '') {
            throw $this->invalid();
        }
    }

    private function runBounded(array $command, int $maxStdoutBytes): string
    {
        $descriptors = [0 => ['pipe', 'r'], 1 => ['pipe', 'w'], 2 => ['pipe', 'w']];
        $process = proc_open($command, $descriptors, $pipes, null, ['LC_ALL' => 'C', 'PYTHONIOENCODING' => 'UTF-8']);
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
                        $stdout = $this->appendBounded($stdout, $chunk, $maxStdoutBytes);
                    } else {
                        $stderr = $this->appendBounded($stderr, $chunk, self::MAX_STDERR_BYTES);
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
                                $stderr = $this->appendBounded($stderr, $chunk, self::MAX_STDERR_BYTES);
                            }
                        }
                    }
                    break;
                }
            }
        } catch (\Throwable $error) {
            $this->stopProcess($process);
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

    private function assertRendered(string $path, array $physicalLines, int $expectedPages): void
    {
        if (! is_file($path)) {
            throw $this->invalid();
        }
        $bytes = filesize($path);
        if ($bytes === false || $bytes < 1 || $bytes > $this->limit('max_output_bytes', 16777216)) {
            throw $this->invalid();
        }
        if (! chmod($path, 0600)) {
            throw $this->invalid();
        }
        $pages = $this->pdfPages($path);
        if ($pages !== $expectedPages || $pages > $this->limit('max_pages', 200)) {
            throw $this->invalid();
        }
        if ($this->extractedLines($path, $physicalLines) !== $physicalLines) {
            throw $this->invalid();
        }
    }

    private function pdfPages(string $path): int
    {
        try {
            $inspection = app(PdfPageInspector::class)->inspect($path);
        } catch (ConversionException) {
            throw $this->invalid();
        }
        if (($inspection['encrypted'] ?? false) === true) {
            throw $this->invalid();
        }
        $pages = $inspection['pages'] ?? null;
        if (! is_int($pages) || $pages < 1) {
            throw $this->invalid();
        }

        return $pages;
    }

    private function extractedLines(string $path, array $physicalLines): array
    {
        $pdftotext = (string) config('wiki_conversion.pdftotext', 'pdftotext');
        if ($pdftotext === '') {
            throw $this->invalid();
        }
        $text = $this->runBounded([$pdftotext, '-layout', '-nopgbrk', '--', $path, '-'], $this->limit('max_output_bytes', 16777216));
        $text = str_replace("\r\n", "\n", $text);
        $parts = explode("\n", $text);
        if (end($parts) === '') {
            array_pop($parts);
        }
        if (count($parts) > count($physicalLines)) {
            throw $this->invalid();
        }
        $lines = [];
        foreach ($parts as $part) {
            if (strlen($part) > $this->limit('max_line_bytes', 8192)) {
                throw $this->invalid();
            }
            $lines[] = rtrim($part, " \t");
        }

        return $lines;
    }

    private function limit(string $name, int $fallback): int
    {
        return (int) config('chat_attachments.spreadsheet_pdf_'.$name, $fallback);
    }

    private function linesPerPage(): int
    {
        return 50;
    }

    private function invalid(): WikiException
    {
        return new WikiException('spreadsheet_pdf_invalid', 422);
    }
}
