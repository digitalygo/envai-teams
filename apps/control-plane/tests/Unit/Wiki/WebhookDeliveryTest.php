<?php

declare(strict_types=1);

use App\Jobs\Wiki\DeliverWikiWebhook;
use App\Models\SigningKey;
use App\Models\WikiWebhookDeliveryAttempt;
use App\Models\Workspace;
use App\Services\Auth\JwtCodec;
use App\Services\Wiki\WebhookEvents;
use App\Services\Wiki\WebhookSigner;
use App\Services\Wiki\WebhookTarget;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\Crypt;
use Illuminate\Support\Facades\Http;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    Http::preventStrayRequests();
    $this->workspace = Workspace::factory()->create();
    $this->operation = WikiFixtures::operation($this->workspace);
    $this->source = WikiFixtures::source($this->workspace, ['lifecycle' => 'raw']);
    $this->event = app(WebhookEvents::class)->file($this->operation, $this->source, 'processed');
    $seed = hex2bin('9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60');
    $private = "-----BEGIN PRIVATE KEY-----\n".chunk_split(base64_encode(hex2bin('302e020100300506032b657004220420').$seed), 64, "\n")."-----END PRIVATE KEY-----\n";
    $public = "-----BEGIN PUBLIC KEY-----\n".chunk_split(base64_encode(hex2bin('302a300506032b6570032100').hex2bin('d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a')), 64, "\n")."-----END PUBLIC KEY-----\n";
    SigningKey::query()->update(['is_active' => false]);
    $this->key = SigningKey::query()->create(['algorithm' => 'EdDSA', 'public_key' => $public, 'private_key' => Crypt::encryptString($private), 'is_active' => true, 'activated_at' => now()]);
    $this->target = new class extends WebhookTarget
    {
        protected function resolve(string $host): array
        {
            return ['93.184.216.34'];
        }
    };
});

it('signs exact immutable bytes and sends with DNS pinning and no redirects', function (): void {
    Http::fake(['https://hooks.example/wiki' => Http::response('', 204)]);
    (new DeliverWikiWebhook($this->event->id))->handle(app(WebhookSigner::class), $this->target);
    expect($this->event->fresh()->delivery_status)->toBe('delivered');
    Http::assertSent(function ($request): bool {
        expect($request->body())->toBe($this->event->payload);
        $timestamp = (int) $request->header('Envai-Webhook-Timestamp')[0];
        $signature = app(JwtCodec::class)->base64UrlDecode($request->header('Envai-Webhook-Signature')[0]);
        expect(app(JwtCodec::class)->verify(WebhookSigner::signingInput($this->key->id, $this->event->id, $timestamp, $request->body()), $signature, $this->key->public_key))->toBeTrue();

        return true;
    });
    (new DeliverWikiWebhook($this->event->id))->handle(app(WebhookSigner::class), $this->target);
    Http::assertSentCount(1);
    expect(WikiWebhookDeliveryAttempt::query()->count())->toBe(1);
    expect($this->target->pinnedOptions('https://hooks.example/wiki'))->toMatchArray(['allow_redirects' => false, 'proxy' => '', 'stream' => true]);
});

it('ignores malicious Retry-After on accepted 2xx', function (string $value): void {
    Http::fake(['*' => Http::response('', 200, ['Retry-After' => $value])]);
    (new DeliverWikiWebhook($this->event->id))->handle(app(WebhookSigner::class), $this->target);
    expect($this->event->fresh()->delivery_status)->toBe('delivered');
    Http::assertSentCount(1);
})->with(['not a date', str_repeat('9', 200), '999999']);

it('retries byte-identical event with append-only attempts without restarting function', function (): void {
    $original = $this->event->payload;
    Http::fake(['*' => Http::sequence()->push('', 503, ['Retry-After' => 'malformed'])->push('', 200)]);
    $job = new DeliverWikiWebhook($this->event->id);
    $job->handle(app(WebhookSigner::class), $this->target);
    expect($this->event->fresh()->delivery_status)->toBe('pending');
    $first = WikiWebhookDeliveryAttempt::query()->first()->toArray();
    $this->event->refresh()->update(['next_attempt_at' => now()->subSecond()]);
    $job->handle(app(WebhookSigner::class), $this->target);
    expect($this->event->fresh()->delivery_status)->toBe('delivered')->and($this->event->fresh()->payload)->toBe($original);
    expect(WikiWebhookDeliveryAttempt::query()->first()->toArray())->toBe($first)->and(WikiWebhookDeliveryAttempt::query()->count())->toBe(2);
    Http::assertSentCount(2);
});

it('stops permanent redirect client errors and retry requests beyond window', function (int $status, array $headers): void {
    Http::fake(['*' => Http::response('', $status, $headers)]);
    (new DeliverWikiWebhook($this->event->id))->handle(app(WebhookSigner::class), $this->target);
    expect($this->event->fresh()->delivery_status)->toBe('failed');
})->with([[302, ['Location' => 'https://127.0.0.1/']], [400, []], [429, ['Retry-After' => str_repeat('9', 200)]]]);

it('bounds response reads and exhausts deliveries without mutating event payload', function (): void {
    config(['wiki.webhooks.max_response_bytes' => 4, 'wiki.webhooks.attempt_offsets' => [0]]);
    Http::fake(['*' => Http::response(str_repeat('x', 100), 503)]);
    (new DeliverWikiWebhook($this->event->id))->handle(app(WebhookSigner::class), $this->target);
    expect($this->event->fresh()->delivery_status)->toBe('failed')->and($this->event->fresh()->error_code)->toBe('webhook_response_too_large');
    expect($this->event->fresh()->payload)->toBe($this->event->payload);
});

