<?php

declare(strict_types=1);

namespace Tests\Unit\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Responses\PriceData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\AttemptPriceOutcome;
use App\Services\AI\Lifecycle\DurableAttemptPriceEvidence;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Pro;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
use Illuminate\Foundation\Testing\TestCase;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use PHPUnit\Framework\Attributes\DataProvider;

final class DurableAttemptPriceEvidenceTest extends TestCase
{
    private ImageGenerationRequestRecord $request;

    private ImageGenerationAttemptRecord $attempt;

    private string $now = '2026-12-15 01:59:59';

    protected function setUp(): void
    {
        parent::setUp();
        Http::preventStrayRequests();
        config(['envai.media.encryption_enabled' => false]);
        $this->request = (new ImageGenerationRequestRecord)->forceFill([
            'id' => 'igr_sample',
            'expires_at' => '2026-12-15 02:00:00',
        ]);
        $this->attempt = (new ImageGenerationAttemptRecord)->forceFill([
            'id' => 'iga_sample',
            'request_id' => $this->request->getKey(),
            'provider' => Flux2Pro::provider(),
            'model' => Flux2Pro::model(),
            'status' => GenerationStatus::Failed,
            'provider_job_id_lookup' => 'job-a',
            'price_breakdown' => [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::attemptFailureMarker('provider_poll')],
        ]);
        DB::shouldReceive('selectOne')->with("select date_trunc('second', clock_timestamp()) as t0")
            ->andReturnUsing(fn (): object => (object) ['t0' => $this->now]);
    }

    public function test_concordant_sources_and_duplicates_produce_one_exact_price_in_either_order(): void
    {
        $callback = $this->event('webhook', ['status' => 'Error', 'cost' => '4.00005']);
        $poll = $this->event('polling', ['status' => 'Failed', 'cost' => '4.0001', 'currency' => 'usd']);
        foreach ([[$callback], [$poll], [$callback, $poll, $callback], [$poll, $callback]] as $events) {
            $resolved = $this->resolve($events);
            self::assertInstanceOf(PriceData::class, $resolved);
            self::assertSame(40001, $resolved->amountMicros);
            self::assertSame('USD', $resolved->currency);
            self::assertSame('provider', $resolved->source);
        }
        self::assertNull($this->attempt->price_amount_micros);
        Http::assertNothingSent();
    }

