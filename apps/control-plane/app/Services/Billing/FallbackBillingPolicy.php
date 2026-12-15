<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Media\MediaClock;
use App\Services\Media\StagedUploadService;
use Brick\Math\BigInteger;
use Carbon\CarbonImmutable;
use Illuminate\Support\Collection;
use Throwable;

final readonly class FallbackBillingPolicy
{
    public const string POLICY_KEY = '_envai_billing_policy';

    public const string VERSION = 'verified-fallback-v1';

    public const string SCOPE = 'verified_components';

    private const array PRICE_OBSERVATION_STAGES = [
        'submit_ack',
        'submit_4xx',
        'submit_status',
        'lifecycle_non_terminal',
        'terminal_succeeded',
        'terminal_failed',
    ];

    private const array ALLOWED_CERTAINTY_ORIGINS = [
        'provider_webhook',
        'provider_poll',
        'provider_submit_4xx',
        'provider_submit_status',
    ];

    public function __construct(
        private readonly ?MediaClock $clock = null,
        private readonly ?StagedUploadService $stagedUploads = null,
    ) {}

    public static function initialPin(): array
    {
        return [
            'version' => self::VERSION,
        ];
    }

    public static function attemptFailureMarker(string $origin, bool $priceEvidenceRejected = false): array
    {
        $marker = [
            'provider_confirmed_failure' => true,
            'certainty_origin' => $origin,
        ];

        if ($priceEvidenceRejected) {
            $marker['price_evidence_rejected'] = true;
        }

        return $marker;
    }

    public static function rejectedPriceEvidenceMarker(): array
    {
        return [
            'price_evidence_rejected' => true,
        ];
    }

    public static function mergeAttemptMarker(
        ?array $existingBreakdown,
        ?array $priceObservation = null,
        bool $priceEvidenceRejected = false,
        bool $providerConfirmedFailure = false,
        ?string $certaintyOrigin = null,
        bool $clearRejectedOnSettledPrice = false,
    ): array {
        $breakdown = is_array($existingBreakdown) ? $existingBreakdown : [];
        $marker = is_array($breakdown[self::POLICY_KEY] ?? null) ? $breakdown[self::POLICY_KEY] : [];

        if ($clearRejectedOnSettledPrice) {
            unset($marker['price_evidence_rejected']);
        } elseif (($marker['price_evidence_rejected'] ?? false) === true || $priceEvidenceRejected) {
            $marker['price_evidence_rejected'] = true;
        }

        $observation = $priceObservation ?? ($marker['price_observation'] ?? null);
        if (is_array($observation)) {
            $marker['price_observation'] = self::normalizedPriceObservation($observation);
        } else {
            unset($marker['price_observation']);
        }

        if ($providerConfirmedFailure) {
            $marker['provider_confirmed_failure'] = true;
            $marker['certainty_origin'] = $certaintyOrigin ?? 'provider_confirmed_failure';
        }

        if ($marker !== []) {
            $breakdown[self::POLICY_KEY] = $marker;
        } else {
            unset($breakdown[self::POLICY_KEY]);
        }

        return $breakdown;
    }

    private static function normalizedPriceObservation(array $observation): array
    {
        $stage = $observation['stage'] ?? null;
        $reason = $observation['rejection_reason'] ?? null;
        $micros = $observation['amount_micros'] ?? null;
        $rejected = ($observation['rejected'] ?? false) === true;
        $amount = ! $rejected && is_int($micros) && $micros >= 0 ? $micros : null;

        return [
            'stage' => in_array($stage, self::PRICE_OBSERVATION_STAGES, true) ? $stage : null,
            'settled' => ($observation['settled'] ?? false) === true && $amount !== null
                && in_array($stage, ['submit_status', 'terminal_succeeded', 'terminal_failed'], true),
            'rejected' => $rejected,
            'rejection_reason' => $rejected && in_array($reason, ['unsupported_currency', 'malformed_cost'], true) ? $reason : null,
            'amount_micros' => $amount,
        ];
    }

    public static function isAttemptConfirmedFailure(ImageGenerationAttemptRecord $attempt): bool
    {
        if ($attempt->status !== GenerationStatus::Failed) {
            return false;
        }

        if (is_string($attempt->price_currency) && trim($attempt->price_currency) !== '') {
            $currency = strtoupper(trim($attempt->price_currency));
            if (! in_array($currency, ['USD', BillingConfig::CURRENCY], true)) {
                return false;
            }
        }

        $marker = is_array($attempt->price_breakdown) ? ($attempt->price_breakdown[self::POLICY_KEY] ?? null) : null;

        if (! is_array($marker)) {
            return false;
        }

        if (($marker['price_evidence_rejected'] ?? false) === true
            || (is_array($marker['price_observation'] ?? null) && ($marker['price_observation']['rejected'] ?? false) === true)) {
            return false;
        }

        if (($marker['provider_confirmed_failure'] ?? null) !== true) {
            return false;
        }

        $origin = $marker['certainty_origin'] ?? null;

        return is_string($origin) && in_array($origin, self::ALLOWED_CERTAINTY_ORIGINS, true);
    }

    public function hasPolicyPin(ImageGenerationRequestRecord $request): bool
    {
        return is_array($request->price_breakdown) && array_key_exists(self::POLICY_KEY, $request->price_breakdown);
    }

    public function hasValidPolicyPin(ImageGenerationRequestRecord $request): bool
    {
        if (! is_array($request->price_breakdown)) {
            return false;
        }

        $pin = $request->price_breakdown[self::POLICY_KEY] ?? null;

        return is_array($pin) && ($pin['version'] ?? null) === self::VERSION;
    }

    public function freezeIfEligible(ImageGenerationRequestRecord $request): void
    {
        if (! $this->hasValidPolicyPin($request)) {
            return;
        }

        if (! $this->retentionActive($request->expires_at)) {
            return;
        }

        if (! $this->generationKeyAvailable($request)) {
            return;
        }

        $pin = $request->price_breakdown[self::POLICY_KEY];
        if (($pin['absorption_frozen'] ?? false) === true) {
            return;
        }

        $locked = $this->activeLockedRequest($request);

        if ($locked === null || ! $this->hasValidPolicyPin($locked)) {
            return;
        }

        $lockedPin = $locked->price_breakdown[self::POLICY_KEY];
        if (($lockedPin['absorption_frozen'] ?? false) === true) {
            $request->setRawAttributes($locked->getAttributes(), true);

            return;
        }

        if (! ($locked->status instanceof GenerationStatus && $locked->status->isTerminal())) {
            return;
        }

        $attempts = ImageGenerationAttemptRecord::query()
            ->where('request_id', (string) $locked->getKey())
            ->orderBy('attempt_number')
            ->orderBy('id')
            ->get();

        if ($attempts->count() < 2) {
            return;
        }

        if ($attempts->contains(fn (ImageGenerationAttemptRecord $attempt): bool => ! ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()))) {
            return;
        }

        $submitted = $this->submittedAttempts($attempts);
        if ($submitted->isEmpty()) {
            return;
        }

        $absorbedIds = [];

        foreach ($submitted as $attempt) {
            if ($attempt->price_amount_micros !== null) {
                if (! $this->hasValidSupportedPrice($attempt)) {
                    return;
                }

                continue;
            }

            if (! self::isAttemptConfirmedFailure($attempt)) {
                return;
            }

            $absorbedIds[] = (string) $attempt->getKey();
        }

        if ($absorbedIds === []) {
            return;
        }

        sort($absorbedIds);

        if ($this->activeLockedRequest($locked) === null) {
            return;
        }

        $breakdown = is_array($locked->price_breakdown) ? $locked->price_breakdown : [];
        $breakdown[self::POLICY_KEY] = [
            'version' => self::VERSION,
            'absorption_frozen' => true,
            'absorbed_attempt_ids' => $absorbedIds,
            'frozen_at' => CarbonImmutable::now('UTC')->toIso8601String(),
        ];

        $locked->forceFill(['price_breakdown' => $breakdown])->save();
        $request->setRawAttributes($locked->getAttributes(), true);
    }

    public function resolveCustomerCharge(ImageGenerationRequestRecord $request): ?array
    {
        if (! $this->hasValidPolicyPin($request)) {
            return null;
        }

        $pin = $request->price_breakdown[self::POLICY_KEY];

        if (($pin['absorption_frozen'] ?? false) !== true) {
            return null;
        }

        $absorbedIds = $pin['absorbed_attempt_ids'] ?? null;

        if (! is_array($absorbedIds) || $absorbedIds === []) {
            return null;
        }

        $normalizedAbsorbedIds = [];
        foreach ($absorbedIds as $id) {
            if (! is_string($id) || $id === '') {
                return null;
            }
            $normalizedAbsorbedIds[] = $id;
        }
        $normalizedAbsorbedIds = array_values(array_unique($normalizedAbsorbedIds));

        if (! ($request->status instanceof GenerationStatus && $request->status->isTerminal())) {
            return null;
        }

        $attempts = $request->relationLoaded('attempts')
            ? $request->attempts
            : ImageGenerationAttemptRecord::query()
                ->where('request_id', (string) $request->getKey())
                ->get();

        $attemptsTotal = $attempts->count();
        if ($attemptsTotal < 2) {
            return null;
        }

        if ($attempts->contains(fn (ImageGenerationAttemptRecord $attempt): bool => ! ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()))) {
            return null;
        }

        $submitted = $this->submittedAttempts($attempts);
        if ($submitted->isEmpty()) {
            return null;
        }

        $absorbed = $submitted->filter(
            fn (ImageGenerationAttemptRecord $attempt): bool => in_array((string) $attempt->getKey(), $normalizedAbsorbedIds, true),
        );

        if ($absorbed->isEmpty() || $absorbed->count() !== count($normalizedAbsorbedIds)) {
            return null;
        }

        $priced = $submitted->reject(
            fn (ImageGenerationAttemptRecord $attempt): bool => in_array((string) $attempt->getKey(), $normalizedAbsorbedIds, true),
        );

        foreach ($priced as $attempt) {
            if (! $this->hasValidSupportedPrice($attempt)) {
                return null;
            }
        }

        $pricedCount = $priced->count();
        $absorbedCount = $absorbed->count();
        $submittedCount = $submitted->count();

        if ($pricedCount + $absorbedCount !== $submittedCount) {
            return null;
        }

        if ($pricedCount === 0) {
            $amount = Money::zero()->toDecimalString();
            $currency = BillingConfig::CURRENCY;
        } else {
            $totalMicros = $priced->reduce(
                fn (BigInteger $total, ImageGenerationAttemptRecord $attempt): BigInteger => $total->plus(BigInteger::of((string) $attempt->price_amount_micros)),
                BigInteger::zero(),
            );
            $amount = Money::fromMicros($totalMicros->toString())->toDecimalString();

            $currencies = $priced
                ->map(fn (ImageGenerationAttemptRecord $attempt): string => strtoupper(trim((string) $attempt->price_currency)))
                ->unique()
                ->values();

            $currency = $currencies->count() === 1
                ? (string) $currencies->first()
                : BillingConfig::CURRENCY;
        }

        $sourceProvenance = $request->billing_contribution_provenance === 'priced' ? 'priced' : 'unknown';

        return [
            'version' => self::VERSION,
            'scope' => self::SCOPE,
            'provenance' => 'priced',
            'amount' => $amount,
            'currency' => $currency,
            'currency_kind' => 'currency',
            'observation_unit' => 'generation',
            'cost_category' => 'image_generation',
            'attempts_total' => $attemptsTotal,
            'submitted_attempts' => $submittedCount,
            'priced_attempts' => $pricedCount,
            'absorbed_unknown_failed_attempts' => $absorbedCount,
            'unresolved_attempts' => 0,
            'absorption_frozen' => true,
            'source_cost_provenance' => $sourceProvenance,
        ];
    }

    private function activeLockedRequest(ImageGenerationRequestRecord $request): ?ImageGenerationRequestRecord
    {
        return ImageGenerationRequestRecord::query()
            ->whereKey($request->getKey())
            ->whereRaw('expires_at > clock_timestamp()')
            ->lockForUpdate()
            ->first();
    }

    private function retentionActive(mixed $expiresAt): bool
    {
        if (! $expiresAt instanceof \DateTimeInterface) {
            return false;
        }

        return ($this->clock ?? new MediaClock)->isActive($expiresAt);
    }

    private function generationKeyAvailable(ImageGenerationRequestRecord $request): bool
    {
        $stagedUploads = $this->stagedUploads ?? app(StagedUploadService::class);

        if (! $stagedUploads->enabled()) {
            return true;
        }

        try {
            $stagedUploads->getGenerationKey((string) $request->getKey());

            return true;
        } catch (Throwable) {
            return false;
        }
    }

    private function submittedAttempts(Collection $attempts): Collection
    {
        return $attempts->filter(function (ImageGenerationAttemptRecord $attempt): bool {
            if ($attempt->submitted_at !== null
                || $attempt->provider_request_id !== null
                || $attempt->provider_job_id !== null
                || $attempt->price_amount_micros !== null) {
                return true;
            }

            return in_array($attempt->status, [
                GenerationStatus::Submitted,
                GenerationStatus::Queued,
                GenerationStatus::Processing,
                GenerationStatus::Succeeded,
            ], true);
        });
    }

    private function hasValidSupportedPrice(ImageGenerationAttemptRecord $attempt): bool
    {
        if ($attempt->price_amount_micros === null) {
            return false;
        }

        $rawMicros = (string) $attempt->price_amount_micros;
        if (! preg_match('/^\d+$/', $rawMicros)) {
            return false;
        }

        if (! is_string($attempt->price_currency) || trim($attempt->price_currency) === '') {
            return false;
        }

        $currency = strtoupper(trim($attempt->price_currency));

        return in_array($currency, ['USD', BillingConfig::CURRENCY], true);
    }
}
