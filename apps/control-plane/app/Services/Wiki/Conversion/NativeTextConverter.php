<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class NativeTextConverter
{
    public function convert(string $inputPath, ?string $declaredEncoding = null, ?\Closure $heartbeat = null): ConvertedDocument
    {
        $input = fopen($inputPath, 'rb');
        if ($input === false) {
            throw new ConversionException('source_unreadable', true);
        }
        $outputPath = TemporaryDocument::create();
        $output = fopen($outputPath, 'wb');
        $prefix = fread($input, 4);
        [$encoding, $bomBytes] = match (true) {
            str_starts_with($prefix, "\x00\x00\xFE\xFF") => ['UTF-32BE', 4],
            str_starts_with($prefix, "\xFF\xFE\x00\x00") => ['UTF-32LE', 4],
            str_starts_with($prefix, "\xEF\xBB\xBF") => ['UTF-8', 3],
            str_starts_with($prefix, "\xFE\xFF") => ['UTF-16BE', 2],
            str_starts_with($prefix, "\xFF\xFE") => ['UTF-16LE', 2],
            default => [strtoupper($declaredEncoding ?? 'UTF-8'), 0],
        };
        try {
            if (! in_array($encoding, ['UTF-8', 'UTF-16LE', 'UTF-16BE', 'UTF-32LE', 'UTF-32BE', 'WINDOWS-1252', 'ISO-8859-1'], true)) {
                throw new ConversionException('unsupported_text_encoding');
            }
            if ($declaredEncoding !== null && strtoupper($declaredEncoding) !== $encoding) {
                throw new ConversionException('encoding_bom_conflict');
            }
            fseek($input, $bomBytes);
            $carry = '';
            while (! feof($input)) {
                if ($heartbeat !== null) {
                    $heartbeat();
                }
                $chunk = fread($input, 65536);
                if ($chunk === false) {
                    throw new ConversionException('source_read_failed', true);
                }
                $bytes = $carry.$chunk;
                $keep = match ($encoding) {
                    'UTF-16LE', 'UTF-16BE' => strlen($bytes) % 2,
                    'UTF-32LE', 'UTF-32BE' => strlen($bytes) % 4,
                    default => 0,
                };
                if (! feof($input) && str_starts_with($encoding, 'UTF-16') && strlen($bytes) - $keep >= 2) {
                    $last = substr($bytes, strlen($bytes) - $keep - 2, 2);
                    $unit = unpack($encoding === 'UTF-16LE' ? 'v' : 'n', $last)[1];
                    if ($unit >= 0xD800 && $unit <= 0xDBFF) {
                        $keep += 2;
                    }
                }
                if ($encoding === 'UTF-8' && ! feof($input)) {
                    for ($candidate = 0; $candidate <= min(3, strlen($bytes)); $candidate++) {
                        $head = $candidate === 0 ? $bytes : substr($bytes, 0, -$candidate);
                        if (preg_match('//u', $head) === 1) {
                            $keep = $candidate;
                            break;
                        }
                    }
                }
                $carry = $keep > 0 ? substr($bytes, -$keep) : '';
                $bytes = $keep > 0 ? substr($bytes, 0, -$keep) : $bytes;
                $text = $encoding === 'UTF-8' ? $bytes : @iconv($encoding, 'UTF-8', $bytes);
                if ($text === false || preg_match('//u', $text) !== 1 || str_contains($text, "\0")) {
                    throw new ConversionException('invalid_text_encoding');
                }
                TemporaryDocument::write($output, $text);
            }
            if ($carry !== '') {
                throw new ConversionException('invalid_text_encoding');
            }
        } catch (\Throwable $exception) {
            unlink($outputPath);
            throw $exception;
        } finally {
            fclose($input);
            fclose($output);
        }

        return new ConvertedDocument($outputPath, ['converter' => 'native_text', 'version' => '1', 'encoding' => $encoding, 'bom_removed_bytes' => $bomBytes, 'newline_policy' => 'preserved', 'complete' => true]);
    }
}
