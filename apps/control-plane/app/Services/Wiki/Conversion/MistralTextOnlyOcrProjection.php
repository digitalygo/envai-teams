<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

final class MistralTextOnlyOcrProjection
{
    public const MAX_TEXT_BYTES = 8388608;

    private const MAX_URL_CANDIDATES = 512;

    private const MAX_URL_CANDIDATE_BYTES = 4096;

    public function project(array $response, ?int $expectedSourcePages = null, ?string $privateDocumentUrl = null): string
    {
        $pages = $response['pages'] ?? null;
        $usage = $response['usage_info'] ?? null;
        if (! is_array($pages) || $pages === [] || ! is_array($usage) || ($expectedSourcePages !== null && $expectedSourcePages < 1)) {
            throw new ConversionException('invalid_text_only_ocr_response');
        }
        $reportedCount = $usage['pages_processed'] ?? null;
        if (! is_int($reportedCount) || $reportedCount !== count($pages) || ($expectedSourcePages !== null && $expectedSourcePages !== count($pages))) {
            throw new ConversionException('incomplete_text_only_ocr_pages');
        }
        foreach ($pages as $page) {
            if (! is_array($page) || ! is_int($page['index'] ?? null) || ! is_string($page['markdown'] ?? null) || (isset($page['images']) && ! is_array($page['images']))) {
                throw new ConversionException('invalid_text_only_ocr_response');
            }
        }
        usort($pages, fn (array $left, array $right) => $left['index'] <=> $right['index']);
        $totalBytes = 0;
        $urlCandidateCount = 0;
        $sanitizedPages = [];
        foreach ($pages as $ordinal => $page) {
            if ($page['index'] !== $ordinal) {
                throw new ConversionException('incomplete_text_only_ocr_pages');
            }
            foreach ($page['images'] ?? [] as $image) {
                if (! is_array($image) || (isset($image['image_base64']) && ! is_string($image['image_base64']))) {
                    throw new ConversionException('invalid_text_only_ocr_response');
                }
                if (($image['image_base64'] ?? '') !== '') {
                    throw new ConversionException('text_only_ocr_image_asset_present');
                }
            }
            $totalBytes += strlen($page['markdown']);
            if ($totalBytes > self::MAX_TEXT_BYTES) {
                throw new ConversionException('text_only_ocr_output_limit_exceeded', true);
            }
            $sanitizedPages[] = $this->sanitize($page['markdown'], $privateDocumentUrl, $urlCandidateCount);
        }
        $text = implode("\n\n", $sanitizedPages);
        if (strlen($text) > self::MAX_TEXT_BYTES) {
            throw new ConversionException('text_only_ocr_output_limit_exceeded', true);
        }
        if (trim($text) === '') {
            throw new ConversionException('text_only_ocr_text_empty');
        }

        return $text;
    }

    private function sanitize(string $markdown, ?string $privateDocumentUrl, int &$urlCandidateCount): string
    {
        if (! mb_check_encoding($markdown, 'UTF-8')) {
            throw new ConversionException('text_only_ocr_invalid_utf8');
        }
        if (preg_match('#<(?:img|a|source|video|audio|iframe|embed|object)\b#i', $markdown) === 1) {
            throw new ConversionException('text_only_ocr_link_rejected');
        }
        $text = $this->replace('/^\[(?:[^\]]+)\]:\s*\S+.*$/m', '', $markdown);
        $text = $this->replace('/!\[([^\]]*)\]\([^)]*\)/', '$1', $text);
        $text = $this->replace('/!\[([^\]]*)\]\[[^\]]*\]/', '$1', $text);
        $text = $this->replace('/\[([^\[\]]+)\]\([^)]*\)/', '$1', $text);
        $text = $this->replace('/\[([^\]]+)\]\[[^\]]*\]/', '$1', $text);
        if (str_contains($text, '](') || str_contains($text, '![') || str_contains($text, '][')) {
            throw new ConversionException('text_only_ocr_link_rejected');
        }
        if (preg_match('#\bdata:image/#i', $text) === 1 || preg_match('#\bdata:[^\s;]+;base64,#i', $text) === 1) {
            throw new ConversionException('text_only_ocr_link_rejected');
        }
        if ($privateDocumentUrl !== null && $privateDocumentUrl !== '' && str_contains($text, $privateDocumentUrl)) {
            throw new ConversionException('text_only_ocr_private_url_leak');
        }
        $this->assertNoCredentialUrls($text, $urlCandidateCount);

        return $text;
    }

