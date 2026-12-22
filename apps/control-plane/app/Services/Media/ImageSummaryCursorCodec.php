<?php

declare(strict_types=1);

namespace App\Services\Media;

use Carbon\CarbonImmutable;
use DateTimeInterface;
use DateTimeZone;

final class ImageSummaryCursorCodec
{
    public static function encode(DateTimeInterface $createdAt, string $id): string
    {
        $json = json_encode([
            'created_at' => CarbonImmutable::instance($createdAt)->utc()->format('Y-m-d\TH:i:sP'),
            'id' => $id,
        ], JSON_THROW_ON_ERROR);

        return rtrim(strtr(base64_encode($json), '+/', '-_'), '=');
    }

    public static function decode(string $cursor): ?array
    {
        if (preg_match('/^[A-Za-z0-9_-]+$/', $cursor) !== 1) {
            return null;
        }

        $padded = strtr($cursor, '-_', '+/');
        $remainder = strlen($padded) % 4;
        if ($remainder === 1) {
            return null;
        }

        if ($remainder !== 0) {
            $padded .= str_repeat('=', 4 - $remainder);
        }

        $decoded = base64_decode($padded, true);
        if ($decoded === false) {
            return null;
        }

        $payload = json_decode($decoded, true);
        if (! is_array($payload) || array_keys($payload) !== ['created_at', 'id']) {
            return null;
        }

        if (! is_string($payload['created_at']) || ! is_string($payload['id'])) {
            return null;
        }

        $createdAt = self::parseRfc3339($payload['created_at']);
        if ($createdAt === null) {
            return null;
        }

        if (preg_match('/^igr_[0-7][0-9A-HJKMNP-TV-Z]{25}$/', $payload['id']) !== 1) {
            return null;
        }

        if (self::encode($createdAt, $payload['id']) !== $cursor) {
            return null;
        }

        return [$createdAt->utc(), $payload['id']];
    }

    public static function parseRfc3339(string $value): ?CarbonImmutable
    {
        if (preg_match('/^(\d{4})-(\d{2})-(\d{2})[Tt](\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,6}))?([Zz]|[+-]\d{2}:\d{2})$/', $value, $matches) !== 1) {
            return null;
        }

        $year = (int) $matches[1];
        $month = (int) $matches[2];
        $day = (int) $matches[3];
        $hour = (int) $matches[4];
        $minute = (int) $matches[5];
        $second = (int) $matches[6];
        $fraction = $matches[7] ?? '';
        $offset = $matches[8];

        if (! checkdate($month, $day, $year) || $hour > 23 || $minute > 59 || $second > 59) {
            return null;
        }

        if (strtoupper($offset) === 'Z') {
            $timezone = 'UTC';
        } else {
            $offsetHour = (int) substr($offset, 1, 2);
            $offsetMinute = (int) substr($offset, 4, 2);

            if ($offsetHour > 23 || $offsetMinute > 59 || $offset === '-00:00') {
                return null;
            }

            $timezone = $offset;
        }

        $microseconds = $fraction === '' ? 0 : (int) str_pad($fraction, 6, '0', STR_PAD_RIGHT);

        $parsed = CarbonImmutable::create($year, $month, $day, $hour, $minute, $second, new DateTimeZone($timezone));
        if ($parsed === null) {
            return null;
        }

        if ($microseconds !== 0) {
            $parsed = $parsed->addMicroseconds($microseconds);
        }

        if ($parsed->year !== $year
            || $parsed->month !== $month
            || $parsed->day !== $day
            || $parsed->hour !== $hour
            || $parsed->minute !== $minute
            || $parsed->second !== $second
            || $parsed->microsecond !== $microseconds
        ) {
            return null;
        }

        return $parsed->utc();
    }
}
