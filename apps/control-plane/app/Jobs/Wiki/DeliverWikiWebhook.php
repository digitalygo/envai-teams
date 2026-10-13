<?php

declare(strict_types=1);

namespace App\Jobs\Wiki;

use App\Models\WikiOperation;
use App\Models\WikiWebhookDeliveryAttempt;
use App\Models\WikiWebhookEvent;
use App\Services\Wiki\WebhookSigner;
use App\Services\Wiki\WebhookTarget;
use App\Services\Wiki\WikiException;
use Carbon\CarbonImmutable;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Queue\Queueable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Throwable;

final class DeliverWikiWebhook implements ShouldQueue
{
    use Queueable;

    public int $tries = 1;

    public function __construct(public string $eventId) {}

    public function handle(WebhookSigner $signer, WebhookTarget $targets): void
    {
        $claimed = DB::transaction(function (): ?array {
            $event = WikiWebhookEvent::query()->lockForUpdate()->find($this->eventId);
            $now = $this->databaseNow();
            if ($event === null || in_array($event->delivery_status, ['delivered', 'failed'], true) || $event->next_attempt_at?->gt($now) || $event->lease_expires_at?->gt($now)) {
                return null;
            }
            $offsets = config('wiki.webhooks.attempt_offsets', [0, 60, 300, 900, 3600, 14400, 43200, 82800]);
            if ($event->attempt_count >= count($offsets) || $event->first_attempt_at !== null && $event->first_attempt_at->addSeconds((int) config('wiki.webhooks.delivery_window_seconds', 86400))->lt($now)) {
                $event->update(['delivery_status' => 'failed', 'error_code' => 'delivery_exhausted']);

                return null;
            }
            WikiWebhookDeliveryAttempt::query()->where('event_id', $event->id)->whereNull('finished_at')->update(['finished_at' => now(), 'outcome' => 'unknown', 'error_code' => 'worker_lease_expired']);
            $token = (string) Str::uuid();
            $event->update(['delivery_status' => 'delivering', 'claim_token' => $token, 'lease_expires_at' => $now->addSeconds(60), 'attempt_count' => $event->attempt_count + 1, 'first_attempt_at' => $event->first_attempt_at ?? $now]);
            $attempt = WikiWebhookDeliveryAttempt::query()->create(['event_id' => $event->id, 'attempt_number' => $event->attempt_count, 'claim_token' => $token, 'started_at' => now()]);

            return [$event, $attempt];
        });
        if ($claimed === null) {
            return;
        }
        [$event, $attempt] = $claimed;
        $status = null;
        $error = null;
        $retryAfter = null;
        try {
            $operation = WikiOperation::query()->findOrFail($event->operation_id);
            $url = $operation->webhook_url;
            $options = $targets->pinnedOptions($url);
            $headers = $signer->headers($event->id, $event->payload, now()->timestamp);
            $response = Http::withOptions($options)->withHeaders($headers)->withBody($event->payload, 'application/json')->post($url);
            $status = $response->status();
            $stream = $response->toPsrResponse()->getBody()->detach();
            if (! is_resource($stream)) {
                throw new WikiException('webhook_response_unreadable', 502);
            }
            $bytes = 0;
            $deadline = hrtime(true) + (int) config('wiki.webhooks.timeout', 15) * 1_000_000_000;
            try {
                while (! ($status >= 200 && $status < 300) && ! feof($stream)) {
                    if (hrtime(true) >= $deadline) {
                        throw new WikiException('webhook_response_timeout', 504);
                    }
                    stream_set_timeout($stream, max(1, min(5, (int) (($deadline - hrtime(true)) / 1_000_000_000))));
                    $chunk = fread($stream, 8192);
                    if ($chunk === false || (stream_get_meta_data($stream)['timed_out'] ?? false)) {
                        throw new WikiException('webhook_response_timeout', 504);
                    }
                    $bytes += strlen($chunk);
                    if ($bytes > (int) config('wiki.webhooks.max_response_bytes', 65_536)) {
                        throw new WikiException('webhook_response_too_large', 502);
                    }
                }
            } finally {
                fclose($stream);
            }
            if ($status === 408 || $status === 429 || $status >= 500) {
                $retryAfter = $this->retryAfter($response->header('Retry-After'));
            }
        } catch (Throwable $e) {
            $error = $e instanceof WikiException ? $e->errorCode : 'webhook_transport_failed';
        }
        DB::transaction(function () use ($event, $attempt, $status, $error, $retryAfter): void {
            $current = WikiWebhookEvent::query()->lockForUpdate()->findOrFail($event->id);
            if ($current->claim_token !== $attempt->claim_token || ! $current->lease_expires_at?->gt($this->databaseNow())) {
                return;
            }
            $delivered = $error === null && $status >= 200 && $status < 300;
            $retryable = $status === null ? $error !== null : ($status === 408 || $status === 429 || $status >= 500);
            if ($error === 'unsafe_webhook_target' || $error === 'invalid_webhook_url') {
                $retryable = false;
            }
            $offsets = config('wiki.webhooks.attempt_offsets');
            $next = isset($offsets[$current->attempt_count]) ? $current->first_attempt_at->addSeconds($offsets[$current->attempt_count]) : null;
            if ($retryAfter !== null && ($next === null || $retryAfter->gt($next))) {
                $next = $retryAfter;
            }
            if ($next !== null && $next->gt($current->first_attempt_at->addSeconds((int) config('wiki.webhooks.delivery_window_seconds', 86400)))) {
                $next = null;
            }
            $retry = ! $delivered && $retryable && $next !== null && $current->attempt_count < count($offsets);
            $attempt->update(['finished_at' => now(), 'outcome' => $delivered ? 'delivered' : 'failed', 'http_status' => $status, 'error_code' => $error, 'next_retry_at' => $retry ? $next : null]);
            $current->update(['delivery_status' => $delivered ? 'delivered' : ($retry ? 'pending' : 'failed'), 'delivered_at' => $delivered ? now() : null, 'next_attempt_at' => $retry ? $next : null, 'error_code' => $error, 'claim_token' => null, 'lease_expires_at' => null]);
        });
    }

    private function retryAfter(string $value): ?CarbonImmutable
    {
        if ($value === '') {
            return null;
        }
        $window = (int) config('wiki.webhooks.delivery_window_seconds', 86400);
        if (ctype_digit($value)) {
            return CarbonImmutable::now()->addSeconds(strlen($value) > 6 ? $window + 1 : min((int) $value, $window + 1));
        }
        $date = \DateTimeImmutable::createFromFormat(DATE_RFC7231, $value);
        $errors = \DateTimeImmutable::getLastErrors();

        return $date === false || is_array($errors) && ($errors['warning_count'] > 0 || $errors['error_count'] > 0) ? null : CarbonImmutable::instance($date);
    }

    private function databaseNow(): CarbonImmutable
    {
        return DB::getDriverName() === 'pgsql' ? CarbonImmutable::parse(DB::scalar('SELECT clock_timestamp()')) : CarbonImmutable::now();
    }
}
