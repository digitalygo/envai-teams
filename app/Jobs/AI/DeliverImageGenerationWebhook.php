<?php

declare(strict_types=1);

namespace App\Jobs\AI;

use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use Illuminate\Contracts\Queue\ShouldQueue;
use Illuminate\Http\Client\Factory;

final class DeliverImageGenerationWebhook implements ShouldQueue
{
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

        if (! $this->isWebhookHostPubliclyRoutable($webhookUrl)) {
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
            $response = $http->withOptions([
                'timeout' => 15,
                'allow_redirects' => false,
            ])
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

    private function isWebhookHostPubliclyRoutable(string $url): bool
    {
        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return false;
        }

        $ips = gethostbynamel($host);
        if ($ips === false) {
            $ips = [];
        }

        $aaaaRecords = dns_get_record($host, DNS_AAAA);
        if ($aaaaRecords !== false) {
            foreach ($aaaaRecords as $rr) {
                if (isset($rr['ipv6'])) {
                    $ips[] = $rr['ipv6'];
                }
            }
        }

        foreach ($ips as $ip) {
            if ($this->isDeniedIp($ip)) {
                return false;
            }
        }

        return true;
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
}
