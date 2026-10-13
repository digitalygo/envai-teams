<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use DOMDocument;
use DOMElement;
use XMLReader;

final class XlsxConverter
{
    public function convert(string $path, ?\Closure $heartbeat = null): ConvertedDocument
    {
        $archive = new SafeOoxmlArchive($path);
        $outputPath = TemporaryDocument::create();
        $output = fopen($outputPath, 'wb');
        $previousErrors = libxml_use_internal_errors(true);
        libxml_clear_errors();
        try {
            if (! $archive->has('[Content_Types].xml') || ! $archive->has('xl/workbook.xml') || $archive->has('word/document.xml')) {
                throw new ConversionException('invalid_xlsx_container');
            }
            $this->validateContentTypes($archive);
            $relationships = $this->relationships($archive);
            $strings = $this->sharedStrings($archive);
            $sheets = $this->sheets($archive);
            TemporaryDocument::write($output, "# XLSX workbook\n\nValues are stored lexical values. Formulas are never evaluated. Cached values are separate and may be absent.\n\n");
            $cells = 0;
            foreach ($sheets as $sheet) {
                $target = $relationships[$sheet['relationship']] ?? null;
                if ($target === null) {
                    throw new ConversionException('missing_xlsx_sheet_relationship');
                }
                TemporaryDocument::write($output, '## Sheet '.json_encode(['name' => $sheet['name'], 'state' => $sheet['state']], JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR)."\n\n");
                $reader = $archive->reader($target);
                $seen = [];
                try {
                    while ($reader->read()) {
                        if ($reader->nodeType === XMLReader::ELEMENT && $reader->localName === 'c') {
                            $cell = $this->cell($reader->readOuterXml(), $strings);
                            if (isset($seen[$cell['coordinate']])) {
                                throw new ConversionException('duplicate_xlsx_cell');
                            }
                            $seen[$cell['coordinate']] = true;
                            if (count($seen) > (int) config('wiki_conversion.xlsx.max_cells_per_sheet', 100000)) {
                                throw new ConversionException('xlsx_cell_index_resource_limit', true);
                            }
                            $cells++;
                            if ($heartbeat !== null && $cells % 100 === 0) {
                                $heartbeat();
                            }
                            TemporaryDocument::write($output, json_encode($cell, JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR)."\n");
                        }
                    }
                } finally {
                    $reader->close();
                }
                TemporaryDocument::write($output, "\n");
            }
            foreach (libxml_get_errors() as $error) {
                if ($error->level >= LIBXML_ERR_ERROR) {
                    throw new ConversionException('corrupt_ooxml_xml');
                }
            }
        } catch (\Throwable $exception) {
            unlink($outputPath);
            throw $exception;
        } finally {
            $archive->close();
            fclose($output);
            libxml_clear_errors();
            libxml_use_internal_errors($previousErrors);
        }

        return new ConvertedDocument($outputPath, ['converter' => 'native_xlsx', 'version' => '1', 'complete' => true, 'sheet_count' => count($sheets), 'cell_count' => $cells, 'formula_execution' => false, 'external_fetch' => false, 'date_representation' => 'stored_lexical_value_and_style_index', 'visual_analysis' => false]);
    }

    private function validateContentTypes(SafeOoxmlArchive $archive): void
    {
        $reader = $archive->reader('[Content_Types].xml');
        try {
            while ($reader->read()) {
                $type = $reader->getAttribute('ContentType') ?? '';
                if (stripos($type, 'macroEnabled') !== false || stripos($type, 'vbaProject') !== false) {
                    throw new ConversionException('unsupported_macro_or_encrypted_document');
                }
            }
        } finally {
            $reader->close();
        }
    }

    private function relationships(SafeOoxmlArchive $archive): array
    {
        $reader = $archive->reader('xl/_rels/workbook.xml.rels');
        $result = [];
        try {
            while ($reader->read()) {
                if ($reader->nodeType !== XMLReader::ELEMENT || $reader->localName !== 'Relationship') {
                    continue;
                }
                if (! str_ends_with($reader->getAttribute('Type') ?? '', '/worksheet')) {
                    continue;
                }
                $target = $reader->getAttribute('Target') ?? '';
                $id = $reader->getAttribute('Id') ?? '';
                if ($reader->getAttribute('TargetMode') === 'External' || $id === '' || $target === '' || str_contains($target, ':') || str_contains($target, '\\') || in_array('..', explode('/', $target), true) || isset($result[$id])) {
                    throw new ConversionException('unsafe_xlsx_sheet_relationship');
                }
                $result[$id] = str_starts_with($target, '/') ? ltrim($target, '/') : 'xl/'.$target;
            }
        } finally {
            $reader->close();
        }

        return $result;
    }

