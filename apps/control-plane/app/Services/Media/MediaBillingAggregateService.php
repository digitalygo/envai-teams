<?php

declare(strict_types=1);

namespace App\Services\Media;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\MediaBillingAggregate;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Billing\Integration\BillingIntegrationService;
use Closure;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use LogicException;

final class MediaBillingAggregateService
{
    public const CATEGORY_IMAGE_GENERATION = 'image_generation';

    public const UNKNOWN_CURRENCY = 'XXX';

    private const array TERMINAL_STATUSES = ['succeeded', 'failed', 'cancelled'];

    public function captureUnknown(ImageGenerationRequestRecord $request): void
    {
        $this->applyContribution(
            $request,
            fn (ImageGenerationRequestRecord $locked): ?array => $this->contribution($locked, null, self::UNKNOWN_CURRENCY, 'unknown'),
        );
    }

    public function clearContribution(ImageGenerationRequestRecord $request): void
    {
        DB::transaction(function () use ($request): void {
            $locked = ImageGenerationRequestRecord::query()
                ->whereKey($request->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return;
            }

            $contribution = $this->currentContribution($locked);

            if ($contribution === null) {
                return;
            }

            $aggregate = $this->lockGroup($contribution);
            $this->adjustGroup($aggregate, $contribution, false);

            $locked->forceFill([
                'billing_contribution_amount' => null,
                'billing_contribution_currency' => null,
                'billing_contribution_category' => null,
                'billing_contribution_provenance' => null,
            ])->save();

            $request->setRawAttributes($locked->getAttributes(), true);
        });
    }

    public function reconcile(ImageGenerationRequestRecord $request): void
    {
        $this->applyContribution(
            $request,
            function (ImageGenerationRequestRecord $locked): ?array {
                $status = $locked->status instanceof \BackedEnum ? $locked->status->value : $locked->status;
                if (in_array($status, self::TERMINAL_STATUSES, true)) {
                    app(FallbackBillingPolicy::class)->freezeIfEligible($locked);
                }

                return $this->pricedContribution($locked);
            },
        );

        $status = $request->status instanceof \BackedEnum ? $request->status->value : $request->status;

        if (in_array($status, self::TERMINAL_STATUSES, true)) {
            app(BillingIntegrationService::class)->settleMediaGeneration((string) $request->getKey());
        }
    }

    public static function decimalFromMicros(int|string $micros): ?string
    {
        $value = (string) $micros;

        if (! preg_match('/^\d+$/', $value)) {
            return null;
        }

        $digits = ltrim($value, '0');
        $digits = $digits === '' ? '0' : $digits;
        $whole = strlen($digits) > 6 ? substr($digits, 0, -6) : '0';
        $fraction = str_pad(substr($digits, -6), 6, '0', STR_PAD_LEFT);

        return $whole.'.'.$fraction.'000000';
    }

