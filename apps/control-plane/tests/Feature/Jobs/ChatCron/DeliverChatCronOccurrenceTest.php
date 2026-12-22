<?php

declare(strict_types=1);

use App\Jobs\ChatCron\DeliverChatCronOccurrence;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronAdmitter;
use App\Services\ChatCron\ChatCronGuardService;
use App\Services\ChatCron\ChatCronLocking;
use App\Services\ChatCron\ChatCronOccurrenceResolver;
use App\Services\ChatCron\ChatCronOccurrenceTerminator;
use App\Services\ChatCron\ChatCronOriginAccess;
use App\Services\ChatCron\ChatCronScanner;
use App\Services\ChatCron\CronDeliveryResult;
use App\Services\ChatCron\CronServiceClient;
use App\Services\ChatCron\CronServiceSignature;
use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;

beforeEach(function (): void {
    config(['envai.crons.service_secret' => 'envai-cron-test-secret-0123456789abcdef']);
});

function deliverJobOccurrence(array $overrides = [], array $cronOverrides = []): ChatCronOccurrence
{
    $user = User::factory()->create();
    $workspace = cronWorkspaceFor($user);
    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
    $cron = ChatCron::factory()->forChat($chat)->create(['scheduled_count' => 1, ...$cronOverrides]);
    $occurrenceOverrides['execution_api_key_id'] ??= in_array($occurrenceOverrides['status'] ?? 'pending', ['admitted', 'delivered'], true)
        ? $cron->api_key_id
        : null;

    return ChatCronOccurrence::factory()->create(array_merge([
        'cron_id' => $cron->getKey(),
        'scheduled_at' => now(),
        'status' => 'pending',
        'attempts' => 0,
        'prompt' => 'Deliver me',
        'lease_token' => null,
        'lease_expires_at' => null,
    ], $overrides));
}

function runDeliverJob(string $occurrenceId): void
{
    (new DeliverChatCronOccurrence($occurrenceId))->handle(
        app(CronServiceClient::class),
        app(ChatCronOccurrenceTerminator::class),
        app(ChatCronLocking::class),
        app(ChatCronOriginAccess::class),
    );
}

function fakeCronGateway(int $status, array $payload = []): void
{
    Http::fake([
        'http://execution-plane:8081/internal/v1/crons/occurrences/*/deliver' => Http::response($payload, $status),
    ]);
}

function fakeCronGatewayAdmission(ChatCronOccurrence $occurrence, array $responseOverrides = []): void
{
    Http::fake([
        'http://execution-plane:8081/internal/v1/crons/occurrences/*/deliver' => function (Request $request) use ($occurrence, $responseOverrides) {
            $leaseToken = (string) $request->data()['lease_token'];
            $resolved = app(ChatCronOccurrenceResolver::class)->resolve($occurrence->fresh(), $leaseToken);
            $targetChatId = $resolved->destination_chat_id ?? $resolved->cron->origin_chat_id;
            $workspace = Workspace::query()->whereKey($resolved->cron->workspace_id)->firstOrFail();
            $chat = Chat::query()->whereKey($targetChatId)->firstOrFail();
            cronRunningTurn($workspace, $chat, $resolved->cron->api_key_id, 'turn-1');
            $admission = app(ChatCronAdmitter::class)->admit(
                $resolved,
                $leaseToken,
                'turn-1',
                $resolved->cron->api_key_id,
                ChatCronDispatchMode::TurnStarted,
            );
            $receipt = $admission->occurrence;
            $chatId = $receipt->destination_chat_id ?? $receipt->cron->origin_chat_id;

            return Http::response(array_replace([
                'status' => 'accepted',
                'occurrence_id' => $receipt->getKey(),
                'chat_id' => $chatId,
                'turn_id' => $receipt->turn_id,
                'dispatch_mode' => $receipt->dispatch_mode->value,
            ], $responseOverrides), 202);
        },
    ]);
}

it('accepts the execution-plane receipt fixture only for the exact admitted occurrence', function (): void {
    $payload = json_decode(file_get_contents(base_path('../../packages/contracts/fixtures/cron/delivery-receipt.json')), true, 512, JSON_THROW_ON_ERROR);
    $cron = (new ChatCron)->forceFill(['origin_chat_id' => $payload['chat_id']]);
    $occurrence = (new ChatCronOccurrence)->forceFill([
        'id' => $payload['occurrence_id'],
        'status' => 'admitted',
        'turn_id' => $payload['turn_id'],
        'dispatch_mode' => $payload['dispatch_mode'],
        'execution_api_key_id' => 'key_01J5ABCDEFGHJKMNPQRSTVWXYZ',
        'settings' => ['target_mode' => 'same_chat'],
    ]);

    expect(CronDeliveryResult::accepted($payload, 202)->matchesAdmission($cron, $occurrence))->toBeTrue();

    unset($payload['occurrence_id']);
    expect(CronDeliveryResult::accepted($payload, 202)->matchesAdmission($cron, $occurrence))->toBeFalse();

    $payload['occurrence_id'] = 'occ_01J5ZYXWVTSRQPNMKJHGFEDCBA';
    expect(CronDeliveryResult::accepted($payload, 202)->matchesAdmission($cron, $occurrence))->toBeFalse();
});

