<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class CsvConverter
{
    public function __construct(private NativeTextConverter $text, private CsvRows $rows) {}

    public function convert(string $path, ?string $encoding = null, ?string $delimiter = null, ?\Closure $heartbeat = null): ConvertedDocument
    {
        $normalized = $this->text->convert($path, $encoding, $heartbeat);
        $outputPath = TemporaryDocument::create();
        $output = fopen($outputPath, 'wb');
        try {
            $detected = $delimiter === null;
            $delimiter ??= $this->detect($normalized->path);
            if (! in_array($delimiter, [',', ';', "\t", '|'], true)) {
                throw new ConversionException('unsupported_csv_delimiter');
            }
            TemporaryDocument::write($output, "# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\n");
            $count = 0;
            $widths = [];
            foreach ($this->rows->read($normalized->path, $delimiter) as $row) {
                $count++;
                if ($heartbeat !== null && $count % 100 === 0) {
                    $heartbeat();
                }
                $widths[count($row)] = true;
                TemporaryDocument::write($output, 'Row '.$count.': '.json_encode($row, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR)."\n");
            }
        } catch (\Throwable $exception) {
            unlink($outputPath);
            throw $exception;
        } finally {
            fclose($output);
            $normalized->remove();
        }

        return new ConvertedDocument($outputPath, [...$normalized->metadata, 'converter' => 'native_csv', 'delimiter' => $delimiter, 'delimiter_source' => $detected ? 'detected' : 'declared', 'row_count' => $count, 'column_counts' => array_keys($widths), 'ragged_rows' => count($widths) > 1, 'formula_execution' => false]);
    }

    private function detect(string $path): string
    {
        $scores = [];
        foreach ([',', ';', "\t", '|'] as $candidate) {
            $score = 0;
            $count = 0;
            try {
                foreach ($this->rows->read($path, $candidate) as $row) {
                    $score += max(0, count($row) - 1);
                    if (++$count === 32) {
                        break;
                    }
                }
                $scores[$candidate] = $score;
            } catch (ConversionException) {
                $scores[$candidate] = -1;
            }
        }
        $maximum = max($scores);
        $winners = array_keys($scores, $maximum, true);
        if ($maximum <= 0 || count($winners) !== 1) {
            throw new ConversionException('ambiguous_csv_delimiter', true);
        }

        return $winners[0];
    }
}
