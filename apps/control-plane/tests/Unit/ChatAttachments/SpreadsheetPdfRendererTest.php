<?php

declare(strict_types=1);

use App\Services\ChatAttachments\SpreadsheetPdfRenderer;
use App\Services\Wiki\Conversion\CsvConverter;
use App\Services\Wiki\Conversion\PdfPageInspector;
use App\Services\Wiki\Conversion\TemporaryDocument;
use App\Services\Wiki\Conversion\XlsxConverter;
use App\Services\Wiki\WikiException;
use Symfony\Component\Process\Process;

function spreadsheetCsvFixture(string $content): string
{
    $path = TemporaryDocument::create();
    file_put_contents($path, $content);

    return $path;
}

function spreadsheetXlsxFixture(array $overrides = []): string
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
    foreach (array_replace($files, $overrides) as $name => $content) {
        if ($content !== null) {
            $zip->addFromString($name, $content);
        }
    }
    $zip->close();

    return $path;
}

function spreadsheetRequireRendererTools(): void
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

function spreadsheetExpectInvalid(callable $callback): void
{
    try {
        $callback();
    } catch (WikiException $error) {
        expect($error->errorCode)->toBe('spreadsheet_pdf_invalid')->and($error->status)->toBe(422);

        return;
    }
    throw new RuntimeException('spreadsheet pdf invalid was not thrown');
}

function spreadsheetExtractLines(string $pdfPath): array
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

function spreadsheetReconstructLogical(array $physicalLines): array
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

it('projects wide ragged csv and renders byte exact pdf lines', function (): void {
    $wideValue = str_repeat('x', 180);
    $content = "nome;val1;val2;val3;val4;val5;val6;val7;val8;val9;val10;nota\r\n\"café; euro\";\"€ 12,50\";naïve;\"<b>literal</b>\";\"http://example.invalid\";=1+1;a;b;c;d;e;\r\n\"".$wideValue."\";café €; spaced ;end\r\nshort;\r\n";
    $source = spreadsheetCsvFixture($content);
    $document = app(CsvConverter::class)->convert($source, null, ';');
    $renderer = app(SpreadsheetPdfRenderer::class);
    $projection = $renderer->projection($document->path, 'csv', $document->metadata);
    expect($projection['line_count'])->toBe(5)->and($projection['page_count'])->toBe(1)
        ->and($projection['physical_line_count'])->toBeGreaterThan($projection['line_count'])
        ->and($projection['lines'][1])->toBe('Row 1: ["nome","val1","val2","val3","val4","val5","val6","val7","val8","val9","val10","nota"]')
        ->and($projection['lines'][2])->toBe('Row 2: ["café; euro","€ 12,50","naïve","<b>literal</b>","http://example.invalid","=1+1","a","b","c","d","e",""]')
        ->and($projection['lines'][3])->toBe('Row 3: ["'.$wideValue.'","café €"," spaced ","end"]')
        ->and($projection['lines'][4])->toBe('Row 4: ["short",""]')
        ->and($document->metadata['ragged_rows'])->toBeTrue()
        ->and(json_decode($projection['lines'][0], true)['column_counts'])->toBe($document->metadata['column_counts'])
        ->and(spreadsheetReconstructLogical($projection['physical_lines']))->toBe($projection['lines']);
    foreach ($projection['physical_lines'] as $physicalLine) {
        expect(mb_strlen($physicalLine, 'UTF-8'))->toBeLessThanOrEqual(120);
    }
    spreadsheetRequireRendererTools();
    $canonicalHash = $document->checksum();
    $pdf = $renderer->render($document->path, 'csv', $document->metadata);
    try {
        $extracted = spreadsheetExtractLines($pdf);
        expect($document->checksum())->toBe($canonicalHash)
            ->and(app(PdfPageInspector::class)->pages($pdf))->toBe(1)
            ->and(app(PdfPageInspector::class)->inspect($pdf)['pages'])->toBe($projection['page_count'])
            ->and($extracted)->toBe($projection['physical_lines'])
            ->and(spreadsheetReconstructLogical($extracted))->toBe($projection['lines']);
    } finally {
        unlink($pdf);
        $document->remove();
        unlink($source);
    }
});

