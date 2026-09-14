<?php

declare(strict_types=1);

namespace App\Services\Media;

use DateTimeInterface;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;

final class MediaClock
{
    public function deadline(int $seconds): array
    {
        $row = DB::selectOne(
            "select t0, t0 + make_interval(secs => ?) as expires_at
             from (select date_trunc('second', clock_timestamp()) as t0) as clock",
            [$seconds],
        );

        return [Carbon::parse($row->t0), Carbon::parse($row->expires_at)];
    }

    public function now(): Carbon
    {
        $row = DB::selectOne("select date_trunc('second', clock_timestamp()) as t0");

        return Carbon::parse($row->t0);
    }

    public function isActive(?DateTimeInterface $expiresAt): bool
    {
        if ($expiresAt === null) {
            return false;
        }

        return $this->now()->lessThan($expiresAt);
    }
}
