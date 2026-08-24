<?php

declare(strict_types=1);

namespace App\Services\Pdf\Contracts;

interface PdfConverter
{
    public function convert(string $content, string $filename): string;
}
