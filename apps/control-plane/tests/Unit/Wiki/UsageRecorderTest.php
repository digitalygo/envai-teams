<?php

declare(strict_types=1);

use App\Models\AiUsageScope;
use App\Models\ApiKey;
use App\Models\UsageCostObservation;
use App\Services\Auth\ApiKeyService;
use App\Services\Wiki\DecimalAmount;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    $tenant = WikiFixtures::tenant();
    $this->workspace = $tenant['workspace'];
    $this->source = WikiFixtures::source($this->workspace);
    AiUsageScope::query()->where('origin_id', $this->source->id)->update(['status' => 'open', 'close_requested_at' => null]);
    $this->usage = app(UsageRecorder::class);
    $this->attributes = ['attempt_id' => 'attempt-a', 'logical_request_id' => 'request-a', 'project_id' => $this->workspace->project_id, 'api_key_id' => $this->source->api_key_id, 'workspace_id' => $this->workspace->id, 'origin_type' => 'upload', 'origin_id' => $this->source->id, 'purpose' => 'ocr', 'provider' => 'mistral', 'provider_account' => 'default', 'requested_model' => 'mistral-ocr-latest'];
});

it('records unknown as pending and preserves reported zero and independent currencies', function (): void {
    $invocation = $this->usage->prepare($this->attributes);
    expect($this->usage->project('upload', $this->source->id))->toMatchArray(['status' => 'pending', 'scope_status' => 'open', 'pending_invocation_count' => 1, 'totals' => null]);
    $this->usage->mark($invocation->id, 'completed', ['resolved_model' => 'ocr-actual', 'usage' => ['pages_processed' => 3]]);
    $this->usage->observe($invocation->id, 'reported', ['provenance' => 'provider_reported', 'amount' => '0', 'currency' => 'USD']);
    $other = $this->usage->prepare([...$this->attributes, 'attempt_id' => 'attempt-b']);
    $this->usage->mark($other->id, 'failed', ['error_code' => 'provider_failed', 'usage' => ['pages_processed' => 1]]);
    $this->usage->observe($other->id, 'reported', ['provenance' => 'provider_reported', 'amount' => '0.000001', 'currency' => 'EUR']);
    $this->usage->closeScope('upload', $this->source->id);
    $cost = $this->usage->project('upload', $this->source->id);
    expect($cost['status'])->toBe('complete')->and($cost['totals'])->toBe([['currency' => 'EUR', 'amount' => '0.000001000000'], ['currency' => 'USD', 'amount' => '0.000000000000']]);
});

it('replaces calculated evidence without double count and deduplicates observations', function (): void {
    $invocation = $this->usage->prepare($this->attributes);
    $evidence = ['provenance' => 'tariff_calculated', 'currency' => 'USD', 'amount' => '0.0123', 'tariff_id' => 'ocr', 'tariff_version' => '2026-10', 'units' => ['pages' => 10], 'formula' => ['unit_price' => '0.00123']];
    $first = $this->usage->observe($invocation->id, 'calculated', $evidence);
    $again = $this->usage->observe($invocation->id, 'calculated', $evidence);
    expect($first->id)->toBe($again->id)->and(UsageCostObservation::query()->count())->toBe(1);
    expect(fn () => $this->usage->observe($invocation->id, 'calculated', [...$evidence, 'amount' => '1']))->toThrow(WikiException::class, 'idempotency conflict');
    $this->usage->observe($invocation->id, 'provider', ['provenance' => 'provider_reported', 'currency' => 'USD', 'amount' => '0.02']);
    $this->usage->mark($invocation->id, 'completed');
    $this->usage->closeScope('upload', $this->source->id);
    expect($this->usage->project('upload', $this->source->id))->toMatchArray(['basis' => 'reported', 'totals' => [['currency' => 'USD', 'amount' => '0.020000000000']]]);
});

