<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Models\ApiKey;
use App\Models\Project;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

trait SettledCustomerSpendFixtures
{
    protected function recordCustomerSettlement(Project $project, ApiKey $key, string $invocationId, ?string $amount): void
    {
        DB::table('billing_reservations')->insert([
            'id' => 'bres_'.Str::ulid(),
            'company_id' => $project->company_id,
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'origin_type' => 'turn',
            'origin_id' => 'cmpl_eur_report',
            'source_kind' => 'ai_invocation',
            'source_id' => $invocationId,
            'invocation_id' => $invocationId,
            'currency' => 'EUR',
            'max_amount' => '10.000000000000',
            'settled_amount' => $amount,
            'source_currency' => 'USD',
            'status' => $amount === null ? 'unknown' : 'settled',
            'idempotency_key' => $invocationId,
            'held_at' => now(),
            'settled_at' => $amount === null ? null : now(),
            'unknown_at' => $amount === null ? now() : null,
        ]);
    }

    protected function recordCustomerMediaAggregate(Project $project, ApiKey $key, string $day, string $amount, int $settledCount): void
    {
        DB::table('billing_media_aggregates')->insert([
            'id' => 'bma_'.Str::ulid(),
            'company_id' => $project->company_id,
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'admission_day' => $day,
            'currency' => 'EUR',
            'cost_category' => 'image_generation',
            'priced_total' => $amount,
            'priced_observations' => $settledCount,
            'unknown_observations' => $settledCount === 0 ? 1 : 0,
        ]);
    }
}