it('projects multitab sparse xlsx and renders byte exact pdf lines', function (): void {
    $source = spreadsheetXlsxFixture();
    $document = app(XlsxConverter::class)->convert($source);
    $renderer = app(SpreadsheetPdfRenderer::class);
    $projection = $renderer->projection($document->path, 'xlsx', $document->metadata);
    expect($projection['line_count'])->toBe(14)->and($projection['page_count'])->toBe(1)
        ->and($projection['physical_line_count'])->toBeGreaterThanOrEqual($projection['line_count'])
        ->and(spreadsheetReconstructLogical($projection['physical_lines']))->toBe($projection['lines'])
        ->and(implode("\n", $projection['lines']))->toContain('First café', 'Hidden €', '"state":"hidden"', '"coordinate":"AA10"', '"coordinate":"Z1"', 'café € 12', '"formula":"SUM(D1,1)"', '"cached_present":true,"cached_value":"13.5"', '"cached_present":false,"cached_value":null', '"value":"12.5000"', '#DIV/0!', ' inline text ', '2026-10-13');
    spreadsheetRequireRendererTools();
    $canonicalHash = $document->checksum();
    $pdf = $renderer->render($document->path, 'xlsx', $document->metadata);
    try {
        $extracted = spreadsheetExtractLines($pdf);
        expect($document->checksum())->toBe($canonicalHash)
            ->and(app(PdfPageInspector::class)->pages($pdf))->toBe(1)
            ->and($extracted)->toBe($projection['physical_lines'])
            ->and(spreadsheetReconstructLogical($extracted))->toBe($projection['lines']);
    } finally {
        unlink($pdf);
        $document->remove();
        unlink($source);
    }
});

it('paginates projection across multiple pdf pages', function (): void {
    $rows = [];
    for ($index = 1; $index <= 120; $index++) {
        $rows[] = 'r'.$index.',café €';
    }
    $source = spreadsheetCsvFixture(implode("\n", $rows)."\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    $renderer = app(SpreadsheetPdfRenderer::class);
    $projection = $renderer->projection($document->path, 'csv', $document->metadata);
    expect($projection['line_count'])->toBe(121)->and($projection['page_count'])->toBe(3)
        ->and($projection['physical_line_count'])->toBeGreaterThanOrEqual($projection['line_count'])
        ->and(spreadsheetReconstructLogical($projection['physical_lines']))->toBe($projection['lines']);
    spreadsheetRequireRendererTools();
    $pdf = $renderer->render($document->path, 'csv', $document->metadata);
    try {
        $extracted = spreadsheetExtractLines($pdf);
        expect(app(PdfPageInspector::class)->pages($pdf))->toBe(3)
            ->and($extracted)->toBe($projection['physical_lines'])
            ->and(spreadsheetReconstructLogical($extracted))->toBe($projection['lines']);
    } finally {
        unlink($pdf);
        $document->remove();
        unlink($source);
    }
});

it('rejects invalid kind metadata and canonical records', function (): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $source = spreadsheetCsvFixture("a;b\nc;d\n");
    $document = app(CsvConverter::class)->convert($source, null, ';');
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($document->path, 'txt', $document->metadata));
        spreadsheetExpectInvalid(fn () => $renderer->projection($document->path, 'csv', []));
        spreadsheetExpectInvalid(fn () => $renderer->projection('/tmp/envai-missing-spreadsheet-canonical', 'csv', $document->metadata));
        $tampered = spreadsheetCsvFixture(file_get_contents($document->path));
        file_put_contents($tampered, str_replace('Row 1:', 'Row 9:', file_get_contents($tampered)));
        try {
            spreadsheetExpectInvalid(fn () => $renderer->projection($tampered, 'csv', $document->metadata));
        } finally {
            unlink($tampered);
        }
        $invalidUtf8 = spreadsheetCsvFixture("# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"bad\xFF\"]\n");
        try {
            spreadsheetExpectInvalid(fn () => $renderer->projection($invalidUtf8, 'csv', $document->metadata));
        } finally {
            unlink($invalidUtf8);
        }
        $xlsxSource = spreadsheetXlsxFixture();
        $xlsxDocument = app(XlsxConverter::class)->convert($xlsxSource);
        try {
            $wrongCounts = [...$xlsxDocument->metadata, 'cell_count' => 999];
            spreadsheetExpectInvalid(fn () => $renderer->projection($xlsxDocument->path, 'xlsx', $wrongCounts));
        } finally {
            $xlsxDocument->remove();
            unlink($xlsxSource);
        }
    } finally {
        $document->remove();
        unlink($source);
    }
});