it('keeps late invocations open and never reopens scope on idempotent prepare', function (): void {
    $invocation = $this->usage->prepare($this->attributes);
    $this->usage->mark($invocation->id, 'submitting');
    $this->usage->closeScope('upload', $this->source->id);
    expect($this->usage->project('upload', $this->source->id)['scope_status'])->toBe('open');
    expect(fn () => $this->usage->prepare([...$this->attributes, 'attempt_id' => 'new']))->toThrow(WikiException::class, 'usage scope closed');
    $this->usage->mark($invocation->id, 'outcome_unknown');
    expect($this->usage->project('upload', $this->source->id)['scope_status'])->toBe('closed');
    $revision = AiUsageScope::query()->first()->revision;
    expect($this->usage->prepare($this->attributes)->id)->toBe($invocation->id);
    expect(AiUsageScope::query()->first()->revision)->toBe($revision)->and(AiUsageScope::query()->first()->status)->toBe('closed');
    expect(fn () => $this->usage->prepare([...$this->attributes, 'provider' => 'different']))->toThrow(WikiException::class, 'idempotency conflict');
});

it('requires accurate evidence and strips content from provider metadata', function (): void {
    expect(fn () => $this->usage->prepare([]))->toThrow(WikiException::class);
    expect(fn () => $this->usage->prepare([...$this->attributes, 'origin_type' => 'wallet']))->toThrow(WikiException::class);
    $invocation = $this->usage->prepare($this->attributes);
    expect(fn () => $this->usage->mark($invocation->id, 'imaginary'))->toThrow(WikiException::class);
    expect(fn () => $this->usage->mark($invocation->id, 'completed', ['usage' => ['prompt' => 'secret']]))->toThrow(WikiException::class);
    expect(fn () => $this->usage->observe($invocation->id, 'bad', ['provenance' => 'invalid']))->toThrow(WikiException::class);
    expect(fn () => $this->usage->observe($invocation->id, 'bad', ['provenance' => 'unknown', 'amount' => '0', 'currency' => 'USD']))->toThrow(WikiException::class);
    expect(fn () => $this->usage->observe($invocation->id, 'bad', ['provenance' => 'provider_reported', 'amount' => 0.1, 'currency' => 'USD']))->toThrow(WikiException::class);
    expect(fn () => $this->usage->observe($invocation->id, 'bad', ['provenance' => 'tariff_calculated', 'amount' => '0.1', 'currency' => 'USD']))->toThrow(WikiException::class);
    $this->usage->observe($invocation->id, 'unknown', ['provenance' => 'unknown', 'reason' => 'provider_not_returned']);
    $this->usage->mark($invocation->id, 'completed');
    expect(fn () => $this->usage->mark($invocation->id, 'running'))->toThrow(WikiException::class);
    $this->usage->closeScope('upload', $this->source->id);
    expect($this->usage->project('upload', $this->source->id)['status'])->toBe('pending');
});

it('keeps an absent cost scope unknown and an explicitly empty scope complete', function (): void {
    expect($this->usage->project('turn', 'missing')['status'])->toBe('pending');
    AiUsageScope::query()->create(['project_id' => $this->workspace->project_id, 'api_key_id' => $this->source->api_key_id, 'actor_user_id' => null, 'workspace_id' => $this->workspace->id, 'origin_type' => 'upload', 'origin_id' => 'empty']);
    $this->usage->closeScope('upload', 'empty');
    expect($this->usage->project('upload', 'empty'))->toMatchArray(['status' => 'complete', 'basis' => 'none', 'invocation_count' => 0, 'totals' => []]);
});

it('adds subcent amounts exactly and rejects unsafe decimal formats', function (): void {
    expect(DecimalAmount::add('999.999999999999', '0.000000000001'))->toBe('1000.000000000000');
    expect(DecimalAmount::add('0.1', '0.2'))->toBe('0.300000000000');
    foreach (['-1', 'NaN', '1e-3', '0.0000000000001', '01', ''] as $value) {
        expect(fn () => DecimalAmount::normalize($value))->toThrow(WikiException::class);
    }
});