    public function test_durable_verification_distinguishes_concordant_evidence_from_a_provider_label(): void
    {
        $this->persist('40000', 'USD');
        $this->attempt->price_breakdown = null;
        $verified = true;
        $event = $this->event('webhook', ['status' => 'Failed', 'cost' => '4']);
        self::assertSame(40000, $this->resolve([], $verified)->amountMicros);
        self::assertFalse($verified);
        self::assertSame(40000, $this->resolve([$event], $verified)->amountMicros);
        self::assertTrue($verified);
        $this->attempt->price_currency = 'EUR';
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([$event], $verified));
        self::assertFalse($verified);
    }

    public function test_terminal_success_has_to_pass_driver_normalization_without_catalog_estimation(): void
    {
        $this->attempt->status = GenerationStatus::Succeeded;
        $ready = ['status' => 'Ready', 'cost' => '0'];
        self::assertSame(AttemptPriceOutcome::Absent, $this->resolve([$this->event('webhook', $ready)]));
        $ready['result'] = ['sample' => 'https://delivery.bfl.ai/synthetic.png'];
        self::assertSame(0, $this->resolve([$this->event('webhook', $ready)])->amountMicros);
        unset($ready['cost']);
        self::assertSame(AttemptPriceOutcome::Absent, $this->resolve([$this->event('webhook', $ready)]));
        Http::assertNothingSent();
    }

    #[DataProvider('conflictingPayloads')]
    public function test_rejected_or_conflicting_evidence_does_not_select_a_winner(array $payload): void
    {
        $valid = ['status' => 'Failed', 'cost' => '4'];
        foreach ([[$valid, $payload], [$payload, $valid]] as [$poll, $callback]) {
            $events = [$this->event('polling', $poll), $this->event('webhook', $callback)];
            self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve($events));
            self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve(array_reverse($events)));
        }
    }

    public static function conflictingPayloads(): iterable
    {
        yield 'different amount' => [['status' => 'Failed', 'cost' => '4.0001']];
        yield 'unsupported provider currency' => [['status' => 'Failed', 'cost' => '4', 'currency' => 'EUR']];
        yield 'currency alone rejected' => [['status' => 'Failed', 'currency' => 'JPY']];
        yield 'unusable cost' => [['status' => 'Failed', 'cost' => 'unavailable']];
    }

    public function test_persisted_exact_micros_and_currency_stay_distinct_from_wallet_parity(): void
    {
        $this->persist('9007199254740993', 'USD');
        $event = $this->event('webhook', ['status' => 'Failed', 'cost' => '900719925474.0993']);
        self::assertSame(9007199254740993, $this->resolve([$event])->amountMicros);
        $this->attempt->price_currency = 'EUR';
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([$event]));
        self::assertSame('EUR', $this->resolve([])->currency);
        $this->attempt->price_currency = 'JPY';
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([]));
        $this->persist('9223372036854775808', 'USD');
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([]));
        $this->persist('1', 'USD');
        $this->attempt->price_source = 'estimated';
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([]));
    }

    public function test_unreadable_callback_needs_independent_poll_verification(): void
    {
        $unreadable = $this->event('webhook', null);
        $poll = $this->event('polling', ['status' => 'Failed', 'cost' => '3']);
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([$unreadable]));
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([$this->event('polling', null)]));
        self::assertSame(30000, $this->resolve([$unreadable, $poll])->amountMicros);
        self::assertSame(30000, $this->resolve([$poll, $unreadable])->amountMicros);
        $callback = $this->event('webhook', ['status' => 'Failed', 'cost' => '3']);
        self::assertSame(30000, $this->resolve([$callback, $this->event('polling', null)])->amountMicros);
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([$callback, $unreadable]));
        $this->persist('30000', 'USD');
        self::assertSame(30000, $this->resolve([$unreadable])->amountMicros);
        $this->attempt->price_source = 'calculated';
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([$unreadable]));
    }

    public function test_unrelated_events_and_unsettled_quotes_do_not_change_failure_certainty(): void
    {
        $events = [];
        foreach (['request_id', 'attempt_id', 'provider', 'provider_job_id_lookup'] as $field) {
            $event = $this->event('webhook', null);
            $event->$field = 'other';
            $events[] = $event;
        }
        $events[] = $this->event('polling-error', null);
        $events[] = $this->event('webhook', ['status' => 'Processing', 'cost' => '3']);
        $events[] = $this->event('webhook', ['status' => 'Failed', 'currency' => 'USD']);
        $events[] = $this->event('webhook', ['status' => 'Failed']);
        self::assertSame(AttemptPriceOutcome::Absent, $this->resolve($events));
        self::assertTrue(FallbackBillingPolicy::isAttemptConfirmedFailure($this->attempt));
        $this->attempt->price_breakdown = null;
        self::assertSame(AttemptPriceOutcome::Absent, $this->resolve($events));
        self::assertFalse(FallbackBillingPolicy::isAttemptConfirmedFailure($this->attempt));
        $this->persist('22', 'USD');
        self::assertSame(22, $this->resolve($events)->amountMicros);
    }

    public function test_only_settled_observation_is_price_evidence_and_rejection_stays_unknown(): void
    {
        $observation = ['stage' => 'submit_ack', 'settled' => false, 'amount_micros' => 15000];
        $this->attempt->price_breakdown = FallbackBillingPolicy::mergeAttemptMarker(null, $observation);
        self::assertSame(AttemptPriceOutcome::Absent, $this->resolve([]));
        $observation['stage'] = 'terminal_failed';
        $observation['settled'] = true;
        $this->attempt->price_breakdown = FallbackBillingPolicy::mergeAttemptMarker(null, $observation);
        $verified = false;
        self::assertSame(15000, $this->resolve([], $verified)->amountMicros);
        self::assertTrue($verified);
        $this->persist('12', 'USD');
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([]));
        $this->attempt->price_breakdown = FallbackBillingPolicy::mergeAttemptMarker(null, priceEvidenceRejected: true);
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([]));
    }

    public function test_other_providers_do_not_inherit_the_bfl_cost_protocol(): void
    {
        $this->attempt->provider = 'replicate';
        $this->attempt->status = GenerationStatus::Succeeded;
        $event = $this->event('webhook', ['status' => 'Failed', 'cost' => '4']);
        self::assertSame(AttemptPriceOutcome::Absent, $this->resolve([$event]));
        $this->persist('12000', 'USD');
        self::assertSame(12000, $this->resolve([$event])->amountMicros);
        $this->attempt->price_source = null;
        self::assertSame(12000, $this->resolve([$event])->amountMicros);
        $this->attempt->price_source = 'calculated';
        self::assertSame(12000, $this->resolve([$event])->amountMicros);
    }

    public function test_expiry_before_and_during_evaluation_prevents_access_or_use(): void
    {
        $event = $this->event('webhook', ['status' => 'Failed', 'cost' => '4']);
        $events = (function () use ($event): iterable {
            yield $event;
            $this->now = '2026-12-15 02:00:00';
        })();
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve($events));
        $never = (function () use ($event): iterable {
            self::fail('Expired event stream was opened.');
            yield $event;
        })();
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve($never));
    }

    public function test_encrypted_rows_are_read_only_while_active_and_never_rewritten(): void
    {
        config(['envai.media.encryption_enabled' => true]);
        $keys = $this->createStub(MediaKeyStore::class);
        $keys->method('get')->willReturn(random_bytes(32));
        $this->app->instance(MediaKeyStore::class, $keys);
        $event = $this->event('webhook', ['status' => 'Failed', 'cost' => '4']);
        $ciphertext = $event->getAttributes()['payload'];
        self::assertSame(40000, $this->resolve([$event])->amountMicros);
        self::assertSame($ciphertext, $event->getAttributes()['payload']);
        $events = (function () use ($event): iterable {
            $this->now = '2026-12-15 02:00:00';
            yield $event;
        })();
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve($events));
    }

    public function test_missing_generation_key_blocks_even_with_an_exact_persisted_price(): void
    {
        config(['envai.media.encryption_enabled' => true]);
        $keys = $this->createMock(MediaKeyStore::class);
        $keys->expects(self::once())->method('get')->willThrowException(new MediaKeyNotFoundException);
        $this->app->instance(MediaKeyStore::class, $keys);
        $this->persist('12000', 'USD');
        self::assertSame(AttemptPriceOutcome::Unknown, $this->resolve([]));
    }

    private function event(string $kind, ?array $payload): ImageGenerationProviderEvent
    {
        return (new ImageGenerationProviderEvent)->forceFill([
            'request_id' => $this->request->getKey(),
            'attempt_id' => $this->attempt->getKey(),
            'provider' => $this->attempt->provider,
            'provider_job_id_lookup' => 'job-a',
            'event_kind' => $kind,
            'status' => $kind === 'webhook' ? 'queued' : 'accepted',
            'payload' => $payload,
        ]);
    }

    private function persist(string $micros, string $currency): void
    {
        $this->attempt->forceFill([
            'price_amount_micros' => $micros,
            'price_currency' => $currency,
            'price_source' => 'provider',
        ]);
    }

    private function resolve(iterable $events, bool &$verified = false): PriceData|AttemptPriceOutcome
    {
        return app(DurableAttemptPriceEvidence::class)->resolve($this->request, $this->attempt, $events, $verified);
    }
}