    private function pricedContribution(ImageGenerationRequestRecord $request): ?array
    {
        if (! is_string($request->project_id) || $request->project_id === '' || ! is_string($request->api_key_id) || $request->api_key_id === '') {
            return null;
        }

        $requestId = (string) $request->getKey();
        $submitted = ImageGenerationAttemptRecord::query()
            ->where('request_id', $requestId)
            ->where(function ($query): void {
                $query->whereNotNull('submitted_at')
                    ->orWhereNotNull('provider_request_id')
                    ->orWhereNotNull('provider_job_id')
                    ->orWhereNotNull('price_amount_micros')
                    ->orWhereIn('status', ['submitted', 'queued', 'processing', 'succeeded']);
            })
            ->get(['id', 'price_amount_micros', 'price_currency']);

        if ($submitted->isEmpty()) {
            return $this->contribution($request, null, self::UNKNOWN_CURRENCY, 'unknown');
        }

        $unfinished = ImageGenerationAttemptRecord::query()
            ->where('request_id', $requestId)
            ->whereNotIn('status', self::TERMINAL_STATUSES)
            ->exists();

        $unpriced = $submitted->contains(fn (ImageGenerationAttemptRecord $attempt): bool => $attempt->price_amount_micros === null);
        $invalidCurrency = $submitted->contains(fn (ImageGenerationAttemptRecord $attempt): bool => ! is_string($attempt->price_currency) || trim($attempt->price_currency) === '');
        $currencies = $submitted
            ->map(fn (ImageGenerationAttemptRecord $attempt): string => is_string($attempt->price_currency) ? strtoupper(trim($attempt->price_currency)) : '')
            ->filter(fn (string $currency): bool => $currency !== '')
            ->unique()
            ->values();

        if ($unfinished || $unpriced || $invalidCurrency || $currencies->count() !== 1) {
            return $this->contribution($request, null, self::UNKNOWN_CURRENCY, 'unknown');
        }

        $currency = $currencies->first();
        $totalMicros = DB::table('image_generation_attempts')
            ->whereIn('id', $submitted->modelKeys())
            ->selectRaw('CAST(SUM(price_amount_micros) AS TEXT) AS total_micros')
            ->first()?->total_micros;
        $amount = is_string($totalMicros) ? self::decimalFromMicros($totalMicros) : null;

        if ($amount === null || ! is_string($currency) || ! preg_match('/^[A-Z]{3}$/', $currency) || $currency === self::UNKNOWN_CURRENCY) {
            return $this->contribution($request, null, self::UNKNOWN_CURRENCY, 'unknown');
        }

        return $this->contribution($request, $amount, $currency, 'priced');
    }

    private function contribution(
        ImageGenerationRequestRecord $request,
        ?string $amount,
        string $currency,
        string $provenance,
    ): array {
        $projectId = $request->project_id;
        $apiKeyId = $request->api_key_id;
        $createdAt = $request->created_at;

        if (! is_string($projectId) || $projectId === '' || ! is_string($apiKeyId) || $apiKeyId === '' || $createdAt === null) {
            throw new LogicException('Media billing requires project, API key, and admission time provenance.');
        }

        return [
            'project_id' => $projectId,
            'api_key_id' => $apiKeyId,
            'admission_day' => $createdAt->copy()->utc()->toDateString(),
            'currency' => $currency,
            'cost_category' => self::CATEGORY_IMAGE_GENERATION,
            'provenance' => $provenance,
            'amount' => $amount,
        ];
    }

    /**
     * @param  Closure(ImageGenerationRequestRecord): ?array<string, mixed>  $resolve
     */
    private function applyContribution(ImageGenerationRequestRecord $request, Closure $resolve): void
    {
        DB::transaction(function () use ($request, $resolve): void {
            $locked = ImageGenerationRequestRecord::query()
                ->whereKey($request->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return;
            }

            $new = $resolve($locked);

            if ($new === null) {
                return;
            }

            $old = $this->currentContribution($locked);

            if ($old !== null && $this->sameContribution($old, $new)) {
                return;
            }

            if ($old !== null && $this->sameGroup($old, $new)) {
                $this->updateSameGroup($old, $new);
            } else {
                $changes = [];

                if ($old !== null) {
                    $changes[] = ['contribution' => $old, 'add' => false];
                }

                $changes[] = ['contribution' => $new, 'add' => true];
                usort($changes, fn (array $left, array $right): int => strcmp(
                    $this->groupSortKey($left['contribution']),
                    $this->groupSortKey($right['contribution']),
                ));

                foreach ($changes as $change) {
                    $aggregate = $this->lockGroup($change['contribution']);
                    $this->adjustGroup($aggregate, $change['contribution'], $change['add']);
                }
            }

            $locked->forceFill([
                'billing_contribution_amount' => $new['amount'],
                'billing_contribution_currency' => $new['currency'],
                'billing_contribution_category' => $new['cost_category'],
                'billing_contribution_provenance' => $new['provenance'],
            ])->save();

            $request->setRawAttributes($locked->getAttributes(), true);
        });
    }

