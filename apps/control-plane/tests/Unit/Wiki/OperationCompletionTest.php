<?php

declare(strict_types=1);

use App\Models\WikiWebhookEvent;
use App\Models\Workspace;
use App\Services\Wiki\OperationCompletion;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use Tests\Support\WikiFixtures;

it('completes empty operation without AI with exactly one immutable terminal and stable replay', function (): void {
    $workspace = Workspace::factory()->create();
    $operation = WikiFixtures::operation($workspace);
    $actor = WikiFixtures::actor($operation);
    $service = app(OperationCompletion::class);
    $result = $service->finish($actor, ['status' => 'completed', 'phases' => []]);
    expect($result['status'])->toBe('completed')->and($result['phases']['inbox'])->toMatchArray(['status' => 'skipped_empty', 'selected' => 0]);
    expect($result['usage_cost'])->toMatchArray(['status' => 'complete', 'basis' => 'none', 'totals' => [], 'invocation_count' => 0]);
    $body = WikiWebhookEvent::query()->first()->payload;
    expect($service->finish($actor, ['status' => 'completed', 'phases' => []])['status'])->toBe('completed');
    expect(WikiWebhookEvent::query()->count())->toBe(1)->and(WikiWebhookEvent::query()->first()->payload)->toBe($body);
});

it('preserves functional terminal when cost is reconciled later', function (): void {
    $workspace = Workspace::factory()->create();
    $operation = WikiFixtures::operation($workspace);
    $usage = app(UsageRecorder::class);
    $invocation = $usage->prepare(['logical_request_id' => 'classification', 'project_id' => $operation->project_id, 'api_key_id' => $operation->api_key_id, 'workspace_id' => $workspace->id, 'origin_type' => 'wiki_operation', 'origin_id' => $operation->id, 'purpose' => 'classification', 'provider' => 'openrouter', 'provider_account' => 'default', 'requested_model' => 'openai/gpt-6-luna-decisions']);
    $usage->mark($invocation->id, 'completed');
    $result = app(OperationCompletion::class)->finish(WikiFixtures::actor($operation), ['status' => 'failed', 'phases' => ['inbox' => ['status' => 'failed']]]);
    expect($result['status'])->toBe('failed')->and($result['usage_cost']['status'])->toBe('pending');
    $event = WikiWebhookEvent::query()->first();
    $body = $event->payload;
    $finished = $operation->fresh()->finished_at;
    $usage->observe($invocation->id, 'late', ['provenance' => 'provider_reported', 'currency' => 'USD', 'amount' => '0.01000001']);
    expect($usage->project('wiki_operation', $operation->id)['status'])->toBe('complete')->and($event->fresh()->payload)->toBe($body)->and($operation->fresh()->finished_at->equalTo($finished))->toBeTrue();
});

it('requires both sync phases attempted and does not let an inbox failure skip outbox', function (): void {
    $workspace = Workspace::factory()->create();
    $operation = WikiFixtures::operation($workspace, 'sync');
    $service = app(OperationCompletion::class);
    expect(fn () => $service->finish(WikiFixtures::actor($operation), ['status' => 'failed', 'phases' => []]))->toThrow(WikiException::class, 'phase not attempted');
    $operation->update(['phase' => 'outbox', 'phase_results' => ['inbox' => ['snapshot_at' => now()->toISOString(), 'status' => 'failed'], 'outbox' => ['snapshot_at' => now()->toISOString(), 'status' => 'running']]]);
    $result = $service->finish(WikiFixtures::actor($operation), ['status' => 'completed', 'phases' => []]);
    expect($result['status'])->toBe('failed')->and($result['phases']['inbox']['status'])->toBe('failed')->and($result['phases']['outbox']['status'])->toBe('skipped_empty');
});

it('rejects premature finalization and derives file outcome counts from durable rows', function (): void {
    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace);
    $operation = WikiFixtures::operation($workspace);
    $assignment = WikiFixtures::assign($operation, $source);
    $service = app(OperationCompletion::class);
    expect(fn () => $service->finish(WikiFixtures::actor($operation), ['status' => 'completed', 'phases' => []]))->toThrow(WikiException::class, 'operation files incomplete');
    $assignment->update(['status' => 'failed', 'error_code' => 'classifier_failed']);
    $result = $service->finish(WikiFixtures::actor($operation), ['status' => 'completed', 'phases' => ['inbox' => ['failed' => 0]]]);
    expect($result['status'])->toBe('failed')->and($result['phases']['inbox']['failed'])->toBe(1);
});

it('keeps reported explanations out of phase results and immutable terminal webhook replay', function (): void {
    $workspace = Workspace::factory()->create();
    $source = WikiFixtures::source($workspace);
    $operation = WikiFixtures::operation($workspace);
    $message = 'The draft needs a clearer opening section before it can be catalogued.';
    WikiFixtures::assign($operation, $source)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => $message]);

    $service = app(OperationCompletion::class);
    $actor = WikiFixtures::actor($operation);
    $result = $service->finish($actor, ['status' => 'failed', 'phases' => ['inbox' => ['status' => 'failed', 'reported_problems' => [['file_id' => $source->id, 'message' => $message]]]]]);
    $storedOperation = $operation->fresh();
    $event = WikiWebhookEvent::query()->where('transition_key', $operation->id.':terminal')->firstOrFail();
    $eventPayload = json_decode($event->payload, true, 512, JSON_THROW_ON_ERROR);

    expect($storedOperation->phase_results['inbox'])->not->toHaveKey('reported_problems')
        ->and($storedOperation->phase_results['inbox']['files'][0])->toEqual(['file_id' => $source->id, 'status' => 'failed', 'error_code' => 'managed_inbox_reported_problem'])
        ->and($eventPayload)->not->toHaveKey('reported_problems')
        ->and($event->payload)->not->toContain($message)
        ->and($result['phases']['inbox'])->not->toHaveKey('reported_problems');

    $replayed = $service->finish($actor, ['status' => 'failed', 'phases' => []]);

    expect($replayed)->toBe($eventPayload)
        ->and($event->fresh()->payload)->toBe($event->payload)
        ->and($event->fresh()->payload)->not->toContain($message);
});