it('enforces intermediate line and page limits without clipping', function (): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $source = spreadsheetCsvFixture("a,b\nc,d\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    try {
        config(['chat_attachments.spreadsheet_pdf_max_intermediate_bytes' => 8]);
        spreadsheetExpectInvalid(fn () => $renderer->projection($document->path, 'csv', $document->metadata));
        config(['chat_attachments.spreadsheet_pdf_max_intermediate_bytes' => 16777216, 'chat_attachments.spreadsheet_pdf_max_lines' => 2]);
        spreadsheetExpectInvalid(fn () => $renderer->projection($document->path, 'csv', $document->metadata));
        config(['chat_attachments.spreadsheet_pdf_max_intermediate_bytes' => 16777216, 'chat_attachments.spreadsheet_pdf_max_lines' => 10000, 'chat_attachments.spreadsheet_pdf_max_pages' => 1]);
        $wideRows = [];
        for ($index = 1; $index <= 30; $index++) {
            $wideRows[] = 'a,b,c,'.str_repeat('x', 180);
        }
        $wide = spreadsheetCsvFixture(implode("\n", $wideRows)."\n");
        $wideDocument = app(CsvConverter::class)->convert($wide, null, ',');
        try {
            spreadsheetExpectInvalid(fn () => $renderer->projection($wideDocument->path, 'csv', $wideDocument->metadata));
        } finally {
            $wideDocument->remove();
            unlink($wide);
        }
        $manyRows = [];
        for ($index = 1; $index <= 51; $index++) {
            $manyRows[] = 'a'.$index.',b'.$index;
        }
        $manySource = spreadsheetCsvFixture(implode("\n", $manyRows)."\n");
        $manyDocument = app(CsvConverter::class)->convert($manySource, null, ',');
        try {
            spreadsheetExpectInvalid(fn () => $renderer->projection($manyDocument->path, 'csv', $manyDocument->metadata));
        } finally {
            $manyDocument->remove();
            unlink($manySource);
        }
    } finally {
        $document->remove();
        unlink($source);
    }
});

it('rejects unsupported script and never renders clipped fallback', function (): void {
    spreadsheetRequireRendererTools();
    $renderer = app(SpreadsheetPdfRenderer::class);
    $source = spreadsheetCsvFixture("a,b\n\"世界\",x\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    try {
        $renderer->projection($document->path, 'csv', $document->metadata);
        spreadsheetExpectInvalid(fn () => $renderer->render($document->path, 'csv', $document->metadata));
    } finally {
        $document->remove();
        unlink($source);
    }
});

