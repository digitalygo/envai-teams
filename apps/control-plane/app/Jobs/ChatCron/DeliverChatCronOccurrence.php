<?php

declare(strict_types=1);

namespace App\Jobs\ChatCron;

use App\Exceptions\CronApiException;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\ChatCronLocking;
use App\Services\ChatCron\ChatCronOccurrenceTerminator;
use App\Services\ChatCron\ChatCronOriginAccess;
use App\Services\ChatCron\CronServiceClient;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Illuminate\Bus\Queueable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Queue\InteractsWithQueue;
use Illuminate\Queue\SerializesModels;
use Illuminate\Support\Facades\DB;

final class DeliverChatCronOccurrence implements ShouldQueue
{
    use Dispatchable, InteractsWithQueue, Queueable, SerializesModels;

    public int $tries = 1;

    public function __construct(
        public readonly string $occurrenceId,
    ) {}

    public function handle(
        CronServiceClient $client,
        ChatCronOccurrenceTerminator $terminator,
        ChatCronLocking $locking,
        ChatCronOriginAccess $originAccess,
    ): void {
        $claim = $this->claim($locking);

        if ($claim === null) {
            return;
        }

        if ($claim['exhausted']) {
            $terminator->failExhaustedOccurrence($this->occurrenceId);

            return;
        }

        $leaseToken = $claim['lease_token'];
        $occurrence = $claim['occurrence']->load('cron');

        try {
            DB::transaction(fn () => $originAccess->assertActiveCronOrigin($occurrence->cron));
        } catch (CronApiException) {
            $terminator->failDispatch($occurrence, $leaseToken, 'origin_scope_denied');

            return;
        }

        $result = $client->deliver($occurrence->getKey(), $leaseToken);

        if ($result->accepted) {
            $terminator->deliver($occurrence, $leaseToken, $result);

            return;
        }

        if ($result->transient) {
            $this->handleTransient($occurrence, $leaseToken, $terminator);

            return;
        }

        $errorCode = $result->statusCode === 0 ? 'cron_service_unavailable' : 'delivery_rejected';
        $terminator->failDispatch($occurrence, $leaseToken, $errorCode);
    }

    private function claim(ChatCronLocking $locking): ?array
    {
        return DB::transaction(function () use ($locking): ?array {
            [, $occurrence] = $locking->lockOccurrence($this->occurrenceId);

            if ($occurrence === null || $occurrence->isTerminal()) {
                return null;
            }

            if ($occurrence->status === ChatCronOccurrenceStatus::Admitted) {
                return null;
            }

            if ($occurrence->status === ChatCronOccurrenceStatus::Pending
                && $occurrence->retry_at !== null
                && $occurrence->retry_at->isFuture()) {
                return null;
            }

            if ($occurrence->status === ChatCronOccurrenceStatus::Dispatching
                && $occurrence->lease_expires_at !== null
                && $occurrence->lease_expires_at->isFuture()) {
                return null;
            }

            if ($occurrence->attempts >= ChatCronOccurrence::MAX_DELIVERY_ATTEMPTS) {
                return ['exhausted' => true];
            }

            $leaseToken = bin2hex(random_bytes(16));

            $occurrence->forceFill([
                'status' => ChatCronOccurrenceStatus::Dispatching,
                'attempts' => $occurrence->attempts + 1,
                'lease_token' => $leaseToken,
                'lease_expires_at' => now()->addSeconds((int) config('envai.crons.delivery_lease_seconds')),
                'retry_at' => null,
                'last_error_code' => null,
            ])->save();

            return ['exhausted' => false, 'lease_token' => $leaseToken, 'occurrence' => $occurrence];
        });
    }

    private function handleTransient(
        ChatCronOccurrence $occurrence,
        string $leaseToken,
        ChatCronOccurrenceTerminator $terminator,
    ): void {
        if ($occurrence->attempts >= ChatCronOccurrence::MAX_DELIVERY_ATTEMPTS) {
            $terminator->failDispatch($occurrence, $leaseToken, 'delivery_transient');

            return;
        }

        $delays = config('envai.crons.delivery_retry_delays');
        $delays = is_array($delays) ? array_values($delays) : [15, 30, 60];
        $delay = (int) ($delays[$occurrence->attempts - 1] ?? end($delays));
        $terminator->retryDispatch($occurrence, $leaseToken, $delay);
    }
}