    private function assertNoCredentialUrls(string $text, int &$candidateCount): void
    {
        $length = strlen($text);
        $offset = 0;
        while ($offset < $length) {
            $matched = preg_match('#https?://#i', $text, $match, PREG_OFFSET_CAPTURE, $offset);
            if ($matched === false) {
                throw new ConversionException('invalid_text_only_ocr_response');
            }
            if ($matched === 0) {
                break;
            }
            $start = $match[0][1];
            $candidateCount++;
            if ($candidateCount > self::MAX_URL_CANDIDATES) {
                throw new ConversionException('text_only_ocr_private_url_leak');
            }
            $limit = min($length, $start + self::MAX_URL_CANDIDATE_BYTES);
            $end = $limit;
            for ($i = $start; $i < $limit; $i++) {
                if ($this->isAsciiWhitespace($text[$i])) {
                    $end = $i;
                    break;
                }
            }
            if ($end === $limit && $limit < $length && ! $this->isAsciiWhitespace($text[$limit])) {
                throw new ConversionException('text_only_ocr_private_url_leak');
            }
            $this->assertPublicUrlCandidate(substr($text, $start, $end - $start));
            $offset = $end;
        }
    }

    private function isAsciiWhitespace(string $byte): bool
    {
        return $byte === ' ' || $byte === "\t" || $byte === "\n" || $byte === "\r" || $byte === "\v" || $byte === "\f";
    }

    private function assertPublicUrlCandidate(string $candidate): void
    {
        if ($candidate === '' || substr_count($candidate, '://') !== 1) {
            throw new ConversionException('text_only_ocr_private_url_leak');
        }
        $candidateLength = strlen($candidate);
        for ($i = 0; $i < $candidateLength; $i++) {
            $byte = $candidate[$i];
            $ordinal = ord($byte);
            if ($ordinal < 32 || $ordinal === 127 || $byte === '\\' || $byte === '%' || $byte === '<' || $byte === '>' || $byte === '"' || $byte === "'" || $byte === '`') {
                throw new ConversionException('text_only_ocr_private_url_leak');
            }
        }
        if (stripos($candidate, 'https://') === 0) {
            $schemeLength = 8;
        } elseif (stripos($candidate, 'http://') === 0) {
            $schemeLength = 7;
        } else {
            throw new ConversionException('text_only_ocr_private_url_leak');
        }
        $rest = substr($candidate, $schemeLength);
        $restLength = strlen($rest);
        $authorityEnd = $restLength;
        for ($i = 0; $i < $restLength; $i++) {
            if ($rest[$i] === '/' || $rest[$i] === '?' || $rest[$i] === '#') {
                $authorityEnd = $i;
                break;
            }
        }
        $authority = substr($rest, 0, $authorityEnd);
        $tail = $authorityEnd < $restLength ? substr($rest, $authorityEnd) : '';
        if ($authority === '' || str_contains($authority, '@') || str_contains($authority, ';') || str_contains($authority, '=')) {
            throw new ConversionException('text_only_ocr_private_url_leak');
        }
        $fragmentPosition = strpos($tail, '#');
        if ($fragmentPosition !== false) {
            if (substr($tail, $fragmentPosition + 1) !== '') {
                throw new ConversionException('text_only_ocr_private_url_leak');
            }
            $tail = substr($tail, 0, $fragmentPosition);
        }
        $path = $tail;
        $queryPosition = strpos($tail, '?');
        if ($queryPosition !== false) {
            $path = substr($tail, 0, $queryPosition);
            $this->assertPublicQuery(substr($tail, $queryPosition + 1));
        }
        if (str_contains($path, ';') || str_contains($path, '=') || str_contains($path, '?') || str_contains($path, '#')) {
            throw new ConversionException('text_only_ocr_private_url_leak');
        }
    }

    private function assertPublicQuery(string $query): void
    {
        if ($query === '' || str_contains($query, '?') || str_contains($query, '#') || str_contains($query, ';')) {
            throw new ConversionException('text_only_ocr_private_url_leak');
        }
        $length = strlen($query);
        $start = 0;
        while ($start <= $length) {
            $separator = strpos($query, '&', $start);
            $end = $separator === false ? $length : $separator;
            $segment = substr($query, $start, $end - $start);
            if ($segment === '' || substr_count($segment, '=') !== 1) {
                throw new ConversionException('text_only_ocr_private_url_leak');
            }
            $name = substr($segment, 0, strpos($segment, '='));
            if ($name !== 'lang' && $name !== 'q') {
                throw new ConversionException('text_only_ocr_private_url_leak');
            }
            if ($separator === false) {
                break;
            }
            $start = $separator + 1;
        }
    }

    private function replace(string $pattern, string $replacement, string $text): string
    {
        $replaced = preg_replace($pattern, $replacement, $text);
        if (! is_string($replaced)) {
            throw new ConversionException('invalid_text_only_ocr_response');
        }

        return $replaced;
    }
}