it('rejects tampered csv row records and xlsx cell records', function (): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $csvMetadata = ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false];
    $badJson = spreadsheetCsvFixture("# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: not-json\n");
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($badJson, 'csv', $csvMetadata));
    } finally {
        unlink($badJson);
    }
    $intCell = spreadsheetCsvFixture("# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [1]\n");
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($intCell, 'csv', $csvMetadata));
    } finally {
        unlink($intCell);
    }
    $xlsxMetadata = ['sheet_count' => 1, 'cell_count' => 2, 'formula_execution' => false];
    $duplicate = spreadsheetCsvFixture("# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\"}\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"2\"}\n\n");
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($duplicate, 'xlsx', $xlsxMetadata));
    } finally {
        unlink($duplicate);
    }
    $badCoordinate = spreadsheetCsvFixture("# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n{\"coordinate\":\"1A\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\"}\n{\"coordinate\":\"B1\",\"type\":\"n\",\"style_index\":null,\"value\":\"2\"}\n\n");
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($badCoordinate, 'xlsx', $xlsxMetadata));
    } finally {
        unlink($badCoordinate);
    }
    $badSheet = spreadsheetCsvFixture("# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"broken\"}\n\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\"}\n{\"coordinate\":\"B1\",\"type\":\"n\",\"style_index\":null,\"value\":\"2\"}\n\n");
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($badSheet, 'xlsx', $xlsxMetadata));
    } finally {
        unlink($badSheet);
    }
    $badCell = spreadsheetCsvFixture("# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\",\"extra\":\"x\"}\n{\"coordinate\":\"B1\",\"type\":\"n\",\"style_index\":null,\"value\":\"2\"}\n\n");
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($badCell, 'xlsx', $xlsxMetadata));
    } finally {
        unlink($badCell);
    }
    $source = spreadsheetCsvFixture("a,b\nc,d\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    try {
        config(['chat_attachments.spreadsheet_pdf_max_line_bytes' => 20]);
        spreadsheetExpectInvalid(fn () => $renderer->projection($document->path, 'csv', $document->metadata));
        config(['chat_attachments.spreadsheet_pdf_max_line_bytes' => 8192, 'chat_attachments.spreadsheet_pdf_max_output_bytes' => 100]);
        spreadsheetRequireRendererTools();
        spreadsheetExpectInvalid(fn () => $renderer->render($document->path, 'csv', $document->metadata));
    } finally {
        $document->remove();
        unlink($source);
    }
});

it('accepts reasonable large column count across continued lines', function (): void {
    $columns = [];
    for ($index = 1; $index <= 250; $index++) {
        $columns[] = 'c'.$index;
    }
    $source = spreadsheetCsvFixture(implode(',', $columns)."\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    $renderer = app(SpreadsheetPdfRenderer::class);
    $projection = $renderer->projection($document->path, 'csv', $document->metadata);
    expect($projection['line_count'])->toBe(2)->and($projection['physical_line_count'])->toBeGreaterThan(2)
        ->and(json_decode($projection['lines'][0], true)['column_counts'])->toBe([250])
        ->and(spreadsheetReconstructLogical($projection['physical_lines']))->toBe($projection['lines']);
    spreadsheetRequireRendererTools();
    $pdf = $renderer->render($document->path, 'csv', $document->metadata);
    try {
        $extracted = spreadsheetExtractLines($pdf);
        expect(app(PdfPageInspector::class)->pages($pdf))->toBe($projection['page_count'])
            ->and($extracted)->toBe($projection['physical_lines'])
            ->and(spreadsheetReconstructLogical($extracted))->toBe($projection['lines']);
    } finally {
        unlink($pdf);
        $document->remove();
        unlink($source);
    }
});

it('rejects when extracted text does not match physical records', function (): void {
    spreadsheetRequireRendererTools();
    $renderer = app(SpreadsheetPdfRenderer::class);
    $source = spreadsheetCsvFixture("a,b\nc,d\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    try {
        config(['wiki_conversion.pdftotext' => '/bin/true']);
        spreadsheetExpectInvalid(fn () => $renderer->render($document->path, 'csv', $document->metadata));
    } finally {
        $document->remove();
        unlink($source);
    }
});

it('rejects invalid csv metadata combinations', function (array $metadata): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $path = spreadsheetCsvFixture("# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"a\"]\n");
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($path, 'csv', $metadata));
    } finally {
        unlink($path);
    }
})->with([
    'bad delimiter source' => [['delimiter' => ',', 'delimiter_source' => 'bogus', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'missing delimiter source' => [['delimiter' => ',', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'negative row count' => [['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => -1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'string row count' => [['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => '1', 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'column counts not array' => [['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => '1', 'ragged_rows' => false, 'formula_execution' => false]],
    'zero column count' => [['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [0], 'ragged_rows' => false, 'formula_execution' => false]],
    'string column count' => [['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => ['1'], 'ragged_rows' => false, 'formula_execution' => false]],
    'ragged not bool' => [['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => 'yes', 'formula_execution' => false]],
    'formula execution enabled' => [['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => true]],
]);

it('rejects invalid csv canonical records', function (string $canonical, array $metadata): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $path = spreadsheetCsvFixture($canonical);
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($path, 'csv', $metadata));
    } finally {
        unlink($path);
    }
})->with([
    'wrong title' => ["# CSV wrong\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"a\"]\n", ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'short header' => ["# CSV\n\n", ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'row count mismatch' => ["# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"a\"]\n", ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 2, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'empty row' => ["# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: []\n", ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'non array row' => ["# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: \"a\"\n", ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]],
    'width mismatch' => ["# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"a\"]\n", ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [2], 'ragged_rows' => false, 'formula_execution' => false]],
    'ragged mismatch' => ["# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"a\"]\n", ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => true, 'formula_execution' => false]],
]);

it('rejects invalid xlsx metadata and canonical structure', function (string $canonical, array $metadata): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $path = spreadsheetCsvFixture($canonical);
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($path, 'xlsx', $metadata));
    } finally {
        unlink($path);
    }
})->with([
    'negative sheet count' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\"}\n\n", ['sheet_count' => -1, 'cell_count' => 1, 'formula_execution' => false]],
    'string cell count' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\"}\n\n", ['sheet_count' => 1, 'cell_count' => '1', 'formula_execution' => false]],
    'formula execution enabled' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\"}\n\n", ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => true]],
    'wrong title' => ["# XLSX wrong\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\"}\n\n", ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => false]],
    'bad sheet json' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet not-json\n\n", ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => false]],
    'missing sheet state' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\"}\n\n", ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => false]],
    'reordered sheet keys' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"state\":\"visible\",\"name\":\"S\"}\n\n", ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => false]],
    'cell before sheet' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n{\"coordinate\":\"A1\",\"type\":\"n\",\"style_index\":null,\"value\":\"1\"}\n\n", ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => false]],
    'stray line' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\nhello\n\n", ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => false]],
    'bad cell json' => ["# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n{\"coordinate\":\n\n", ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => false]],
]);

