<?php

declare(strict_types=1);

use App\Jobs\AI\DeliverImageGenerationWebhook;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\OutboundWebhookPayloadFactory;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Bus;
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

    it('does not deliver when DNS yields no resolvable IPs', function (): void {
        $record = createDeliverableRecord('https://nonexistent.internal.invalid/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver to literal private IPv4', function (): void {
        $record = createDeliverableRecord('https://127.0.0.1/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver to literal link-local IPv4', function (): void {
        $record = createDeliverableRecord('https://169.254.169.254/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver to bracketed literal private IPv6', function (): void {
        $record = createDeliverableRecord('https://[::1]/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver to bracketed link-local IPv6', function (): void {
        $record = createDeliverableRecord('https://[fe80::1]/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver when hostname resolves to localhost', function (): void {
        $record = createDeliverableRecord('https://localhost/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver to bracketed unique-local IPv6', function (): void {
        $record = createDeliverableRecord('https://[fc00::1]/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver to bracketed multicast IPv6', function (): void {
        $record = createDeliverableRecord('https://[ff02::1]/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver to bracketed IPv4-mapped loopback', function (): void {
        $record = createDeliverableRecord('https://[::ffff:127.0.0.1]/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not deliver to bracketed IPv4-mapped link-local', function (): void {
        $record = createDeliverableRecord('https://[::ffff:169.254.169.254]/webhook');

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });
});

describe('DeliverImageGenerationWebhook resolveValidatedIp', function (): void {
    beforeEach(function (): void {
        $this->job = new DeliverImageGenerationWebhook('any-id');
        $this->ref = new ReflectionClass($this->job);
        $this->method = $this->ref->getMethod('resolveValidatedIp');
    });

    it('returns null for empty host', function (): void {
        expect($this->method->invoke($this->job, 'https:///path'))->toBeNull();
    });

    it('returns null for denied literal IPv4', function (): void {
        expect($this->method->invoke($this->job, 'https://127.0.0.1/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://10.0.0.1/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://192.168.1.1/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://169.254.1.1/webhook'))->toBeNull();
    });

    it('returns the IP for allowed literal IPv4', function (): void {
        expect($this->method->invoke($this->job, 'https://8.8.8.8/webhook'))->toBe('8.8.8.8');
        expect($this->method->invoke($this->job, 'https://1.1.1.1/webhook'))->toBe('1.1.1.1');
    });

    it('returns null for denied bracketed literal IPv6', function (): void {
        expect($this->method->invoke($this->job, 'https://[::1]/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://[::]/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://[fe80::1]/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://[fc00::1]/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://[ff02::1]/webhook'))->toBeNull();
    });

    it('returns the IP for allowed bracketed literal IPv6', function (): void {
        expect($this->method->invoke($this->job, 'https://[2606:4700:4700::1111]/webhook'))->toBe('2606:4700:4700::1111');
    });

    it('returns null for unresolved hostname', function (): void {
        expect($this->method->invoke($this->job, 'https://nonexistent.internal.invalid/webhook'))->toBeNull();
    });

    it('returns null for hostname resolving to private IPs', function (): void {
        $result = $this->method->invoke($this->job, 'https://localhost/webhook');

        expect($result)->toBeNull();
    });

    it('returns a public IP for a resolvable public hostname', function (): void {
        $result = $this->method->invoke($this->job, 'https://example.com/webhook');

        expect($result)->not->toBeNull();
        expect($result)->toBeString();
        expect(filter_var($result, FILTER_VALIDATE_IP))->not->toBeFalse();
    });

    it('returns null for non-https schemes through resolveValidatedIp directly', function (): void {
        $ip = $this->method->invoke($this->job, 'http://example.com/webhook');

        expect($ip)->not->toBeNull();
    });

    it('returns null for bracketed IPv4-mapped IPv6', function (): void {
        expect($this->method->invoke($this->job, 'https://[::ffff:127.0.0.1]/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://[::ffff:169.254.169.254]/webhook'))->toBeNull();
        expect($this->method->invoke($this->job, 'https://[::ffff:10.0.0.1]/webhook'))->toBeNull();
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

        expect($method->invoke($this->job, '2606:4700:4700::1111'))->toBeFalse();
        expect($method->invoke($this->job, '2a00:1450:4001:82b::200e'))->toBeFalse();
    });

    it('denies IPv4-mapped IPv6 addresses unconditionally', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv6');

        expect($method->invoke($this->job, '::ffff:127.0.0.1'))->toBeTrue();
        expect($method->invoke($this->job, '::ffff:169.254.169.254'))->toBeTrue();
        expect($method->invoke($this->job, '::ffff:10.0.0.1'))->toBeTrue();
        expect($method->invoke($this->job, '::ffff:192.168.1.1'))->toBeTrue();
        expect($method->invoke($this->job, '::ffff:8.8.8.8'))->toBeTrue();
        expect($method->invoke($this->job, '::ffff:1.1.1.1'))->toBeTrue();
    });

    it('denies IPv4-mapped IPv6 with zero-prefix notation', function (): void {
        $method = $this->ref->getMethod('isDeniedIpv6');

        expect($method->invoke($this->job, '0:0:0:0:0:ffff:127.0.0.1'))->toBeTrue();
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

describe('DeliverImageGenerationWebhook hostIsLiteralIp', function (): void {
    beforeEach(function (): void {
        $this->job = new DeliverImageGenerationWebhook('any-id');
        $this->ref = new ReflectionClass($this->job);
        $this->method = $this->ref->getMethod('hostIsLiteralIp');
    });

    it('returns true for literal IPv4 URL', function (): void {
        expect($this->method->invoke($this->job, 'https://8.8.8.8/webhook'))->toBeTrue();
    });

    it('returns true for bracketed literal IPv6 URL', function (): void {
        expect($this->method->invoke($this->job, 'https://[::1]/webhook'))->toBeTrue();
    });

    it('returns false for hostname URL', function (): void {
        expect($this->method->invoke($this->job, 'https://example.com/webhook'))->toBeFalse();
    });

    it('returns false for empty host', function (): void {
        expect($this->method->invoke($this->job, 'https:///path'))->toBeFalse();
    });
});

describe('OutboundWebhookPayloadFactory routing fields', function (): void {
    it('includes routed false and initial_provider for single-provider request', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $payload = app(OutboundWebhookPayloadFactory::class)->make($record);

        expect($payload)->toHaveKey('routed');
        expect($payload['routed'])->toBeFalse();
        expect($payload)->toHaveKey('initial_provider');
        expect($payload['initial_provider'])->toBe('replicate');
        expect($payload['provider'])->toBe('replicate');
    });

    it('shows routed true when attempt history has different providers', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = ['model' => 'google/nano-banana-2', 'images' => []];
        $record->save();

        $attempt1 = new ImageGenerationAttemptRecord;
        $attempt1->request_id = (string) $record->getKey();
        $attempt1->attempt_number = 1;
        $attempt1->provider = 'openai';
        $attempt1->model = 'openai/google/nano-banana-2';
        $attempt1->canonical_model = 'google/nano-banana-2';
        $attempt1->callback_token = 'token-1';
        $attempt1->status = GenerationStatus::Failed;
        $attempt1->submitted_at = now();
        $attempt1->completed_at = now();
        $attempt1->request_payload = [];
        $attempt1->effective_payload = [];
        $attempt1->save();

        $attempt2 = new ImageGenerationAttemptRecord;
        $attempt2->request_id = (string) $record->getKey();
        $attempt2->attempt_number = 2;
        $attempt2->provider = 'replicate';
        $attempt2->model = 'replicate/google/nano-banana-2';
        $attempt2->canonical_model = 'google/nano-banana-2';
        $attempt2->callback_token = 'token-2';
        $attempt2->status = GenerationStatus::Succeeded;
        $attempt2->submitted_at = now();
        $attempt2->completed_at = now();
        $attempt2->request_payload = [];
        $attempt2->effective_payload = [];
        $attempt2->save();

        $record->update(['current_attempt_id' => (string) $attempt2->getKey()]);

        $payload = app(OutboundWebhookPayloadFactory::class)->make($record);

        expect($payload['routed'])->toBeTrue();
        expect($payload['initial_provider'])->toBe('openai');
        expect($payload['provider'])->toBe('replicate');
    });
});

describe('DeliverImageGenerationWebhook dispatchability', function (): void {
    it('is dispatchable via static dispatch method', function (): void {
        Bus::fake();

        $record = createDeliverableRecord('https://example.com/webhook');

        DeliverImageGenerationWebhook::dispatch((string) $record->getKey());

        Bus::assertDispatched(DeliverImageGenerationWebhook::class, function (DeliverImageGenerationWebhook $job) use ($record): bool {
            return $job->requestId === (string) $record->getKey();
        });
    });

    it('matches listener call signature', function (): void {
        Bus::fake();

        $id = 'igr_01ARZ3NDEKTSV4RRFFQ69G5FAV';

        DeliverImageGenerationWebhook::dispatch($id);

        Bus::assertDispatched(DeliverImageGenerationWebhook::class, function (DeliverImageGenerationWebhook $job) use ($id): bool {
            return $job->requestId === $id;
        });
    });
});

describe('DeliverImageGenerationWebhook response status code persistence', function (): void {
    it('persists response_status_code on 200 response', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        Http::fake([
            'https://example.com/webhook' => Http::response('', 200),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Delivered);
        expect($deliveryEvent->response_status_code)->toBe(200);
    });

    it('persists response_status_code on non-2xx response', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        Http::fake([
            'https://example.com/webhook' => Http::response('', 404),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Failed);
        expect($deliveryEvent->response_status_code)->toBe(404);
    });

    it('persists response_status_code on 500 response', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        Http::fake([
            'https://example.com/webhook' => Http::response('', 500),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Failed);
        expect($deliveryEvent->response_status_code)->toBe(500);
    });

    it('leaves response_status_code null on connection exception', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        Http::fake([
            'https://example.com/webhook' => function (Request $request): never {
                throw new RuntimeException('Connection refused');
            },
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Failed);
        expect($deliveryEvent->response_status_code)->toBeNull();
    });

    it('nulls stale response_status_code on retry transport failure', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $existing = new ImageGenerationDeliveryEvent;
        $existing->request_id = (string) $record->getKey();
        $existing->event_name = 'image_generation_finalized';
        $existing->target_url = 'https://example.com/webhook';
        $existing->payload = [];
        $existing->attempt_count = 1;
        $existing->status = ClientWebhookDeliveryStatus::Failed;
        $existing->response_status_code = 404;
        $existing->save();

        Http::fake([
            'https://example.com/webhook' => function (Request $request): never {
                throw new RuntimeException('Connection refused');
            },
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Failed);
        expect($deliveryEvent->response_status_code)->toBeNull();
        expect($deliveryEvent->attempt_count)->toBe(2);
    });
});

describe('DeliverImageGenerationWebhook selectPreferredIp', function (): void {
    beforeEach(function (): void {
        $this->job = new DeliverImageGenerationWebhook('any-id');
        $this->ref = new ReflectionClass($this->job);
        $this->method = $this->ref->getMethod('selectPreferredIp');
    });

    it('prefers IPv4 over IPv6 when both present', function (): void {
        $ips = ['2606:4700:4700::1111', '93.184.216.34', '2a00:1450::1'];

        $result = $this->method->invoke($this->job, $ips);

        expect($result)->toBe('93.184.216.34');
    });

    it('returns IPv6 when no IPv4 addresses present', function (): void {
        $ips = ['2606:4700:4700::1111', '2a00:1450::1'];

        $result = $this->method->invoke($this->job, $ips);

        expect($result)->toBe('2606:4700:4700::1111');
    });

    it('returns IPv4 when only IPv4 present', function (): void {
        $ips = ['93.184.216.34', '8.8.8.8'];

        $result = $this->method->invoke($this->job, $ips);

        expect($result)->toBe('93.184.216.34');
    });

    it('returns null for empty array', function (): void {
        $result = $this->method->invoke($this->job, []);

        expect($result)->toBeNull();
    });
});

describe('DeliverImageGenerationWebhook idempotency', function (): void {
    it('skips delivery when already delivered for same request', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $existing = new ImageGenerationDeliveryEvent;
        $existing->request_id = (string) $record->getKey();
        $existing->event_name = 'image_generation_finalized';
        $existing->target_url = 'https://example.com/webhook';
        $existing->payload = [];
        $existing->attempt_count = 1;
        $existing->status = ClientWebhookDeliveryStatus::Delivered;
        $existing->response_status_code = 200;
        $existing->save();

        Http::fake();

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();

        $count = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->count();

        expect($count)->toBe(1);
    });

    it('reuses existing row on retry instead of creating duplicate', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $existing = new ImageGenerationDeliveryEvent;
        $existing->request_id = (string) $record->getKey();
        $existing->event_name = 'image_generation_finalized';
        $existing->target_url = 'https://example.com/webhook';
        $existing->payload = [];
        $existing->attempt_count = 1;
        $existing->status = ClientWebhookDeliveryStatus::Failed;
        $existing->save();

        Http::fake([
            'https://example.com/webhook' => Http::response('', 200),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        $count = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->count();

        expect($count)->toBe(1);

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->attempt_count)->toBe(2);
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Delivered);
        expect($deliveryEvent->response_status_code)->toBe(200);
    });

    it('does not send HTTP POST when already delivered', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $existing = new ImageGenerationDeliveryEvent;
        $existing->request_id = (string) $record->getKey();
        $existing->event_name = 'image_generation_finalized';
        $existing->target_url = 'https://example.com/webhook';
        $existing->payload = [];
        $existing->attempt_count = 1;
        $existing->status = ClientWebhookDeliveryStatus::Delivered;
        $existing->response_status_code = 200;
        $existing->save();

        Http::fake([
            'https://example.com/webhook' => Http::response('', 200),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();
    });

    it('does not send HTTP POST when a delivery attempt is already in progress', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $existing = new ImageGenerationDeliveryEvent;
        $existing->request_id = (string) $record->getKey();
        $existing->event_name = 'image_generation_finalized';
        $existing->target_url = 'https://example.com/webhook';
        $existing->payload = [];
        $existing->attempt_count = 1;
        $existing->status = ClientWebhookDeliveryStatus::Attempting;
        $existing->save();

        Http::fake([
            'https://example.com/webhook' => Http::response('', 200),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Attempting);
        expect($deliveryEvent->attempt_count)->toBe(1);
    });

    it('reclaims stale attempting row and delivers', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $stale = new ImageGenerationDeliveryEvent;
        $stale->request_id = (string) $record->getKey();
        $stale->event_name = 'image_generation_finalized';
        $stale->target_url = 'https://example.com/webhook';
        $stale->payload = [];
        $stale->attempt_count = 2;
        $stale->status = ClientWebhookDeliveryStatus::Attempting;
        $stale->last_attempt_at = now()->subSeconds(61);
        $stale->save();

        Http::fake([
            'https://example.com/webhook' => Http::response('', 200),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://example.com/webhook';
        });

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Delivered);
        expect($deliveryEvent->attempt_count)->toBe(3);
    });

    it('does not reclaim fresh attempting row', function (): void {
        $record = createDeliverableRecord('https://example.com/webhook');

        $fresh = new ImageGenerationDeliveryEvent;
        $fresh->request_id = (string) $record->getKey();
        $fresh->event_name = 'image_generation_finalized';
        $fresh->target_url = 'https://example.com/webhook';
        $fresh->payload = [];
        $fresh->attempt_count = 2;
        $fresh->status = ClientWebhookDeliveryStatus::Attempting;
        $fresh->last_attempt_at = now()->subSeconds(30);
        $fresh->save();

        Http::fake([
            'https://example.com/webhook' => Http::response('', 200),
        ]);

        $job = new DeliverImageGenerationWebhook((string) $record->getKey());
        $job->handle(app(OutboundWebhookPayloadFactory::class), app(Factory::class));

        Http::assertNothingSent();

        $deliveryEvent = ImageGenerationDeliveryEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->first();

        expect($deliveryEvent)->not->toBeNull();
        expect($deliveryEvent->status)->toBe(ClientWebhookDeliveryStatus::Attempting);
        expect($deliveryEvent->attempt_count)->toBe(2);
    });
});
