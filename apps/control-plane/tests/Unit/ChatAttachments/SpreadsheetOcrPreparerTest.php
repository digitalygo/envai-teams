<?php

declare(strict_types=1);

use App\Services\ChatAttachments\SpreadsheetOcrPreparer;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\PdfPageInspector;
use App\Services\Wiki\Conversion\TemporaryDocument;
use App\Services\Wiki\WikiException;
use Symfony\Component\Process\Process;

function preparerCsvFixture(string $content): string
{
    $path = TemporaryDocument::create();
    file_put_contents($path, $content);

    return $path;
}

function preparerXlsxFixture(): string
{
    $files = [
        '[Content_Types].xml' => '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>',
        'xl/workbook.xml' => '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="First café" sheetId="1" r:id="rId1"/><sheet name="Hidden €" sheetId="2" state="hidden" r:id="rId2"/></sheets></workbook>',
        'xl/_rels/workbook.xml.rels' => '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/></Relationships>',
        'xl/sharedStrings.xml' => '<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><r><t>café € 12</t></r></si></sst>',
        'xl/worksheets/sheet1.xml' => '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="D1" t="n" s="2"><v>12.5000</v></c><c r="G1"><f>SUM(D1,1)</f><v>13.5</v></c><c r="Z1"><f t="shared" si="1" ref="Z1:Z2">A1</f></c><c r="Z2"><f t="shared" si="1"/></c></row><row r="10"><c r="AA10" t="inlineStr"><is><t>café</t></is></c></row></sheetData></worksheet>',
        'xl/worksheets/sheet2.xml' => '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="5"><c r="A5" t="b"><v>1</v></c><c r="B5" t="e"><v>#DIV/0!</v></c><c r="C5" t="inlineStr"><is><t> inline text </t></is></c><c r="D5" t="d"><v>2026-10-13</v></c><c r="E5"/></row></sheetData></worksheet>',
    ];
    $path = TemporaryDocument::create();
    $zip = new ZipArchive;
    $zip->open($path, ZipArchive::OVERWRITE);
    foreach ($files as $name => $content) {
        $zip->addFromString($name, $content);
    }
    $zip->close();

    return $path;
}

function preparerRequireRendererTools(): void
{
    $python = (string) config('chat_attachments.spreadsheet_pdf_python', '/usr/bin/python3');
    $script = app_path('Services/ChatAttachments/spreadsheet_pdf_renderer.py');
    $font = '/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf';
    $pdftotext = (string) config('wiki_conversion.pdftotext', 'pdftotext');
    $pdfinfo = (string) config('wiki_conversion.pdfinfo', 'pdfinfo');
    $reportlab = false;
    if (is_file($python) && is_executable($python)) {
        $pythonProcess = new Process([$python, '-I', '-c', 'import reportlab']);
        $pythonProcess->run();
        $reportlab = $pythonProcess->isSuccessful();
    }
    expect(is_file($python) && is_executable($python))->toBeTrue('spreadsheet pdf python is required')
        ->and(is_file($script))->toBeTrue('spreadsheet pdf renderer script is required')
        ->and(is_file($font))->toBeTrue('fonts-dejavu-core DejaVuSansMono is required')
        ->and(is_executable($pdftotext) || is_executable('/usr/bin/'.$pdftotext))->toBeTrue('pdftotext is required')
        ->and(is_executable($pdfinfo) || is_executable('/usr/bin/'.$pdfinfo))->toBeTrue('pdfinfo is required')
        ->and($reportlab)->toBeTrue('python3-reportlab is required');
}

function preparerExpectConversionFailure(callable $callback, string $reason): void
{
    try {
        $callback();
    } catch (ConversionException $error) {
        expect($error->reason)->toBe($reason);

        return;
    }
    throw new RuntimeException('conversion failure was not thrown');
}

function preparerExtractLines(string $pdfPath): array
{
    $pdftotext = (string) config('wiki_conversion.pdftotext', 'pdftotext');
    $process = new Process([$pdftotext, '-layout', '-nopgbrk', '--', $pdfPath, '-']);
    $process->mustRun();
    $text = str_replace("\r\n", "\n", $process->getOutput());
    $parts = explode("\n", $text);
    if (end($parts) === '') {
        array_pop($parts);
    }

    return array_map(static fn (string $line): string => rtrim($line, " \t"), $parts);
}