it('rejects invalid xlsx cell records', function (string $cell): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $canonical = "# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n## Sheet {\"name\":\"S\",\"state\":\"visible\"}\n\n".$cell."\n\n";
    $path = spreadsheetCsvFixture($canonical);
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($path, 'xlsx', ['sheet_count' => 1, 'cell_count' => 1, 'formula_execution' => false]));
    } finally {
        unlink($path);
    }
})->with([
    'empty type' => '{"coordinate":"A1","type":"","style_index":null,"value":"1"}',
    'bad type characters' => '{"coordinate":"A1","type":"my-type","style_index":null,"value":"1"}',
    'numeric style' => '{"coordinate":"A1","type":"n","style_index":123,"value":"1"}',
    'bad style characters' => '{"coordinate":"A1","type":"n","style_index":"a","value":"1"}',
    'missing formula keys' => '{"coordinate":"A1","type":"n","style_index":null,"formula":"SUM(A1,1)"}',
    'numeric formula' => '{"coordinate":"A1","type":"f","style_index":null,"formula":123,"formula_attributes":{},"cached_present":false,"cached_value":null}',
    'null byte formula' => '{"coordinate":"A1","type":"f","style_index":null,"formula":"a\u0000b","formula_attributes":{},"cached_present":false,"cached_value":null}',
    'attributes not array' => '{"coordinate":"A1","type":"f","style_index":null,"formula":"SUM(A1,1)","formula_attributes":"x","cached_present":false,"cached_value":null}',
    'attribute value not string' => '{"coordinate":"A1","type":"f","style_index":null,"formula":"SUM(A1,1)","formula_attributes":{"k":123},"cached_present":false,"cached_value":null}',
    'long attribute key' => '{"coordinate":"A1","type":"f","style_index":null,"formula":"SUM(A1,1)","formula_attributes":{"'.str_repeat('k', 65).'":"v"},"cached_present":false,"cached_value":null}',
    'cached present not bool' => '{"coordinate":"A1","type":"f","style_index":null,"formula":"SUM(A1,1)","formula_attributes":{},"cached_present":"yes","cached_value":null}',
    'numeric value' => '{"coordinate":"A1","type":"n","style_index":null,"value":123}',
    'null byte value' => '{"coordinate":"A1","type":"n","style_index":null,"value":"a\u0000b"}',
    'numeric cached value' => '{"coordinate":"A1","type":"f","style_index":null,"formula":"SUM(A1,1)","formula_attributes":{},"cached_present":true,"cached_value":123}',
]);

