<?php

declare(strict_types=1);

namespace App\Services\Reporting;

use Carbon\CarbonImmutable;
use Illuminate\Support\Collection;
use Illuminate\Validation\ValidationException;

final class ReportWindow
{
    public static function resolve(Collection $data): array
    {
        $to = isset($data['to'])
            ? CarbonImmutable::parse((string) $data['to'], 'UTC')->startOfDay()
            : CarbonImmutable::today('UTC');
        $defaultDays = max(1, (int) config('envai.reporting.default_days', 30));
        $from = isset($data['from'])
            ? CarbonImmutable::parse((string) $data['from'], 'UTC')->startOfDay()
            : $to->subDays($defaultDays - 1);

        if ($from->greaterThan($to)) {
            throw ValidationException::withMessages([
                'from' => ['The start of the range must not be after the end.'],
            ]);
        }

        $maximum = max(1, (int) config('envai.reporting.max_days', 365));

        if ($from->diffInDays($to) + 1 > $maximum) {
            throw ValidationException::withMessages([
                'from' => ['The requested range exceeds the maximum window.'],
            ]);
        }

        return [$from, $to];
    }

    public static function page(Collection $data): int
    {
        return max(1, (int) ($data->get('page') ?? 1));
    }

    public static function perPage(Collection $data, ?int $maximum = null): int
    {
        $maximum ??= (int) config('envai.reporting.max_per_page', 200);

        return min($maximum, max(1, (int) ($data->get('per_page') ?? config('envai.reporting.per_page', 100))));
    }
}
