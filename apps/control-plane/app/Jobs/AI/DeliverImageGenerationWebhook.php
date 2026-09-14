<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Exceptions\MediaPipelineException;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use App\Services\Media\MediaClock;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Database\UniqueConstraintViolationException;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\Facades\DB;

final class DeliverImageGenerationWebhook implements ShouldQueue
{
    use Dispatchable;

    public function __construct(
        public string $requestId,
    ) {}

    public function handle(
        OutboundWebhookPayloadFactory $payloadFactory,
        Factory $http,
        ?GenerationRetentionGuard $guard = null,
    ): void {
        try {
            $this->execute($payloadFactory, $http, $guard);
        } catch (MediaPipelineException $e) {
            throw $e;
        } catch (\Throwable) {
            throw MediaPipelineException::retryable();
        }
    }

    private function execute(
        OutboundWebhookPayloadFactory $payloadFactory,
        Factory $http,
        ?GenerationRetentionGuard $guard = null,
    ): void {
        $guard ??= app(GenerationRetentionGuard::class);

        if ($guard->activeRequest($this->requestId) === null) {
            return;
        }

        $record = ImageGenerationRequestRecord::query()->find($this->requestId);
        if ($record === null) {
            return;
        }

        try {
            $webhookUrl = $record->webhook_url;
        } catch (\Throwable) {
            return;
        }

        if ($webhookUrl === null || $webhookUrl === '' || $webhookUrl === '0') {
            return;
        }

        $parsed = parse_url($webhookUrl);
        if (! is_array($parsed) || ! isset($parsed['scheme']) || $parsed['scheme'] !== 'https') {
            return;
        }

        $deliveryEvent = $this->acquireOrCreateDeliveryEvent($webhookUrl);

        if ($deliveryEvent->status === ClientWebhookDeliveryStatus::Delivered) {
            return;
        }

        $resolvedIp = $this->resolveValidatedIp($webhookUrl);
        if ($resolvedIp === null) {
            return;
        }

        if (! $this->claimDeliveryAttempt($deliveryEvent)) {
            return;
        }

        try {
            $payload = $payloadFactory->make($record);
        } catch (\Throwable) {
            return;
        }

        $remaining = $this->remainingWholeSeconds($record);

        if ($remaining <= 0) {
            return;
        }

        if (! $guard->isActive($record->expires_at)) {
            return;
        }

        $deliveryEvent->target_url = $webhookUrl;
        $deliveryEvent->payload = $payload;

        try {
            $response = $http->withOptions($this->buildHttpOptions($webhookUrl, $resolvedIp, $remaining))
                ->post($webhookUrl, $payload);

            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            $deliveryEvent->response_status_code = $response->status();
            $deliveryEvent->status = $response->successful()
                ? ClientWebhookDeliveryStatus::Delivered
                : ClientWebhookDeliveryStatus::Failed;
            $deliveryEvent->delivered_at = $response->successful() ? now() : null;
        } catch (\Throwable) {
            if (! $guard->isActive($record->expires_at)) {
                return;
            }

            $deliveryEvent->status = ClientWebhookDeliveryStatus::Failed;
            $deliveryEvent->response_status_code = null;
        }

        if (! $guard->isActive($record->expires_at)) {
            return;
        }

        $deliveryEvent->save();
    }

    private function remainingWholeSeconds(ImageGenerationRequestRecord $record): int
    {
        $expiresAt = $record->expires_at;

        if ($expiresAt === null) {
            return 0;
        }

        return max(0, (int) app(MediaClock::class)->now()->diffInSeconds($expiresAt, false));
    }

    private function acquireOrCreateDeliveryEvent(string $webhookUrl): ImageGenerationDeliveryEvent
    {
        try {
            return ImageGenerationDeliveryEvent::query()->firstOrCreate(
                [
                    'request_id' => $this->requestId,
                    'event_name' => 'image_generation_finalized',
                ],
                [
                    'target_url' => $webhookUrl,
                    'payload' => [],
                    'attempt_count' => 0,
                    'status' => ClientWebhookDeliveryStatus::Pending,
                ],
            );
        } catch (UniqueConstraintViolationException) {
            return ImageGenerationDeliveryEvent::query()
                ->where('request_id', $this->requestId)
                ->where('event_name', 'image_generation_finalized')
                ->firstOrFail();
        }
    }

    private function claimDeliveryAttempt(ImageGenerationDeliveryEvent $deliveryEvent): bool
    {
        $excluded = [
            ClientWebhookDeliveryStatus::Attempting->value,
            ClientWebhookDeliveryStatus::Delivered->value,
        ];

        $staleThreshold = now()->subSeconds($this->staleAttemptingThresholdSeconds());

        $updated = DB::table('image_generation_delivery_events')
            ->where('id', $deliveryEvent->id)
            ->where(function ($query) use ($excluded, $staleThreshold): void {
                $query
                    ->whereNotIn('status', $excluded)
                    ->orWhere(function ($sub) use ($staleThreshold): void {
                        $sub->where('status', ClientWebhookDeliveryStatus::Attempting->value)
                            ->where('last_attempt_at', '<', $staleThreshold);
                    });
            })
            ->update([
                'status' => ClientWebhookDeliveryStatus::Attempting->value,
                'attempt_count' => DB::raw('attempt_count + 1'),
                'last_attempt_at' => now(),
                'updated_at' => now(),
            ]);

        if ($updated === 0) {
            return false;
        }

        $deliveryEvent->refresh();

        return true;
    }

