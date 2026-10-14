<?php

declare(strict_types=1);

use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\CsvConverter;
use App\Services\Wiki\Conversion\CsvRows;
use App\Services\Wiki\Conversion\NativeTextConverter;
use App\Services\Wiki\Conversion\SafeOoxmlArchive;
use App\Services\Wiki\Conversion\SourceFormatInspector;
use App\Services\Wiki\Conversion\TemporaryDocument;
use App\Services\Wiki\Conversion\XlsxConverter;

function conversionFixture(string $content): string
{
    $path = TemporaryDocument::create();
    file_put_contents($path, $content);

    return $path;
}

function conversionXlsx(array $overrides = []): string
{
    $files = [
        '[Content_Types].xml' => '<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/></Types>',
        'xl/workbook.xml' => '<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="First Ω" sheetId="1" r:id="rId1"/><sheet name="Hidden" sheetId="2" state="hidden" r:id="rId2"/></sheets></workbook>',
        'xl/_rels/workbook.xml.rels' => '<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="/xl/worksheets/sheet2.xml"/><Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/externalLink" TargetMode="External" Target="https://example.invalid/never-fetch"/></Relationships>',
        'xl/sharedStrings.xml' => '<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><si><r><t>hello </t></r><r><t>世界</t></r><rPh><t>phonetic</t></rPh></si></sst>',
        'xl/worksheets/sheet1.xml' => '<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="D1" t="n" s="2"><v>12.5000</v></c><c r="G1"><f>SUM(D1,1)</f><v>13.5</v></c><c r="Z1"><f t="shared" si="1" ref="Z1:Z2">A1</f></c><c r="Z2"><f t="shared" si="1"/></c></row></sheetData></worksheet>',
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

it('preserves exact unicode newline policy and content beyond a thousand lines', function () {
    $content = str_repeat("line Ω\r\n", 20000).'last without newline €';
    $path = conversionFixture($content);
    $document = app(NativeTextConverter::class)->convert($path);
    expect(file_get_contents($document->path))->toBe($content)
        ->and($document->checksum())->toBe(hash('sha256', $content))
        ->and($document->bytes())->toBe(strlen($content));
    $document->remove();
    $document->remove();
    unlink($path);
});

it('transcodes declared or bom encodings without replacing characters', function (string $encoding, string $bom) {
    $content = "hello Ω\r\n😀";
    $path = conversionFixture($bom.iconv('UTF-8', $encoding, $content));
    $document = app(NativeTextConverter::class)->convert($path, $encoding);
    expect(file_get_contents($document->path))->toBe($content)->and($document->metadata['encoding'])->toBe($encoding);
    $document->remove();
    unlink($path);
})->with([
    'utf8-bom' => ['UTF-8', "\xEF\xBB\xBF"],
    'utf16le-bom' => ['UTF-16LE', "\xFF\xFE"],
    'utf16be-bom' => ['UTF-16BE', "\xFE\xFF"],
    'utf32le-bom' => ['UTF-32LE', "\xFF\xFE\x00\x00"],
    'utf32be-bom' => ['UTF-32BE', "\x00\x00\xFE\xFF"],
]);

it('keeps utf16 surrogate pairs spanning a read boundary', function () {
    $content = str_repeat('x', 32767).'😀tail';
    $path = conversionFixture("\xFF\xFE".iconv('UTF-8', 'UTF-16LE', $content));
    $document = app(NativeTextConverter::class)->convert($path);
    expect(file_get_contents($document->path))->toBe($content);
    $document->remove();
    unlink($path);
});

it('rejects invalid text and explicit encoding conflicts', function (string $content, ?string $encoding, string $reason) {
    $path = conversionFixture($content);
    try {
        expect(fn () => app(NativeTextConverter::class)->convert($path, $encoding))->toThrow(ConversionException::class, $reason);
    } finally {
        unlink($path);
    }
})->with([
    'invalid-utf8' => ["bad\xFF", null, 'invalid_text_encoding'],
    'embedded-null' => ["binary\0", null, 'invalid_text_encoding'],
    'truncated-utf16' => ["\xFF\xFEa", null, 'invalid_text_encoding'],
    'conflicting-bom' => ["\xEF\xBB\xBFhello", 'WINDOWS-1252', 'encoding_bom_conflict'],
    'unsupported-encoding' => ['hello', 'SHIFT-JIS', 'unsupported_text_encoding'],
]);

it('preserves quoted csv delimiters newlines sparse fields formulas and ragged rows', function () {
    $path = conversionFixture("name;value;other\r\n\"A;B\";\"one\n\"\"two\"\"\";=HYPERLINK(\"bad\")\r\nshort;\r\n");
    $valid = str_replace('=HYPERLINK("bad")', '=1+1', file_get_contents($path));
    file_put_contents($path, $valid);
    $document = app(CsvConverter::class)->convert($path);
    expect(file_get_contents($document->path))->toContain('"A;B"', 'one\\n\\"two\\"', '=1+1', 'Row 3: ["short",""]')
        ->and($document->metadata['ragged_rows'])->toBeTrue()
        ->and($document->metadata['delimiter'])->toBe(';')
        ->and($document->metadata['formula_execution'])->toBeFalse();
    $document->remove();
    unlink($path);
});

it('requires explicit ambiguous csv delimiter and rejects malformed records', function (string $content, ?string $delimiter, string $reason) {
    $path = conversionFixture($content);
    try {
        expect(fn () => app(CsvConverter::class)->convert($path, null, $delimiter))->toThrow(ConversionException::class, $reason);
    } finally {
        unlink($path);
    }
})->with([['a,b;c', null, 'ambiguous_csv_delimiter'], ['single column', null, 'ambiguous_csv_delimiter'], ['a,b', ':', 'unsupported_csv_delimiter'], ['"unclosed', ',', 'malformed_csv_unclosed_quote'], ['"closed"wrong', ',', 'malformed_csv_after_quote'], ['a"bad', ',', 'malformed_csv_quote']]);

it('enforces csv resource limits explicitly without returning a partial document', function () {
    $path = conversionFixture('12345,x');
    expect(fn () => iterator_to_array((new CsvRows)->read($path, ',', 4)))->toThrow(ConversionException::class, 'csv_cell_resource_limit');
    unlink($path);
});

it('keeps every xlsx sheet cell coordinate formula cached value and hidden sheet', function () {
    $path = conversionXlsx();
    $document = app(XlsxConverter::class)->convert($path);
    $text = file_get_contents($document->path);
    expect($document->metadata['sheet_count'])->toBe(2)->and($document->metadata['cell_count'])->toBe(10)
        ->and($text)->toContain('First Ω', 'Hidden', 'hello 世界', '"coordinate":"D1"', '"value":"12.5000"', '"formula":"SUM(D1,1)"', '"cached_present":true,"cached_value":"13.5"', '"cached_present":false,"cached_value":null', '"formula_attributes":{"t":"shared","si":"1"}', '#DIV/0!', ' inline text ', '2026-10-13')
        ->and($text)->not->toContain('phonetic');
    $document->remove();
    unlink($path);
});

it('rejects malformed unsafe or incomplete xlsx containers', function (array $overrides, string $reason) {
    $path = conversionXlsx($overrides);
    try {
        expect(fn () => app(XlsxConverter::class)->convert($path))->toThrow(ConversionException::class, $reason);
    } finally {
        unlink($path);
    }
})->with([
    [['xl/worksheets/sheet1.xml' => '<worksheet><sheetData><row><c r="A1"><v>1</v></c></row>'], 'corrupt_ooxml_xml'],
    [['xl/worksheets/sheet1.xml' => '<!DOCTYPE worksheet [<!ENTITY bad SYSTEM "file:///etc/passwd">]><worksheet/>'], 'unsafe_ooxml_xml'],
    [['../outside.xml' => '<x/>'], 'unsafe_ooxml_entry'],
    [['xl/vbaProject.bin' => 'macros'], 'unsupported_macro_or_encrypted_document'],
    [['xl/workbook.xml' => null], 'invalid_xlsx_container'],
    [['xl/sharedStrings.xml' => null], 'invalid_xlsx_shared_string'],
    [['xl/worksheets/sheet1.xml' => '<worksheet><c r="A1"/><c r="A1"/></worksheet>'], 'duplicate_xlsx_cell'],
    [['xl/worksheets/sheet1.xml' => '<worksheet><c r="BAD"/></worksheet>'], 'invalid_xlsx_coordinate'],
    [['xl/_rels/workbook.xml.rels' => '<Relationships><Relationship Id="rId1" Type="x/worksheet" TargetMode="External" Target="https://example.invalid/x"/></Relationships>'], 'unsafe_xlsx_sheet_relationship'],
]);

it('rejects zip expansion and entry limits without extracting external paths', function () {
    $path = conversionXlsx();
    expect(fn () => new SafeOoxmlArchive($path, 10))->toThrow(ConversionException::class, 'ooxml_expansion_resource_limit')
        ->and(fn () => new SafeOoxmlArchive($path, 2000000000, 1))->toThrow(ConversionException::class, 'ooxml_entry_resource_limit');
    unlink($path);
});

it('inspects allowed formats and refuses disguised files and unsupported extensions', function () {
    $text = conversionFixture("plain text\n");
    expect(app(SourceFormatInspector::class)->inspect($text, 'document.md')['converter'])->toBe('native_text')
        ->and(fn () => app(SourceFormatInspector::class)->inspect($text, 'document.pdf'))->toThrow(ConversionException::class, 'source_mime_mismatch')
        ->and(fn () => app(SourceFormatInspector::class)->inspect($text, 'document.png'))->toThrow(ConversionException::class, 'unsupported_source_format');
    $xlsx = conversionXlsx();
    expect(app(SourceFormatInspector::class)->inspect($xlsx, 'document.xlsx')['format'])->toBe('xlsx')
        ->and(fn () => app(SourceFormatInspector::class)->inspect($xlsx, 'document.docx'))->toThrow(ConversionException::class, 'source_mime_mismatch');
    unlink($text);
    unlink($xlsx);
});