describe('Deliver chat cron occurrence job', function (): void {
    it('marks the occurrence delivered and counts the delivery once', function (): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence([], ['mode' => 'new_chat', 'next_due_at' => now()->addDay()]);
        app(ChatCronGuardService::class)->protect($occurrence->cron);
        fakeCronGatewayAdmission($occurrence);

        runDeliverJob($occurrence->getKey());

        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('delivered')
            ->and($occurrence->prompt)->toBeNull()
            ->and($occurrence->lease_token)->toBeNull()
            ->and($occurrence->attempts)->toBe(1)
            ->and($occurrence->cron->fresh()->delivery_count)->toBe(1)
            ->and($occurrence->destination_chat_id)->not->toBeNull()
            ->and(app(ChatCronGuardService::class)->isProtected($occurrence->cron->origin_chat_id))->toBeTrue()
            ->and(app(ChatCronGuardService::class)->isProtected($occurrence->destination_chat_id))->toBeTrue();

        runDeliverJob($occurrence->getKey());

        expect($occurrence->cron->fresh()->delivery_count)->toBe(1);

        Http::assertSentCount(1);
        Http::assertSent(function (Request $request): bool {
            $data = $request->data();

            return str_starts_with($request->url(), 'http://execution-plane:8081/internal/v1/crons/occurrences/')
                && str_ends_with($request->url(), '/deliver')
                && $request->hasHeader(CronServiceSignature::HEADER_AUDIENCE, CronServiceSignature::AUDIENCE_EXECUTION_PLANE)
                && $request->hasHeader(CronServiceSignature::HEADER_TIMESTAMP)
                && $request->hasHeader(CronServiceSignature::HEADER_NONCE)
                && $request->hasHeader(CronServiceSignature::HEADER_SIGNATURE)
                && is_string($data['lease_token'] ?? null)
                && $data['lease_token'] !== '';
        });
    });

    it('does not dispatch a new delivery after the origin key is revoked', function (): void {
        $occurrence = deliverJobOccurrence();
        $occurrence->cron->apiKey->forceFill(['revoked_at' => now()])->save();
        Http::fake();

        runDeliverJob($occurrence->getKey());

        expect($occurrence->fresh()->status->value)->toBe('failed')
            ->and($occurrence->fresh()->last_error_code)->toBe('origin_scope_denied')
            ->and($occurrence->fresh()->prompt)->toBeNull();
        Http::assertNothingSent();
    });

    it('retries transient failures with fifteen, thirty and sixty second delays and stops after four attempts', function (): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence();
        fakeCronGateway(503);

        runDeliverJob($occurrence->getKey());
        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('pending')
            ->and($occurrence->attempts)->toBe(1)
            ->and($occurrence->retry_at->toIso8601String())->toBe(now()->addSeconds(15)->toIso8601String());

        runDeliverJob($occurrence->getKey());
        Http::assertSentCount(1);

        $this->travel(15)->seconds();
        runDeliverJob($occurrence->getKey());
        $occurrence->refresh();

        expect($occurrence->attempts)->toBe(2)
            ->and($occurrence->retry_at->toIso8601String())->toBe(now()->addSeconds(30)->toIso8601String());

        $this->travel(30)->seconds();
        runDeliverJob($occurrence->getKey());
        $occurrence->refresh();

        expect($occurrence->attempts)->toBe(3)
            ->and($occurrence->retry_at->toIso8601String())->toBe(now()->addSeconds(60)->toIso8601String());

        $this->travel(60)->seconds();
        runDeliverJob($occurrence->getKey());
        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('failed')
            ->and($occurrence->attempts)->toBe(4)
            ->and($occurrence->last_error_code)->toBe('delivery_transient')
            ->and($occurrence->prompt)->toBeNull();

        runDeliverJob($occurrence->getKey());

        Http::assertSentCount(4);
    });

    it('fails permanently on rejected responses without retrying', function (int $status): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence();
        fakeCronGateway($status);

        runDeliverJob($occurrence->getKey());
        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('failed')
            ->and($occurrence->last_error_code)->toBe('delivery_rejected')
            ->and($occurrence->prompt)->toBeNull();

        runDeliverJob($occurrence->getKey());

        Http::assertSentCount(1);
    })->with([400, 402, 409, 422]);

    it('treats rate limits as transient', function (): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence();
        fakeCronGateway(429);

        runDeliverJob($occurrence->getKey());

        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('pending')
            ->and($occurrence->retry_at)->not->toBeNull();
    });

    it('never replays an admitted or delivered receipt after a lost acknowledgement', function (string $status): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence([
            'status' => $status,
            'prompt' => $status === 'delivered' ? null : 'Kept',
            'turn_id' => 'turn-receipt',
            'dispatch_mode' => 'turn_started',
        ]);
        fakeCronGateway(202, ['status' => 'accepted']);

        runDeliverJob($occurrence->getKey());

        Http::assertNothingSent();

        expect($occurrence->fresh()->status->value)->toBe($status)
            ->and($occurrence->cron->fresh()->delivery_count)->toBe(0);
    })->with(['admitted', 'delivered']);

    it('reclaims an expired dispatch lease and consumes the budget', function (): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence([
            'status' => 'dispatching',
            'attempts' => 1,
            'lease_token' => 'expired-lease',
            'lease_expires_at' => now()->subMinute(),
        ]);
        fakeCronGatewayAdmission($occurrence);

        runDeliverJob($occurrence->getKey());

        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('delivered')
            ->and($occurrence->attempts)->toBe(2);

        Http::assertSentCount(1);
    });

    it('treats connection failures as transient retries', function (): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence();
        Http::fake(fn () => throw new ConnectionException('gateway is down'));

        runDeliverJob($occurrence->getKey());

        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('pending')
            ->and($occurrence->retry_at)->not->toBeNull();
    });

    it('keeps unmatched 202 receipts admitted until bounded reconciliation without replay', function (array $responseOverrides): void {
        $this->freezeTime();
        config(['envai.crons.admission_grace_seconds' => 300]);

        $occurrence = deliverJobOccurrence([], ['mode' => 'new_chat', 'next_due_at' => now()->addDay()]);
        app(ChatCronGuardService::class)->protect($occurrence->cron);
        fakeCronGatewayAdmission($occurrence, $responseOverrides);

        runDeliverJob($occurrence->getKey());
        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('admitted')
            ->and($occurrence->prompt)->toBe('Deliver me')
            ->and($occurrence->cron->fresh()->delivery_count)->toBe(0);

        runDeliverJob($occurrence->getKey());
        Http::assertSentCount(1);

        DB::table('chat_cron_occurrences')
            ->where('id', $occurrence->getKey())
            ->update(['updated_at' => now()->subSeconds(301)]);

        Queue::fake();
        app(ChatCronScanner::class)->scan();
        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('failed')
            ->and($occurrence->last_error_code)->toBe('admission_unconfirmed')
            ->and($occurrence->prompt)->toBeNull()
            ->and($occurrence->cron->fresh()->delivery_count)->toBe(0)
            ->and(app(ChatCronGuardService::class)->isProtected($occurrence->cron->origin_chat_id))->toBeTrue()
            ->and(app(ChatCronGuardService::class)->isProtected($occurrence->destination_chat_id))->toBeTrue();

        Queue::assertNotPushed(DeliverChatCronOccurrence::class);
        Http::assertSentCount(1);
    })->with([
        'missing turn receipt' => [['turn_id' => null]],
        'unmatched occurrence id' => [['occurrence_id' => 'occ_01j5abcdefghjkmnpqrstvwxyz']],
        'unmatched chat scope' => [['chat_id' => 'cht_01j5abcdefghjkmnpqrstvwxyz']],
        'unmatched turn id' => [['turn_id' => 'turn-other']],
        'unmatched dispatch mode' => [['dispatch_mode' => 'turn_injected']],
    ]);

    it('fails a 202 response without a durable admission and never marks it delivered', function (): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence();
        Http::fake(['http://execution-plane:8081/*' => Http::response('', 202)]);

        runDeliverJob($occurrence->getKey());

        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('failed')
            ->and($occurrence->last_error_code)->toBe('delivery_admission_missing')
            ->and($occurrence->prompt)->toBeNull()
            ->and($occurrence->cron->fresh()->delivery_count)->toBe(0);

        runDeliverJob($occurrence->getKey());

        Http::assertSentCount(1);
    });

    it('fails closed without http on a gateway url carrying credentials', function (): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence();
        config(['envai.crons.gateway_url' => 'http://operator:secret@gateway:8081']);
        Http::fake();

        runDeliverJob($occurrence->getKey());

        Http::assertNothingSent();

        expect($occurrence->fresh()->status->value)->toBe('failed')
            ->and($occurrence->fresh()->last_error_code)->toBe('cron_service_unavailable');
    });

    it('fails closed without http when the service secret is missing', function (): void {
        $this->freezeTime();

        $occurrence = deliverJobOccurrence();
        config(['envai.crons.service_secret' => null]);
        Http::fake();

        runDeliverJob($occurrence->getKey());

        Http::assertNothingSent();

        expect($occurrence->fresh()->status->value)->toBe('failed')
            ->and($occurrence->fresh()->last_error_code)->toBe('cron_service_unavailable');
    });
});
