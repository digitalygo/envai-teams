<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Foundation\Bus\Dispatchable;
use Illuminate\Http\Client\Factory;

final class DeliverImageGenerationWebhook implements ShouldQueue
{
    use Dispatchable;

    public function __construct(
        public string $requestId,
    ) {}

    public function handle(
        OutboundWebhookPayloadFactory $payloadFactory,
        Factory $http,
    ): void {
        $record = ImageGenerationRequestRecord::query()->find($this->requestId);
        if ($record === null) {
            return;
        }

        $webhookUrl = $record->webhook_url;
        if ($webhookUrl === null || $webhookUrl === '' || $webhookUrl === '0') {
            return;
        }

        $parsed = parse_url($webhookUrl);
        if (! is_array($parsed) || ! isset($parsed['scheme']) || $parsed['scheme'] !== 'https') {
            return;
        }

        $resolvedIp = $this->resolveValidatedIp($webhookUrl);
        if ($resolvedIp === null) {
            return;
        }

        $payload = $payloadFactory->make($record);

        $deliveryEvent = new ImageGenerationDeliveryEvent;
        $deliveryEvent->request_id = $this->requestId;
        $deliveryEvent->event_name = 'image_generation_finalized';
        $deliveryEvent->target_url = $webhookUrl;
        $deliveryEvent->payload = $payload;
        $deliveryEvent->attempt_count = 1;
        $deliveryEvent->last_attempt_at = now();
        $deliveryEvent->status = ClientWebhookDeliveryStatus::Attempting;
        $deliveryEvent->save();

        try {
            $response = $http->withOptions($this->buildHttpOptions($webhookUrl, $resolvedIp))
                ->post($webhookUrl, $payload);

            $deliveryEvent->status = $response->successful()
                ? ClientWebhookDeliveryStatus::Delivered
                : ClientWebhookDeliveryStatus::Failed;
            $deliveryEvent->delivered_at = $response->successful() ? now() : null;
        } catch (\Throwable $e) {
            $deliveryEvent->status = ClientWebhookDeliveryStatus::Failed;
        }

        $deliveryEvent->save();
    }

    /**
     * @return array{timeout: int, allow_redirects: false, curl?: array<int, mixed>}
     */
    private function buildHttpOptions(string $url, string $resolvedIp): array
    {
        $options = [
            'timeout' => 15,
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

        foreach ($allIps as $ip) {
            if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
                return $ip;
            }
        }

        return $allIps[0];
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
