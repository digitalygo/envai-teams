<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Services\Wiki\WikiException;

final class DirectTextInspector
{
    public const MAX_RAW_BYTES = 400003;

    public const MAX_UNICODE_CHARS = 100000;

    public const DIRECT_FORMATS = [
        'txt' => 'text/plain',
        'md' => 'text/markdown',
    ];

    public function validate(string $bytes): string
    {
        if (strlen($bytes) > self::MAX_RAW_BYTES || strlen($bytes) > $this->rawLimit()) {
            throw new WikiException('attachment_direct_text_invalid', 422);
        }
        if (str_contains($bytes, "\x00")) {
            throw new WikiException('attachment_direct_text_invalid', 422);
        }
        if (str_starts_with($bytes, "\xEF\xBB\xBF")) {
            $bytes = substr($bytes, 3);
        }
        if (! mb_check_encoding($bytes, 'UTF-8')) {
            throw new WikiException('attachment_direct_text_invalid', 422);
        }
        if (preg_match('/[\x00-\x08\x0B\x0C\x0E-\x1F\x7F]/u', $bytes) === 1) {
            throw new WikiException('attachment_direct_text_invalid', 422);
        }
        $normalized = str_replace(["\r\n", "\r"], "\n", $bytes);
        if (mb_strlen($normalized, 'UTF-8') > self::MAX_UNICODE_CHARS || preg_match('/\S/u', $normalized) !== 1) {
            throw new WikiException('attachment_direct_text_invalid', 422);
        }

        return $normalized;
    }

    public function isDirectCandidate(object $source): bool
    {
        $format = $source->metadata['format'] ?? null;
        if (! is_string($format) || ! isset(self::DIRECT_FORMATS[$format])) {
            return false;
        }

        return $source->mime_type === self::DIRECT_FORMATS[$format] && in_array($source->mode ?? 'native', ['native', null], true);
    }

    private function rawLimit(): int
    {
        return min(self::MAX_RAW_BYTES, max(1, (int) config('chat_attachments.max_original_bytes', self::MAX_RAW_BYTES)));
    }
}
