<?php

declare(strict_types=1);

use App\Jobs\AI\DeliverImageGenerationWebhook;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;

function createDeliverableRecord(string $webhookUrl): ImageGenerationRequestRecord
{
    $record = new ImageGenerationRequestRecord;
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = $webhookUrl;
    $record->callback_token = '';
    $record->provider = 'replicate';
    $record->status = GenerationStatus::Succeeded;
    $record->submitted_at = now();
    $record->completed_at = now();
    $record->result_payload = ['model' => 'google/nano-banana-2', 'images' => []];
    $record->save();

    return $record;
}

describe('DeliverImageGenerationWebhook DNS egress guard', function (): void {
    it('delivers to public HTTPS URL', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        Http::fake([
            'https://example.com/webhook' => Http::response('', 200),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://example.com/webhook';
        });
    });

    it('does not deliver when webhook_url is empty', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = '';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = ['model' => 'google/nano-banana-2', 'images' => []];
        $record->save();

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver for non-HTTPS scheme', function (): void {
        $record = createDeliverableRecord('http://example.com/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });
});

describe('DeliverImageGenerationWebhook IP deny logic', function (): void {
    beforeEach(function (): void {
        $this->job = new DeliverImageGenerationWebhook('any-id');
        $this->ref = new ReflectionClass($this->job);
    });

    it('denies loopback IPv4 addresses', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv4');

        expect($method->invoke($this->job, '127.0.0.1'))->toBeTrue();
        expect($method->invoke($this->job, '127.255.255.255'))->toBeTrue();
    });

    it('denies private IPv4 address ranges', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv4');

        expect($method->invoke($this->job, '10.0.0.1'))->toBeTrue();
        expect($method->invoke($this->job, '10.255.255.255'))->toBeTrue();
        expect($method->invoke($this->job, '172.16.0.1'))->toBeTrue();
        expect($method->invoke($this->job, '172.31.255.255'))->toBeTrue();
        expect($method->invoke($this->job, '192.168.0.1'))->toBeTrue();
        expect($method->invoke($this->job, '192.168.255.255'))->toBeTrue();
    });

    it('denies link-local and special IPv4 addresses', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv4');

        expect($method->invoke($this->job, '169.254.1.1'))->toBeTrue();
        expect($method->invoke($this->job, '169.254.169.254'))->toBeTrue();
        expect($method->invoke($this->job, '0.0.0.0'))->toBeTrue();
        expect($method->invoke($this->job, '0.255.255.255'))->toBeTrue();
        expect($method->invoke($this->job, '224.0.0.1'))->toBeTrue();
        expect($method->invoke($this->job, '239.255.255.255'))->toBeTrue();
        expect($method->invoke($this->job, '240.0.0.1'))->toBeTrue();
        expect($method->invoke($this->job, '255.255.255.255'))->toBeTrue();
    });

    it('allows public IPv4 addresses', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv4');

        expect($method->invoke($this->job, '8.8.8.8'))->toBeFalse();
        expect($method->invoke($this->job, '1.1.1.1'))->toBeFalse();
        expect($method->invoke($this->job, '93.184.216.34'))->toBeFalse();
    });

    it('denies loopback and unspecified IPv6 addresses', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv6');

        expect($method->invoke($this->job, '::1'))->toBeTrue();
        expect($method->invoke($this->job, '::'))->toBeTrue();
    });

    it('denies link-local and unique-local IPv6 addresses', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv6');

        expect($method->invoke($this->job, 'fe80::1'))->toBeTrue();
        expect($method->invoke($this->job, 'fe80::dead:beef'))->toBeTrue();
        expect($method->invoke($this->job, 'fc00::1'))->toBeTrue();
        expect($method->invoke($this->job, 'fdff:ffff:ffff:ffff:ffff:ffff:ffff:ffff'))->toBeTrue();
    });

    it('denies multicast IPv6 addresses', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv6');

        expect($method->invoke($this->job, 'ff02::1'))->toBeTrue();
        expect($method->invoke($this->job, 'ff00::'))->toBeTrue();
    });

    it('allows public IPv6 addresses', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv6');

        expect($method->invoke($this->job, '2001:db8::1'))->toBeFalse();
        expect($method->invoke($this->job, '2a00:1450:4001:82b::200e'))->toBeFalse();
    });

    it('denies invalid IP via isDeniedIp wrapper', function (): void {
        $method = $this->ref->getMethod('isDeniedIp');

        expect($method->invoke($this->job, 'not-an-ip'))->toBeTrue();
    });
});

describe('DeliverImageGenerationWebhook price in payload', function (): void {
    it('includes price in outbound webhook payload', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = ['model' => 'google/nano-banana-2', 'images' => []];
        $record->price_amount_micros = 67_000;
        $record->price_currency = 'USD';
        $record->price_source = 'calculated';
        $record->save();

        $payload = app(OutboundWebhookPayloadFactory::class)->make($record);

        expect($payload)->toHaveKey('price');
        expect($payload['price']['amount'])->toBe('0.067000');
        expect($payload['price']['currency'])->toBe('USD');
        expect($payload['price']['source'])->toBe('calculated');
    });

    it('omits price in outbound payload when not set', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $payload = app(OutboundWebhookPayloadFactory::class)->make($record);

        expect($payload)->not->toHaveKey('price');
    });
});