it('recovers expired delivery claims and refuses stale completion after reclaim', function (): void {
    $this->event->update(['delivery_status' => 'delivering', 'claim_token' => 'old', 'lease_expires_at' => now()->subSecond(), 'attempt_count' => 1, 'first_attempt_at' => now()->subMinutes(2)]);
    WikiWebhookDeliveryAttempt::query()->create(['event_id' => $this->event->id, 'attempt_number' => 1, 'claim_token' => 'old', 'started_at' => now()->subMinutes(2)]);
    Http::fake(['*' => Http::response('', 200)]);
    (new DeliverWikiWebhook($this->event->id))->handle(app(WebhookSigner::class), $this->target);
    expect(WikiWebhookDeliveryAttempt::query()->where('claim_token', 'old')->first()->outcome)->toBe('unknown')->and($this->event->fresh()->delivery_status)->toBe('delivered');
});

it('denies all nonpublic IP families mixed DNS and userinfo URLs', function (string $url): void {
    expect(fn () => $this->target->pinnedOptions($url))->toThrow(WikiException::class);
})->with(['http://example.com/', 'https://user:pass@example.com/', 'https://127.0.0.1/', 'https://10.0.0.1/', 'https://169.254.169.254/', 'https://100.64.0.1/', 'https://[::1]/', 'https://[::ffff:8.8.8.8]/', 'https://[fe80::1]/', 'https://[fc00::1]/', 'https://[2001:db8::1]/', 'https://[2001::1]/', 'https://[2001:2::1]/', 'https://[2001:10::1]/', 'https://[2001:20::1]/', 'https://[2001:1ff::1]/', 'https://[2002:7f00:1::]/', 'https://[64:ff9b::a00:1]/', 'https://[3fff:fff::1]/', 'https://[5f00::1]/']);

it('fails closed on mixed DNS answers and missing signing key without making a request', function (): void {
    $mixed = new class extends WebhookTarget
    {
        protected function resolve(string $host): array
        {
            return ['8.8.8.8', '127.0.0.1'];
        }
    };
    expect(fn () => $mixed->pinnedOptions('https://hooks.example/'))->toThrow(WikiException::class, 'unsafe webhook target');
    SigningKey::query()->delete();
    expect(fn () => app(WebhookSigner::class)->headers('evt', '{}', 10))->toThrow(WikiException::class, 'webhook signing key unavailable');
    expect(app(WebhookSigner::class)->jwks())->toBe(['keys' => []]);
    Http::assertNothingSent();
});

it('allows ordinary globally routable IPv4 and IPv6 with pinned immutable host resolution', function (): void {
    foreach (['8.8.8.8', '93.184.216.34', '2606:4700:4700::1111', '2001:4860:4860::8888'] as $ip) {
        expect($this->target->publicIp($ip))->toBeTrue();
    }
    expect($this->target->publicIp('not-an-ip'))->toBeFalse();
    expect($this->target->pinnedOptions('https://[2606:4700:4700::1111]/')['curl'])->toBe([]);
});

it('fails closed on DNS lookup errors and consumes every A and AAAA answer', function (): void {
    $resolver = new class extends WebhookTarget
    {
        public array|false $records = false;

        protected function lookup(string $host): array|false
        {
            return $this->records;
        }
    };
    expect(fn () => $resolver->pinnedOptions('https://hooks.example/'))->toThrow(WikiException::class, 'webhook dns unavailable');
    $resolver->records = [['target' => 'cname.example']];
    expect(fn () => $resolver->pinnedOptions('https://hooks.example/'))->toThrow(WikiException::class, 'webhook dns unavailable');
    $resolver->records = [['ip' => '8.8.8.8'], ['ip' => '8.8.8.8'], ['ipv6' => '2606:4700:4700::1111']];
    expect($resolver->pinnedOptions('https://hooks.example/')['curl'][CURLOPT_RESOLVE])->toBe(['hooks.example:443:8.8.8.8']);
    $resolver->records[] = ['ipv6' => '2002:a00:1::'];
    expect(fn () => $resolver->pinnedOptions('https://hooks.example/'))->toThrow(WikiException::class, 'unsafe webhook target');
});

it('keeps owner-only reported explanations out of delivered terminal webhook payloads', function (): void {
    $source = WikiFixtures::source($this->workspace);
    $message = 'The draft needs a clearer opening section before it can be catalogued.';
    WikiFixtures::assign($this->operation, $source)->update(['status' => 'failed', 'error_code' => 'managed_inbox_reported_problem', 'error_message' => $message]);
    $this->operation->update(['status' => 'failed', 'phase_results' => ['inbox' => ['status' => 'failed', 'files' => [['file_id' => $source->id, 'status' => 'failed', 'error_code' => 'managed_inbox_reported_problem']]]], 'finished_at' => now()]);
    $terminal = app(WebhookEvents::class)->terminal($this->operation, ['status' => 'complete']);
    $payload = $terminal->payload;
    Http::fake(['*' => Http::response('', 204)]);

    (new DeliverWikiWebhook($terminal->id))->handle(app(WebhookSigner::class), $this->target);

    expect($terminal->fresh()->payload)->toBe($payload)
        ->and($payload)->not->toContain($message)
        ->and(json_decode($payload, true, 512, JSON_THROW_ON_ERROR))->not->toHaveKey('reported_problems');
    Http::assertSent(fn ($request): bool => $request->body() === $payload);
});