function preparerReconstructLogical(array $physicalLines): array
{
    $logical = [];
    $current = null;
    foreach ($physicalLines as $line) {
        $continued = str_ends_with($line, '»');
        $fragment = $continued ? substr($line, 0, -2) : $line;
        $current = $current === null ? $fragment : $current.$fragment;
        if (! $continued) {
            $logical[] = $current;
            $current = null;
        }
    }
    if ($current !== null) {
        throw new RuntimeException('continued spreadsheet record is not terminated');
    }

    return $logical;
}

function preparerTempCount(): int
{
    $paths = glob(sys_get_temp_dir().'/wiki-conversion-*');

    return $paths === false ? 0 : count($paths);
}

it('prepares a wide ragged csv to a complete pdf without clipping', function (): void {
    preparerRequireRendererTools();
    $wideValue = str_repeat('x', 180);
    $content = "nome;val1;val2;val3;val4;val5;val6;val7;val8;val9;val10;nota\r\n\"café; euro\";\"€ 12,50\";naïve;\"<b>literal</b>\";\"http://example.invalid\";=1+1;a;b;c;d;e;\r\n\"".$wideValue."\";café €; spaced ;end\r\nshort;\r\n";
    $staged = preparerCsvFixture($content);
    $sha256 = hash_file('sha256', $staged);
    $bytes = filesize($staged);
    $document = app(SpreadsheetOcrPreparer::class)->prepare($staged, 'csv', $sha256, $bytes);
    try {
        expect(is_file($document->path))->toBeTrue()
            ->and(file_get_contents($document->path, false, null, 0, 5))->toBe('%PDF-')
            ->and($document->metadata['kind'])->toBe('csv')
            ->and($document->metadata['format'])->toBe('csv')
            ->and($document->metadata['mime_type'])->toBe('application/pdf')
            ->and($document->metadata['source_sha256'])->toBe($sha256)
            ->and($document->metadata['source_bytes'])->toBe($bytes)
            ->and($document->metadata['delimiter'])->toBe(';')
            ->and($document->metadata['delimiter_source'])->toBe('detected')
            ->and($document->metadata['row_count'])->toBe(4)
            ->and($document->metadata['ragged_rows'])->toBeTrue()
            ->and($document->metadata['complete'])->toBeTrue()
            ->and($document->metadata['prepared_sha256'])->toBe($document->checksum())
            ->and($document->metadata['prepared_bytes'])->toBe($document->bytes())
            ->and($document->metadata['pages'])->toBe(app(PdfPageInspector::class)->pages($document->path))
            ->and(hash_file('sha256', $staged))->toBe($sha256)
            ->and(filesize($staged))->toBe($bytes);
        $extracted = preparerExtractLines($document->path);
        foreach ($extracted as $physicalLine) {
            expect(mb_strlen($physicalLine, 'UTF-8'))->toBeLessThanOrEqual(120);
        }
        $logical = preparerReconstructLogical($extracted);
        expect(implode("\n", $logical))
            ->toContain('Row 1: ["nome","val1","val2","val3","val4","val5","val6","val7","val8","val9","val10","nota"]')
            ->toContain('Row 2: ["café; euro","€ 12,50","naïve","<b>literal</b>","http://example.invalid","=1+1","a","b","c","d","e",""]')
            ->toContain('Row 3: ["'.$wideValue.'","café €"," spaced ","end"]')
            ->toContain('Row 4: ["short",""]');
    } finally {
        $document->remove();
        unlink($staged);
    }
});