    private function sheets(SafeOoxmlArchive $archive): array
    {
        $reader = $archive->reader('xl/workbook.xml');
        $sheets = [];
        try {
            while ($reader->read()) {
                if ($reader->nodeType === XMLReader::ELEMENT && $reader->localName === 'sheet') {
                    $relationship = $reader->getAttributeNs('id', 'http://schemas.openxmlformats.org/officeDocument/2006/relationships')
                        ?? $reader->getAttributeNs('id', 'http://purl.oclc.org/ooxml/officeDocument/relationships');
                    $name = $reader->getAttribute('name');
                    if ($relationship === null || $name === null) {
                        throw new ConversionException('invalid_xlsx_sheet');
                    }
                    $sheets[] = ['name' => $name, 'relationship' => $relationship, 'state' => $reader->getAttribute('state') ?? 'visible'];
                    if (count($sheets) > (int) config('wiki_conversion.xlsx.max_sheets', 1000)) {
                        throw new ConversionException('xlsx_sheet_resource_limit', true);
                    }
                }
            }
        } finally {
            $reader->close();
        }

        return $sheets;
    }

    private function sharedStrings(SafeOoxmlArchive $archive): array
    {
        if (! $archive->has('xl/sharedStrings.xml')) {
            return [];
        }
        $reader = $archive->reader('xl/sharedStrings.xml');
        $strings = [];
        $bytes = 0;
        try {
            while ($reader->read()) {
                if ($reader->nodeType === XMLReader::ELEMENT && $reader->localName === 'si') {
                    $document = $this->xml($reader->readOuterXml());
                    $text = $this->richText($document->documentElement);
                    $bytes += strlen($text);
                    if (count($strings) >= (int) config('wiki_conversion.xlsx.max_shared_strings', 100000) || $bytes > ConversionMemory::limit((int) config('wiki_conversion.xlsx.max_shared_string_bytes', 16777216), 8)) {
                        throw new ConversionException('xlsx_shared_string_resource_limit', true);
                    }
                    $strings[] = $text;
                }
            }
        } finally {
            $reader->close();
        }

        return $strings;
    }

    private function cell(string $xml, array $strings): array
    {
        $document = $this->xml($xml);
        $node = $document->documentElement;
        $coordinate = $node->getAttribute('r');
        if (preg_match('/^[A-Z]{1,3}[1-9][0-9]{0,6}$/D', $coordinate) !== 1) {
            throw new ConversionException('invalid_xlsx_coordinate');
        }
        $type = $node->getAttribute('t') ?: 'n';
        $values = $node->getElementsByTagNameNS('*', 'v');
        $formulas = $node->getElementsByTagNameNS('*', 'f');
        $value = $values->length > 0 ? $values->item(0)->textContent : null;
        if ($type === 's' && $value !== null) {
            if (! ctype_digit($value) || ! array_key_exists((int) $value, $strings)) {
                throw new ConversionException('invalid_xlsx_shared_string');
            }
            $value = $strings[(int) $value];
        } elseif ($type === 'inlineStr') {
            $inline = $node->getElementsByTagNameNS('*', 'is')->item(0);
            $value = $inline instanceof DOMElement ? $this->richText($inline) : '';
        }
        $result = ['coordinate' => $coordinate, 'type' => $type, 'style_index' => $node->hasAttribute('s') ? $node->getAttribute('s') : null];
        if ($formulas->length > 0) {
            $formula = $formulas->item(0);
            $attributes = [];
            foreach ($formula->attributes as $attribute) {
                $attributes[$attribute->nodeName] = $attribute->nodeValue;
            }
            $result['formula'] = $formula->textContent;
            $result['formula_attributes'] = $attributes;
            $result['cached_present'] = $values->length > 0;
            $result['cached_value'] = $value;
        } else {
            $result['value'] = $value;
        }

        return $result;
    }

    private function richText(DOMElement $node): string
    {
        $text = '';
        foreach ($node->getElementsByTagNameNS('*', 't') as $part) {
            if ($part->parentNode->localName !== 'rPh') {
                $text .= $part->textContent;
            }
        }

        return $text;
    }

    private function xml(string $xml): DOMDocument
    {
        if (strlen($xml) > ConversionMemory::limit((int) config('wiki_conversion.xlsx.max_node_bytes', 1048576), 32)) {
            throw new ConversionException('xlsx_node_resource_limit', true);
        }
        $document = new DOMDocument;
        if (! $document->loadXML($xml, LIBXML_NONET | LIBXML_COMPACT)) {
            throw new ConversionException('corrupt_ooxml_xml');
        }

        return $document;
    }
}
