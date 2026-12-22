<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageGenerationRequestRecord;
use Carbon\CarbonImmutable;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Throwable;

final class ImageSummaryCostResolver
{
    public function __construct(
        private readonly StagedUploadService $stagedUploads,
    ) {}

    public function resolveForProject(string $projectId, array $requestIds): array
    {
        if ($requestIds === []) {
            return [];
        }

        if (! $this->stagedUploads->enabled()) {
            return $this->nullMap($requestIds);
        }

        $records = ImageGenerationRequestRecord::query()
            ->select([
                'id',
                'expires_at',
                'billing_contribution_amount',
                'billing_contribution_currency',
                'billing_contribution_provenance',
            ])
            ->where('project_id', $projectId)
            ->whereIn('id', $requestIds)
            ->whereRaw('expires_at > clock_timestamp()')
            ->get()
            ->keyBy(fn (ImageGenerationRequestRecord $record): string => (string) $record->getKey());

        if ($records->isEmpty()) {
            return $this->nullMap($requestIds);
        }

        $verifiedKeyIds = [];
        foreach ($records as $id => $record) {
            if ($this->extractPricedCost($record) === null) {
                continue;
            }

            if ($this->hasGenerationKey((string) $id)) {
                $verifiedKeyIds[(string) $id] = true;
            }
        }

        if ($verifiedKeyIds === []) {
            return $this->nullMap($requestIds);
        }

        $finalClock = $this->databaseClock();
        if ($finalClock === null) {
            return $this->nullMap($requestIds);
        }

        return $this->mapCosts($records, $finalClock, $verifiedKeyIds);
    }

    private function nullMap(array $requestIds): array
    {
        return array_fill_keys(array_map(static fn (string $id): string => $id, $requestIds), null);
    }

    private function mapCosts(Collection $records, CarbonImmutable $finalClock, ?array $verifiedKeyIds = null): array
    {
        $costs = [];

        if (! $this->stagedUploads->enabled()) {
            foreach ($records as $id => $_record) {
                $costs[(string) $id] = null;
            }

            return $costs;
        }

        foreach ($records as $id => $record) {
            $expiresAt = $record->expires_at;
            if ($expiresAt === null || ! CarbonImmutable::instance($expiresAt)->utc()->isAfter($finalClock)) {
                $costs[(string) $id] = null;

                continue;
            }

            if ($verifiedKeyIds !== null) {
                if (! isset($verifiedKeyIds[(string) $id])) {
                    $costs[(string) $id] = null;

                    continue;
                }
            } elseif (! $this->hasGenerationKey((string) $id)) {
                $costs[(string) $id] = null;

                continue;
            }

            $costs[(string) $id] = $this->extractPricedCost($record);
        }

        return $costs;
    }

    private function databaseClock(): ?CarbonImmutable
    {
        try {
            $row = DB::selectOne('SELECT clock_timestamp() AS clock_timestamp');
            $value = $row->clock_timestamp ?? null;

            if (! is_string($value) && ! $value instanceof \DateTimeInterface) {
                return null;
            }

            return CarbonImmutable::parse((string) $value)->utc();
        } catch (Throwable) {
            return null;
        }
    }

    private function hasGenerationKey(string $requestId): bool
    {
        try {
            $this->stagedUploads->getGenerationKey($requestId);

            return true;
        } catch (Throwable) {
            return false;
        }
    }

    private function extractPricedCost(ImageGenerationRequestRecord $record): ?array
    {
        if ($record->billing_contribution_provenance !== 'priced') {
            return null;
        }

        $currency = $record->billing_contribution_currency;
        if (! is_string($currency)) {
            return null;
        }

        $currency = strtoupper(trim($currency));
        if (preg_match('/^[A-Z]{3}$/', $currency) !== 1 || $currency === MediaBillingAggregateService::UNKNOWN_CURRENCY) {
            return null;
        }

        $raw = $record->billing_contribution_amount;
        if ($raw === null) {
            return null;
        }

        $amount = (string) $raw;
        if (preg_match('/^\d+(?:\.\d+)?$/', $amount) !== 1) {
            return null;
        }

        return [
            'amount' => $amount,
            'currency' => $currency,
        ];
    }
}