it('settles proven never submitted intents without fabricated zero observations and never hides real evidence', function (): void {
    $invocation = $this->usage->prepare($this->attributes);
    $this->usage->mark($invocation->id, 'cancelled', ['error_code' => 'provider_not_submitted']);
    $this->usage->mark($invocation->id, 'cancelled', ['error_code' => 'provider_not_submitted']);
    $this->usage->closeScope('upload', $this->source->id);
    expect($this->usage->project('upload', $this->source->id))->toMatchArray(['status' => 'complete', 'basis' => 'none', 'invocation_count' => 0, 'pending_invocation_count' => 0, 'totals' => []]);
    expect(UsageCostObservation::query()->count())->toBe(0)->and($invocation->fresh()->status)->toBe('cancelled');
    $this->usage->observe($invocation->id, 'actual-reported', ['provenance' => 'provider_reported', 'currency' => 'USD', 'amount' => '0.25']);
    expect($this->usage->project('upload', $this->source->id))->toMatchArray(['status' => 'complete', 'invocation_count' => 1, 'totals' => [['currency' => 'USD', 'amount' => '0.250000000000']]]);
});

it('does not count a proven billing refusal as pending provider cost', function (): void {
    $denied = $this->usage->prepare($this->attributes);
    // Simulate the durable Go recorder's terminal row, without a provider-cost observation.
    $denied->update(['status' => 'failed', 'error_code' => 'billing_denied', 'metadata' => ['billing_denied_before_submission' => true]]);
    $unknown = $this->usage->prepare([...$this->attributes, 'attempt_id' => 'attempt-unknown']);
    $this->usage->mark($unknown->id, 'outcome_unknown', ['error_code' => 'provider_submission_outcome_unknown']);
    $this->usage->observe($unknown->id, 'actual-unknown', ['provenance' => 'unknown']);
    $this->usage->closeScope('upload', $this->source->id);

    expect($this->usage->project('upload', $this->source->id))->toMatchArray([
        'status' => 'pending',
        'scope_status' => 'closed',
        'invocation_count' => 1,
        'pending_invocation_count' => 1,
        'totals' => null,
    ])->and($denied->fresh()->status)->toBe('failed')
        ->and(UsageCostObservation::query()->where('invocation_id', $denied->id)->exists())->toBeFalse();
});

it('forbids relabeling a possibly submitted provider call as proven never called', function (): void {
    $invocation = $this->usage->prepare($this->attributes);
    $this->usage->mark($invocation->id, 'submitting');
    expect(fn () => $this->usage->mark($invocation->id, 'cancelled', ['error_code' => 'provider_not_submitted']))->toThrow(WikiException::class, 'invalid no call proof');
    expect($invocation->fresh()->status)->toBe('submitting')->and($this->usage->project('upload', $this->source->id)['pending_invocation_count'])->toBe(1);
});

it('enforces the admitted scope key and rejects new preparation for revoked keys or deleted parents', function (): void {
    $invocation = $this->usage->prepare($this->attributes);
    [$otherKey] = WikiFixtures::secondKey($this->workspace);
    expect(fn () => $this->usage->prepare([...$this->attributes, 'api_key_id' => $otherKey->id, 'attempt_id' => 'attempt-other-key']))->toThrow(WikiException::class, 'forbidden scope');

    $late = $this->usage->prepare([...$this->attributes, 'attempt_id' => 'attempt-late']);
    app(ApiKeyService::class)->revoke(ApiKey::query()->findOrFail($this->source->api_key_id));
    expect(fn () => $this->usage->prepare([...$this->attributes, 'attempt_id' => 'attempt-revoked']))->toThrow(WikiException::class, 'forbidden scope');

    $this->usage->mark($invocation->id, 'cancelled', ['error_code' => 'provider_not_submitted']);
    $this->usage->mark($late->id, 'completed');
    $this->usage->observe($late->id, 'late-reported', ['provenance' => 'provider_reported', 'currency' => 'USD', 'amount' => '0.5']);
    $this->usage->closeScope('upload', $this->source->id);
    expect($this->usage->project('upload', $this->source->id)['totals'])->toBe([['currency' => 'USD', 'amount' => '0.500000000000']]);

    $this->workspace->delete();
    expect(fn () => $this->usage->prepare([...$this->attributes, 'attempt_id' => 'attempt-deleted']))->toThrow(WikiException::class, 'forbidden scope');
    expect($invocation->fresh()->status)->toBe('cancelled')->and($late->fresh()->status)->toBe('completed');
});
