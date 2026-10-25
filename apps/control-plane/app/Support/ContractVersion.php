<?php

declare(strict_types=1);

namespace App\Support;

use App\Services\Wiki\WikiException;
use Illuminate\Http\Request;

final class ContractVersion
{
    public const HEADER = 'X-Envai-Contract-Version';

    public static function selected(Request $request): int
    {
        $values = $request->headers->all(self::HEADER);
        if ($values === []) {
            return 2;
        }
        if (count($values) !== 1 || ! in_array($values[0], ['2', '3'], true)) {
            throw new WikiException('unsupported_contract_version', 400, 'Select exactly one supported contract version.', ['Vary' => self::HEADER]);
        }

        return (int) $values[0];
    }

    public static function upgradeRequired(): never
    {
        throw new WikiException('contract_upgrade_required', 426, 'Upgrade to contract version 3 for this resource.', ['X-Envai-Required-Contract-Version' => '3', 'Vary' => self::HEADER]);
    }

    public static function assertNumericCosts(array $data): void
    {
        foreach ($data as $key => $value) {
            if (in_array($key, ['cost', 'cost_usd', 'chat_cost'], true) && ((! is_int($value) && ! is_float($value)) || ! is_finite((float) $value) || (float) $value < 0)) {
                self::upgradeRequired();
            }
            if (is_array($value)) {
                self::assertNumericCosts($value);
            }
        }
    }
}
