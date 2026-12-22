<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\BlackForestLabs\Images\AbstractBflImageModelDriver;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Media\Exceptions\MediaEncryptionException;
use App\Services\Media\Exceptions\MediaKeyStoreException;
use App\Services\Media\MediaClock;
use App\Services\Media\StagedUploadService;

final readonly class DurableAttemptPriceEvidence
{
    public function __construct(
        private ProviderRegistry $registry,
        private MediaClock $clock,
        private StagedUploadService $uploads,
    ) {}

    public function resolve(
        ImageGenerationRequestRecord $lockedRequest,
        ImageGenerationAttemptRecord $attempt,
        iterable $events,
        bool &$durablyVerified = false,
    ): PriceData|AttemptPriceOutcome {
        $durablyVerified = false;
        if (! $lockedRequest->getKey() || ! $attempt->getKey()
            || $attempt->request_id !== $lockedRequest->getKey()
            || ! in_array($attempt->status, [GenerationStatus::Succeeded, GenerationStatus::Failed], true)
            || ! $this->clock->isActive($lockedRequest->expires_at)) {
            return AttemptPriceOutcome::Unknown;
        }

        try {
            if ($this->uploads->enabled()) {
                $this->uploads->getGenerationKey($lockedRequest->getKey());
            }

            if (! $this->clock->isActive($lockedRequest->expires_at)) {
                return AttemptPriceOutcome::Unknown;
            }
            $verified = false;
            $result = $this->evaluate($lockedRequest, $attempt, $events, $verified);
        } catch (MediaKeyStoreException|UnknownModelException) {
            return AttemptPriceOutcome::Unknown;
        }

        if (! $this->clock->isActive($lockedRequest->expires_at)) {
            return AttemptPriceOutcome::Unknown;
        }
        $durablyVerified = $verified;

        return $result;
    }

    private function evaluate(
        ImageGenerationRequestRecord $request,
        ImageGenerationAttemptRecord $attempt,
        iterable $events,
        bool &$verified,
    ): PriceData|AttemptPriceOutcome {
        $marker = $attempt->price_breakdown[FallbackBillingPolicy::POLICY_KEY] ?? [];
        $observation = $marker['price_observation'] ?? [];
        if (! is_array($marker) || ! is_array($observation)
            || ($marker['price_evidence_rejected'] ?? false) !== false
            || ($observation['rejected'] ?? false) !== false) {
            return AttemptPriceOutcome::Unknown;
        }

        $price = $this->persistedPrice($attempt);
        if ($price === AttemptPriceOutcome::Unknown) {
            return $price;
        }

        if ($attempt->provider !== AbstractBflImageModelDriver::provider()) {
            return $price;
        }

        $estimate = $price instanceof PriceData && $price->source === 'calculated' ? $price : null;
        if ($estimate !== null) {
            $price = AttemptPriceOutcome::Absent;
        }

        $settledObservation = ($observation['settled'] ?? false) === true;
        if ($settledObservation) {
            $micros = $observation['amount_micros'] ?? null;
            if (! is_int($micros) || $micros < 0
                || ! in_array($observation['stage'] ?? null, ['submit_status', 'terminal_succeeded', 'terminal_failed'], true)) {
                return AttemptPriceOutcome::Unknown;
            }
            $price = $this->combine($price, new PriceData($micros, 'USD', 'provider'));
            if ($price === AttemptPriceOutcome::Unknown) {
                return $price;
            }
        }

        $verifiedOrigin = $price instanceof PriceData && $price->currency === 'USD'
            && ($observation === [] || ($observation['stage'] ?? null) === 'terminal_failed')
            && in_array($price->source, ['provider', 'provider_reported'], true)
            && FallbackBillingPolicy::isAttemptConfirmedFailure($attempt)
            ? $marker['certainty_origin'] : null;
        $pollVerified = $verifiedOrigin === 'provider_poll';
        $callbackVerified = $verifiedOrigin === 'provider_webhook';
        $unreadableCallback = false;
        $unreadablePoll = false;
        $driver = null;
        foreach ($events as $event) {
            if (! $this->pertinent($event, $attempt)) {
                continue;
            }
            if (! $this->clock->isActive($request->expires_at)) {
                return AttemptPriceOutcome::Unknown;
            }

            try {
                $payload = $event->payload;
            } catch (MediaEncryptionException) {
                $payload = null;
            }
            if (! is_array($payload)) {
                $unreadableCallback = $unreadableCallback || $event->event_kind === 'webhook';
                $unreadablePoll = $unreadablePoll || $event->event_kind === 'polling';

                continue;
            }
            if (! isset($payload['cost']) && ! isset($payload['currency'])) {
                continue;
            }

            $driver ??= $this->registry->resolveConcrete($attempt->model)->modelDriver;
            if (! $driver instanceof AbstractBflImageModelDriver) {
                return AttemptPriceOutcome::Unknown;
            }
            $candidate = $this->terminalPrice($driver, $payload);
            if ($candidate === AttemptPriceOutcome::Absent) {
                continue;
            }
            if ($candidate === AttemptPriceOutcome::Unknown) {
                return $candidate;
            }
            $price = $this->combine($price, $candidate);
            if ($price === AttemptPriceOutcome::Unknown) {
                return $price;
            }
            $pollVerified = $pollVerified || $event->event_kind === 'polling';
            $callbackVerified = $callbackVerified || $event->event_kind === 'webhook';
        }

        if (($unreadableCallback && ! $pollVerified) || ($unreadablePoll && ! $callbackVerified)) {
            return AttemptPriceOutcome::Unknown;
        }

        if ($price === AttemptPriceOutcome::Absent && $estimate !== null) {
            return $attempt->status === GenerationStatus::Succeeded ? $estimate : AttemptPriceOutcome::Unknown;
        }

        $verified = $settledObservation || $pollVerified || $callbackVerified;

        return $price;
    }

    private function terminalPrice(AbstractBflImageModelDriver $driver, array $payload): PriceData|AttemptPriceOutcome
    {
        if ($driver->hasRejectedProviderPriceEvidence($payload)) {
            return AttemptPriceOutcome::Unknown;
        }
        if (! isset($payload['cost'])) {
            return AttemptPriceOutcome::Absent;
        }

        try {
            $update = $driver->interpretLifecyclePayload($payload, new ImageGenerationRequestRecord);
        } catch (\ErrorException|\TypeError|\ValueError) {
            return AttemptPriceOutcome::Unknown;
        }
        if (! $update->status->isTerminal()) {
            return AttemptPriceOutcome::Absent;
        }

        return ! $update->priceEvidenceRejected && $update->price?->source === 'provider'
            ? new PriceData($update->price->amountMicros, $update->price->currency, $update->price->source)
            : AttemptPriceOutcome::Unknown;
    }

    private function pertinent(ImageGenerationProviderEvent $event, ImageGenerationAttemptRecord $attempt): bool
    {
        if ($event->request_id !== $attempt->request_id || $event->attempt_id !== $attempt->getKey()
            || $event->provider !== $attempt->provider
            || ! in_array($event->event_kind, ['polling', 'webhook'], true)
            || $event->status === ProviderEventStatus::Unmatched->value) {
            return false;
        }

        $job = $event->provider_job_id_lookup;
        $expected = $attempt->provider_job_id_lookup ?? $attempt->provider_request_id_lookup;

        return $job === null || $expected === null || $job === $expected;
    }

    private function persistedPrice(ImageGenerationAttemptRecord $attempt): PriceData|AttemptPriceOutcome
    {
        $currency = strtoupper(trim((string) $attempt->price_currency));
        if ($currency !== '' && ! in_array($currency, ['USD', BillingConfig::CURRENCY], true)) {
            return AttemptPriceOutcome::Unknown;
        }
        $micros = $attempt->price_amount_micros;
        if ($micros === null) {
            return AttemptPriceOutcome::Absent;
        }
        if ((! is_int($micros) && ! is_string($micros)) || (string) (int) $micros !== (string) $micros
            || (int) $micros < 0 || $currency === ''
            || ! in_array($attempt->price_source, [null, 'provider', 'provider_reported', 'calculated', 'openai_direct'], true)
            || ($attempt->price_source === 'calculated' && $attempt->status !== GenerationStatus::Succeeded
                && $attempt->provider !== AbstractBflImageModelDriver::provider())) {
            return AttemptPriceOutcome::Unknown;
        }

        return new PriceData((int) $micros, $currency, $attempt->price_source ?? 'persisted');
    }

    private function combine(PriceData|AttemptPriceOutcome $existing, PriceData $candidate): PriceData|AttemptPriceOutcome
    {
        if ($existing === AttemptPriceOutcome::Absent) {
            return $candidate;
        }
        if (! $existing instanceof PriceData || $existing->amountMicros !== $candidate->amountMicros
            || $existing->currency !== $candidate->currency) {
            return AttemptPriceOutcome::Unknown;
        }

        return $existing;
    }
}