    private function currentContribution(ImageGenerationRequestRecord $request): ?array
    {
        $provenance = $request->billing_contribution_provenance;
        $currency = $request->billing_contribution_currency;
        $category = $request->billing_contribution_category;

        if ($provenance === null && $currency === null && $category === null) {
            return null;
        }

        if (! in_array($provenance, ['priced', 'unknown'], true) || ! is_string($currency) || ! is_string($category)) {
            throw new LogicException('Media billing contribution marker is inconsistent.');
        }

        $amount = $request->billing_contribution_amount;

        if (($provenance === 'priced' && ! is_string($amount)) || ($provenance === 'unknown' && $amount !== null)) {
            throw new LogicException('Media billing contribution amount does not match its provenance.');
        }

        return [
            'project_id' => (string) $request->project_id,
            'api_key_id' => (string) $request->api_key_id,
            'admission_day' => $request->created_at->copy()->utc()->toDateString(),
            'currency' => $currency,
            'cost_category' => $category,
            'provenance' => $provenance,
            'amount' => $amount,
        ];
    }

    private function sameContribution(array $left, array $right): bool
    {
        return $this->sameGroup($left, $right)
            && $left['provenance'] === $right['provenance']
            && $left['amount'] === $right['amount'];
    }

    private function sameGroup(array $left, array $right): bool
    {
        return $left['project_id'] === $right['project_id']
            && $left['api_key_id'] === $right['api_key_id']
            && $left['admission_day'] === $right['admission_day']
            && $left['currency'] === $right['currency']
            && $left['cost_category'] === $right['cost_category'];
    }

    private function updateSameGroup(array $old, array $new): void
    {
        if ($old['provenance'] !== 'priced' || $new['provenance'] !== 'priced') {
            $aggregate = $this->lockGroup($new);
            $this->adjustGroup($aggregate, $old, false);
            $this->adjustGroup($aggregate, $new, true);

            return;
        }

        $aggregate = $this->lockGroup($new);
        DB::update(
            'UPDATE media_billing_aggregates SET priced_total = priced_total + CAST(? AS NUMERIC(30,12)) - CAST(? AS NUMERIC(30,12)), updated_at = ? WHERE id = ?',
            [$new['amount'], $old['amount'], now(), $aggregate->getKey()],
        );
    }

    private function adjustGroup(MediaBillingAggregate $aggregate, array $contribution, bool $add): void
    {
        $factor = $add ? 1 : -1;
        $amount = $contribution['provenance'] === 'priced' ? $contribution['amount'] : '0.000000000000';
        $pricedCount = $contribution['provenance'] === 'priced' ? $factor : 0;
        $unknownCount = $contribution['provenance'] === 'unknown' ? $factor : 0;

        DB::update(
            'UPDATE media_billing_aggregates SET priced_total = priced_total + CAST(? AS NUMERIC(30,12)), priced_observations = priced_observations + ?, unknown_observations = unknown_observations + ?, updated_at = ? WHERE id = ?',
            [$add ? $amount : '-'.$amount, $pricedCount, $unknownCount, now(), $aggregate->getKey()],
        );
    }

    private function groupSortKey(array $contribution): string
    {
        return implode("\0", [
            $contribution['project_id'],
            $contribution['api_key_id'],
            $contribution['admission_day'],
            $contribution['currency'],
            $contribution['cost_category'],
        ]);
    }

    private function lockGroup(array $contribution): MediaBillingAggregate
    {
        $now = now();
        DB::table('media_billing_aggregates')->insertOrIgnore([
            'id' => 'mba_'.(string) Str::ulid(),
            'project_id' => $contribution['project_id'],
            'api_key_id' => $contribution['api_key_id'],
            'admission_day' => $contribution['admission_day'],
            'currency' => $contribution['currency'],
            'cost_category' => $contribution['cost_category'],
            'priced_total' => '0.000000000000',
            'priced_observations' => 0,
            'unknown_observations' => 0,
            'created_at' => $now,
            'updated_at' => $now,
        ]);

        return MediaBillingAggregate::query()
            ->where('project_id', $contribution['project_id'])
            ->where('api_key_id', $contribution['api_key_id'])
            ->where('admission_day', $contribution['admission_day'])
            ->where('currency', $contribution['currency'])
            ->where('cost_category', $contribution['cost_category'])
            ->lockForUpdate()
            ->firstOrFail();
    }
}
