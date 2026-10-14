<?php

declare(strict_types=1);

namespace App\Services\Wiki;

final class DecimalAmount
{
    public static function normalize(string $amount): string
    {
        if (! preg_match('/^(0|[1-9][0-9]{0,17})(?:\.([0-9]{1,12}))?$/D', $amount, $match)) {
            throw new WikiException('invalid_cost_amount', 422);
        }

        return $match[1].'.'.str_pad($match[2] ?? '', 12, '0');
    }

    public static function add(string $left, string $right): string
    {
        $a = strrev(str_replace('.', '', self::normalize($left)));
        $b = strrev(str_replace('.', '', self::normalize($right)));
        $carry = 0;
        $result = '';
        for ($i = 0, $length = max(strlen($a), strlen($b)); $i < $length || $carry > 0; $i++) {
            $value = (int) ($a[$i] ?? '0') + (int) ($b[$i] ?? '0') + $carry;
            $result .= (string) ($value % 10);
            $carry = intdiv($value, 10);
        }
        $digits = str_pad(strrev($result), 13, '0', STR_PAD_LEFT);

        return self::normalize(substr($digits, 0, -12).'.'.substr($digits, -12));
    }
}