it('rejects continued lines beyond max lines', function (int $maxLines): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $canonical = "# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"".str_repeat('x', 180)."\"]\n";
    $path = spreadsheetCsvFixture($canonical);
    try {
        config(['chat_attachments.spreadsheet_pdf_max_lines' => $maxLines]);
        spreadsheetExpectInvalid(fn () => $renderer->projection($path, 'csv', ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]));
    } finally {
        unlink($path);
    }
})->with([
    'intermediate continuation exceeds' => 2,
    'final continuation exceeds' => 3,
]);

it('rejects zero max line bytes and untrimmed rows', function (): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $metadata = ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 1, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false];
    $valid = spreadsheetCsvFixture("# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"a\"]\n");
    try {
        config(['chat_attachments.spreadsheet_pdf_max_line_bytes' => 0]);
        spreadsheetExpectInvalid(fn () => $renderer->projection($valid, 'csv', $metadata));
    } finally {
        unlink($valid);
    }
    config(['chat_attachments.spreadsheet_pdf_max_line_bytes' => 8192]);
    $untrimmed = spreadsheetCsvFixture("# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\nRow 1: [\"a\"] \n");
    try {
        spreadsheetExpectInvalid(fn () => $renderer->projection($untrimmed, 'csv', $metadata));
    } finally {
        unlink($untrimmed);
    }
});

it('rejects excessive canonical line count', function (): void {
    $renderer = app(SpreadsheetPdfRenderer::class);
    $rows = [];
    for ($index = 1; $index <= 9999; $index++) {
        $rows[] = 'Row '.$index.': ["a"]';
    }
    $canonical = "# CSV\n\nRows contain JSON-encoded strings. Row 1 is preserved without assuming a header.\n\n".implode("\n", $rows)."\n";
    $path = spreadsheetCsvFixture($canonical);
    try {
        config(['chat_attachments.spreadsheet_pdf_max_lines' => 2]);
        spreadsheetExpectInvalid(fn () => $renderer->projection($path, 'csv', ['delimiter' => ',', 'delimiter_source' => 'declared', 'row_count' => 9999, 'column_counts' => [1], 'ragged_rows' => false, 'formula_execution' => false]));
    } finally {
        unlink($path);
    }
});

it('rejects render when the spreadsheet python is missing', function (): void {
    spreadsheetRequireRendererTools();
    $renderer = app(SpreadsheetPdfRenderer::class);
    $source = spreadsheetCsvFixture("a,b\nc,d\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    try {
        config(['chat_attachments.spreadsheet_pdf_python' => '/tmp/envai-missing-spreadsheet-python']);
        spreadsheetExpectInvalid(fn () => $renderer->render($document->path, 'csv', $document->metadata));
    } finally {
        $document->remove();
        unlink($source);
    }
});

it('rejects render when pdf inspection is unusable', function (string $pdfinfo): void {
    spreadsheetRequireRendererTools();
    $renderer = app(SpreadsheetPdfRenderer::class);
    $source = spreadsheetCsvFixture("a,b\nc,d\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    try {
        config(['wiki_conversion.pdfinfo' => $pdfinfo]);
        spreadsheetExpectInvalid(fn () => $renderer->render($document->path, 'csv', $document->metadata));
    } finally {
        $document->remove();
        unlink($source);
    }
})->with([
    'no output' => '/bin/true',
    'missing binary' => '/tmp/envai-missing-spreadsheet-pdfinfo',
    'empty binary' => '',
]);

it('rejects render when text extraction is unconfigured', function (): void {
    spreadsheetRequireRendererTools();
    $renderer = app(SpreadsheetPdfRenderer::class);
    $source = spreadsheetCsvFixture("a,b\nc,d\n");
    $document = app(CsvConverter::class)->convert($source, null, ',');
    try {
        config(['wiki_conversion.pdftotext' => '']);
        spreadsheetExpectInvalid(fn () => $renderer->render($document->path, 'csv', $document->metadata));
    } finally {
        $document->remove();
        unlink($source);
    }
});
