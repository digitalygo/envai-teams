<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use Generator;

final class CsvRows
{
    public function read(string $path, string $delimiter, int $maxCellBytes = 1048576): Generator
    {
        $maxCellBytes = ConversionMemory::limit($maxCellBytes, 16);
        $maxRowBytes = ConversionMemory::limit((int) config('wiki_conversion.csv.max_row_bytes', 8388608), 16);
        $rowBytes = 0;
        $stream = fopen($path, 'rb');
        if ($stream === false) {
            throw new ConversionException('source_unreadable', true);
        }
        $row = [];
        $cell = '';
        $state = 'start';
        $skipLf = false;
        $touched = false;
        try {
            while (! feof($stream)) {
                $buffer = fread($stream, 65536);
                if ($buffer === false) {
                    throw new ConversionException('source_read_failed', true);
                }
                for ($i = 0; $i < strlen($buffer); $i++) {
                    $character = $buffer[$i];
                    if ($skipLf) {
                        $skipLf = false;
                        if ($character === "\n") {
                            continue;
                        }
                    }
                    $touched = true;
                    if (++$rowBytes > $maxRowBytes) {
                        throw new ConversionException('csv_row_resource_limit', true);
                    }
                    if ($state === 'quoted') {
                        if ($character === '"') {
                            $state = 'after_quote';
                        } else {
                            $cell .= $character;
                        }
                    } elseif ($state === 'after_quote' && $character === '"') {
                        $cell .= '"';
                        $state = 'quoted';
                    } elseif ($character === $delimiter) {
                        $row[] = $cell;
                        if (count($row) > (int) config('wiki_conversion.csv.max_columns', 100000)) {
                            throw new ConversionException('csv_column_resource_limit', true);
                        }
                        $cell = '';
                        $state = 'start';
                    } elseif ($character === "\n" || $character === "\r") {
                        $row[] = $cell;
                        yield $row;
                        $row = [];
                        $cell = '';
                        $state = 'start';
                        $touched = false;
                        $rowBytes = 0;
                        $skipLf = $character === "\r";
                    } elseif ($state === 'after_quote') {
                        throw new ConversionException('malformed_csv_after_quote');
                    } elseif ($character === '"') {
                        if ($state !== 'start') {
                            throw new ConversionException('malformed_csv_quote');
                        }
                        $state = 'quoted';
                    } else {
                        $cell .= $character;
                        $state = 'unquoted';
                    }
                    if (strlen($cell) > $maxCellBytes) {
                        throw new ConversionException('csv_cell_resource_limit', true);
                    }
                }
            }
            if ($state === 'quoted') {
                throw new ConversionException('malformed_csv_unclosed_quote');
            }
            if ($touched || $row !== []) {
                $row[] = $cell;
                yield $row;
            }
        } finally {
            fclose($stream);
        }
    }
}
