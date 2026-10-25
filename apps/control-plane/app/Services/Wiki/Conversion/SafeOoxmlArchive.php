<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use XMLReader;
use ZipArchive;

final class SafeOoxmlArchive
{
    private ZipArchive $zip;

    private array $temporaryPaths = [];

    public function __construct(string $path, private int $maxExpandedBytes = 2000000000, private int $maxEntries = 100000, private int $maxPartBytes = 8388608)
    {
        $this->maxPartBytes = ConversionMemory::limit($this->maxPartBytes, 32);
        $this->zip = new ZipArchive;
        if ($this->zip->open($path, ZipArchive::RDONLY) !== true) {
            throw new ConversionException('invalid_or_encrypted_ooxml');
        }
        if ($this->zip->numFiles > $this->maxEntries) {
            throw new ConversionException('ooxml_entry_resource_limit', true);
        }
        $expanded = 0;
        $names = [];
        for ($index = 0; $index < $this->zip->numFiles; $index++) {
            $entry = $this->zip->statIndex($index);
            $name = $entry['name'];
            if (isset($names[$name]) || str_starts_with($name, '/') || str_contains($name, '\\') || in_array('..', explode('/', $name), true) || ($entry['encryption_method'] ?? 0) !== 0) {
                throw new ConversionException('unsafe_ooxml_entry');
            }
            $names[$name] = true;
            if (preg_match('/(^|\/)(vbaProject\.bin|encryptedPackage)$/i', $name) === 1) {
                throw new ConversionException('unsupported_macro_or_encrypted_document');
            }
            $expanded += $entry['size'];
            if ($expanded > $this->maxExpandedBytes || $entry['size'] > $this->maxPartBytes || ($entry['size'] > 1048576 && $entry['size'] > max(1, $entry['comp_size']) * 1000)) {
                throw new ConversionException('ooxml_expansion_resource_limit', true);
            }
        }
    }

    public function has(string $name): bool
    {
        return $this->zip->locateName($name) !== false;
    }

    public function reader(string $name): XMLReader
    {
        $source = $this->zip->getStream($name);
        if ($source === false) {
            throw new ConversionException('missing_ooxml_part');
        }
        $path = TemporaryDocument::create();
        $this->temporaryPaths[] = $path;
        $target = fopen($path, 'wb');
        $read = 0;
        $tail = '';
        try {
            while (! feof($source)) {
                $bytes = fread($source, 65536);
                if ($bytes === false) {
                    throw new ConversionException('corrupt_ooxml_part');
                }
                $read += strlen($bytes);
                if ($read > $this->maxPartBytes) {
                    throw new ConversionException('ooxml_expansion_resource_limit', true);
                }
                if (preg_match('/<!\s*(DOCTYPE|ENTITY)/i', $tail.$bytes) === 1 || str_contains($bytes, "\0")) {
                    throw new ConversionException('unsafe_ooxml_xml');
                }
                $tail = substr($bytes, -32);
                TemporaryDocument::write($target, $bytes);
            }
        } finally {
            fclose($source);
            fclose($target);
        }
        $reader = new XMLReader;
        if (! $reader->open($path, null, LIBXML_NONET | LIBXML_COMPACT)) {
            throw new ConversionException('corrupt_ooxml_xml');
        }
        $reader->setParserProperty(XMLReader::LOADDTD, false);
        $reader->setParserProperty(XMLReader::SUBST_ENTITIES, false);
        $reader->setParserProperty(XMLReader::VALIDATE, false);

        return $reader;
    }

    public function close(): void
    {
        foreach ($this->temporaryPaths as $path) {
            if (is_file($path)) {
                unlink($path);
            }
        }
        $this->temporaryPaths = [];
        $this->zip->close();
    }
}