    private function staleAttemptingThresholdSeconds(): int
    {
        return 60;
    }

    /**
     * @return array{timeout: int, allow_redirects: false, curl?: array<int, mixed>}
     */
    private function buildHttpOptions(string $url, string $resolvedIp, int $remainingSeconds): array
    {
        $options = [
            'timeout' => max(1, min(15, $remainingSeconds)),
            'allow_redirects' => false,
        ];

        if ($this->hostIsLiteralIp($url)) {
            return $options;
        }

        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return $options;
        }

        $parsed = parse_url($url);
        $port = isset($parsed['port']) ? (int) $parsed['port'] : 443;

        $resolveAddr = filter_var($resolvedIp, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)
            ? "[{$resolvedIp}]"
            : $resolvedIp;

        $options['curl'] = [
            \CURLOPT_RESOLVE => ["{$host}:{$port}:{$resolveAddr}"],
        ];

        return $options;
    }

    private function hostIsLiteralIp(string $url): bool
    {
        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return false;
        }

        if (filter_var($host, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return true;
        }

        $stripped = $host;
        if (str_starts_with($host, '[') && str_ends_with($host, ']')) {
            $stripped = substr($host, 1, -1);
        }

        return filter_var($stripped, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6) !== false;
    }

    private function resolveValidatedIp(string $url): ?string
    {
        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return null;
        }

        if (filter_var($host, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            if ($this->isDeniedIp($host)) {
                return null;
            }

            return $host;
        }

        $candidate = $host;
        if (str_starts_with($host, '[') && str_ends_with($host, ']')) {
            $candidate = substr($host, 1, -1);
        }

        if (filter_var($candidate, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
            if ($this->isDeniedIp($candidate)) {
                return null;
            }

            return $candidate;
        }

        return $this->resolveHostnameIp($host);
    }

    private function resolveHostnameIp(string $host): ?string
    {
        $allIps = [];

        $aRecords = gethostbynamel($host);
        if ($aRecords !== false) {
            $allIps = array_merge($allIps, $aRecords);
        }

        $aaaaRecords = dns_get_record($host, DNS_AAAA);
        if ($aaaaRecords !== false) {
            foreach ($aaaaRecords as $rr) {
                if (isset($rr['ipv6'])) {
                    $allIps[] = $rr['ipv6'];
                }
            }
        }

        if ($allIps === []) {
            return null;
        }

        foreach ($allIps as $ip) {
            if ($this->isDeniedIp($ip)) {
                return null;
            }
        }

        return $this->selectPreferredIp($allIps);
    }

    /**
     * @param  string[]  $ips
     */
    private function selectPreferredIp(array $ips): ?string
    {
        foreach ($ips as $ip) {
            if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
                return $ip;
            }
        }

        foreach ($ips as $ip) {
            if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
                return $ip;
            }
        }

        return null;
    }

    private function isDeniedIp(string $ip): bool
    {
        if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return $this->isDeniedIpv4($ip);
        }

        if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
            return $this->isDeniedIpv6($ip);
        }

        return true;
    }

    private function isDeniedIpv4(string $ip): bool
    {
        $long = ip2long($ip);
        if ($long === false) {
            return true;
        }

        if (($long & 0xFF000000) === 0x7F000000) {
            return true;
        }
        if (($long & 0xFF000000) === 0x0A000000) {
            return true;
        }
        if (($long & 0xFFF00000) === 0xAC100000) {
            return true;
        }
        if (($long & 0xFFFF0000) === 0xC0A80000) {
            return true;
        }
        if (($long & 0xFFFF0000) === 0xA9FE0000) {
            return true;
        }
        if (($long & 0xFF000000) === 0x00000000) {
            return true;
        }
        if (($long & 0xF0000000) === 0xE0000000) {
            return true;
        }
        if (($long & 0xF0000000) === 0xF0000000) {
            return true;
        }

        return false;
    }

    private function isDeniedIpv6(string $ip): bool
    {
        $bin = inet_pton($ip);
        if ($bin === false) {
            return true;
        }

        if ($ip === '::1' || $ip === '::') {
            return true;
        }

        if ($this->isIpv4MappedIpv6($bin)) {
            return true;
        }

        $firstTwo = (ord($bin[0]) << 8) | ord($bin[1]);
        if (($firstTwo & 0xFFC0) === 0xFE80) {
            return true;
        }

        if ((ord($bin[0]) & 0xFE) === 0xFC) {
            return true;
        }

        if (ord($bin[0]) === 0xFF) {
            return true;
        }

        return false;
    }

    private function isIpv4MappedIpv6(string $bin): bool
    {
        if (strlen($bin) !== 16) {
            return false;
        }

        for ($i = 0; $i < 10; $i++) {
            if ($bin[$i] !== "\x00") {
                return false;
            }
        }

        return $bin[10] === "\xFF" && $bin[11] === "\xFF";
    }
}