it('prepares a multitab xlsx to a complete pdf preserving every sheet and cell', function (): void {
    preparerRequireRendererTools();
    $staged = preparerXlsxFixture();
    $sha256 = hash_file('sha256', $staged);
    $bytes = filesize($staged);
    $document = app(SpreadsheetOcrPreparer::class)->prepare($staged, 'xlsx', $sha256, $bytes);
    try {
        expect(is_file($document->path))->toBeTrue()
            ->and($document->metadata['kind'])->toBe('xlsx')
            ->and($document->metadata['format'])->toBe('xlsx')
            ->and($document->metadata['source_sha256'])->toBe($sha256)
            ->and($document->metadata['source_bytes'])->toBe($bytes)
            ->and($document->metadata['sheet_count'])->toBe(2)
            ->and($document->metadata['cell_count'])->toBe(11)
            ->and($document->metadata['formula_execution'])->toBeFalse()
            ->and($document->metadata['complete'])->toBeTrue()
            ->and($document->metadata['prepared_sha256'])->toBe($document->checksum())
            ->and($document->metadata['prepared_bytes'])->toBe($document->bytes())
            ->and($document->metadata['pages'])->toBe(app(PdfPageInspector::class)->pages($document->path))
            ->and(hash_file('sha256', $staged))->toBe($sha256);
        $extracted = preparerReconstructLogical(preparerExtractLines($document->path));
        expect(implode("\n", $extracted))
            ->toContain('First café', 'Hidden €', '"state":"hidden"', '"coordinate":"AA10"', '"coordinate":"Z1"', 'café € 12', '"formula":"SUM(D1,1)"', '"cached_present":true,"cached_value":"13.5"', '"cached_present":false,"cached_value":null', '"value":"12.5000"', '#DIV/0!', ' inline text ', '2026-10-13');
    } finally {
        $document->remove();
        unlink($staged);
    }
});

it('rejects a revised source whose checksum no longer matches the snapshot', function (): void {
    $staged = preparerCsvFixture("a;b\nc;d\n");
    $originalSha256 = hash_file('sha256', $staged);
    $originalBytes = filesize($staged);
    try {
        file_put_contents($staged, "a;b\nrevised;row;with;more;cells\n");
        $revisedSha256 = hash_file('sha256', $staged);
        $revisedBytes = filesize($staged);
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($staged, 'csv', $originalSha256, $originalBytes), 'original_checksum_mismatch');
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($staged, 'csv', $revisedSha256, $originalBytes), 'original_checksum_mismatch');
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($staged, 'csv', 'not-a-digest', $revisedBytes), 'original_checksum_mismatch');
        expect(hash_file('sha256', $staged))->toBe($revisedSha256);
    } finally {
        unlink($staged);
    }
});

it('rejects kind mismatches and non spreadsheet kinds', function (): void {
    $csv = preparerCsvFixture("a;b\nc;d\n");
    $xlsx = preparerXlsxFixture();
    try {
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($csv, 'xlsx', hash_file('sha256', $csv), filesize($csv)), 'invalid_or_encrypted_ooxml');
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($xlsx, 'csv', hash_file('sha256', $xlsx), filesize($xlsx)), 'source_mime_mismatch');
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($csv, 'pdf', hash_file('sha256', $csv), filesize($csv)), 'unsupported_source_format');
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($csv, 'CSV', hash_file('sha256', $csv), filesize($csv)), 'unsupported_source_format');
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($csv, 'txt', hash_file('sha256', $csv), filesize($csv)), 'unsupported_source_format');
    } finally {
        unlink($csv);
        unlink($xlsx);
    }
});

it('rejects a missing staged file and a wrong expected byte size', function (): void {
    preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare('/tmp/envai-missing-staged-spreadsheet', 'csv', str_repeat('a', 64), 10), 'original_unavailable');
    $staged = preparerCsvFixture("a;b\nc;d\n");
    try {
        preparerExpectConversionFailure(fn () => app(SpreadsheetOcrPreparer::class)->prepare($staged, 'csv', hash_file('sha256', $staged), filesize($staged) + 1), 'original_checksum_mismatch');
    } finally {
        unlink($staged);
    }
});

it('removes canonical and rendered temporaries when rendering fails', function (): void {
    preparerRequireRendererTools();
    $staged = preparerCsvFixture("a,b\n\"世界\",x\n");
    try {
        $before = preparerTempCount();
        try {
            app(SpreadsheetOcrPreparer::class)->prepare($staged, 'csv', hash_file('sha256', $staged), filesize($staged));
            $this->fail('unsupported spreadsheet script was rendered');
        } catch (WikiException $error) {
            expect($error->errorCode)->toBe('spreadsheet_pdf_invalid')->and($error->status)->toBe(422);
        }
        expect(preparerTempCount())->toBe($before);
    } finally {
        unlink($staged);
    }
});
