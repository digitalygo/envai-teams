<?php

declare(strict_types=1);

use App\Jobs\AI\DeliverImageGenerationWebhook;
use App\Services\AI\Helpers\DnsResolver;
use App\Services\AI\Helpers\HostDnsValidator;
use App\Services\AI\Helpers\NativeDnsResolver;
use App\Services\AI\Helpers\RemoteImageProber;
use Illuminate\Http\Client\Factory;
use Tests\Support\FakeDnsResolver;

it('binds the native resolver in production configuration', function (): void {
    $this->app->forgetInstance(DnsResolver::class);

    expect(app(DnsResolver::class))->toBeInstanceOf(NativeDnsResolver::class);
});

it('normalizes DNS records without losing either address family', function (): void {
    $resolver = new class extends NativeDnsResolver
    {
        protected function lookup(string $host): array|false
        {
            expect($host)->toBe('images.example');

            return [
                ['type' => 'CNAME', 'target' => 'cdn.example'],
                ['type' => 'A', 'ip' => '93.184.216.34'],
                ['type' => 'AAAA', 'ipv6' => '2606:4700:4700::1111'],
                ['type' => 'A', 'ip' => '93.184.216.34'],
            ];
        }
    };

    expect($resolver->resolve('images.example'))->toBe(['93.184.216.34', '2606:4700:4700::1111']);
});

it('fails closed for incomplete or malformed DNS records', function (array|false $records): void {
    $resolver = new class($records) extends NativeDnsResolver
    {
        public function __construct(private array|false $records) {}

        protected function lookup(string $host): array|false
        {
            return $this->records;
        }
    };

    expect($resolver->resolve('images.example'))->toBe([]);
})->with([
    'query failure' => [false],
    'empty response' => [[]],
    'missing address' => [[['type' => 'A']]],
    'invalid address' => [[['type' => 'A', 'ip' => 'not-an-ip']]],
    'wrong address family' => [[['type' => 'AAAA', 'ipv6' => '127.0.0.1']]],
    'nonstring address' => [[['type' => 'A', 'ip' => 123]]],
    'malformed after safe address' => [[['type' => 'A', 'ip' => '93.184.216.34'], ['type' => 'AAAA']]],
]);

it('fails closed when the DNS client raises an exception', function (): void {
    $resolver = new class extends NativeDnsResolver
    {
        protected function lookup(string $host): array|false
        {
            throw new ErrorException('DNS temporarily unavailable');
        }
    };

    expect($resolver->resolve('images.example'))->toBe([])
        ->and((new NativeDnsResolver)->resolve("\0"))->toBe([]);
});

it('rejects a private address anywhere in a mixed DNS answer', function (array $addresses): void {
    $resolver = new FakeDnsResolver(['mixed.example' => $addresses]);
    app()->instance(DnsResolver::class, $resolver);

    expect(HostDnsValidator::isHostSafe('https://mixed.example/image.png'))->toBeFalse()
        ->and(HostDnsValidator::resolveSafeIp('https://mixed.example/image.png'))->toBeNull();

    $job = new DeliverImageGenerationWebhook('test-request');
    $method = new ReflectionMethod($job, 'resolveValidatedIp');
    expect($method->invoke($job, 'https://mixed.example/webhook'))->toBeNull();
})->with([
    'public A and private AAAA' => [['93.184.216.34', 'fd00::1']],
    'private A and public AAAA' => [['10.0.0.1', '2606:4700:4700::1111']],
    'public A and mapped private address' => [['93.184.216.34', '::ffff:127.0.0.1']],
    'malformed address' => [['93.184.216.34', 'not-an-ip']],
    'no addresses' => [[]],
]);

it('supports IPv6-only DNS answers without requiring an A record', function (): void {
    app()->instance(DnsResolver::class, new FakeDnsResolver(['ipv6.example' => ['2606:4700:4700::1111']]));

    expect(HostDnsValidator::isHostSafe('https://ipv6.example/image.png'))->toBeTrue()
        ->and(HostDnsValidator::resolveSafeIp('https://ipv6.example/image.png'))->toBe('2606:4700:4700::1111');

    $job = new DeliverImageGenerationWebhook('test-request');
    expect((new ReflectionMethod($job, 'resolveValidatedIp'))->invoke($job, 'https://ipv6.example/webhook'))
        ->toBe('2606:4700:4700::1111');
});

it('never resolves literal addresses or explicitly denied hostnames', function (): void {
    $resolver = new FakeDnsResolver;
    app()->instance(DnsResolver::class, $resolver);

    expect(HostDnsValidator::isHostSafe('https://8.8.8.8/image.png'))->toBeTrue()
        ->and(HostDnsValidator::resolveSafeIp('https://[2606:4700:4700::1111]/image.png'))->toBe('2606:4700:4700::1111')
        ->and(HostDnsValidator::isHostSafe('https://localhost/image.png'))->toBeFalse()
        ->and(HostDnsValidator::resolveSafeIp('https://metadata.google.internal/image.png'))->toBeNull()
        ->and($resolver->queries)->toBe([]);
});

it('pins image webhook egress without redirects or proxy DNS', function (): void {
    $job = new DeliverImageGenerationWebhook('test-request');
    $options = (new ReflectionMethod($job, 'buildHttpOptions'))->invoke($job, 'https://example.com:8443/webhook', '2606:4700:4700::1111', 100);

    expect($options['proxy'])->toBe('')
        ->and($options['allow_redirects'])->toBeFalse()
        ->and($options['curl'][CURLOPT_RESOLVE])->toBe(['example.com:8443:[2606:4700:4700::1111]']);
});

it('rejects special ranges and every spelling of local IPv6 before egress', function (string $address): void {
    $literal = str_contains($address, ':') ? '['.$address.']' : $address;
    $resolver = new FakeDnsResolver(['mixed.example' => ['93.184.216.34', $address]]);
    app()->instance(DnsResolver::class, $resolver);
    $job = new DeliverImageGenerationWebhook('test-request');
    $method = new ReflectionMethod($job, 'resolveValidatedIp');
    $http = new Factory;
    $http->fake();
    $prober = new RemoteImageProber($http);

    foreach (['https://'.$literal.'/image.png', 'https://mixed.example/image.png'] as $url) {
        expect(HostDnsValidator::isHostSafe($url))->toBeFalse()
            ->and(HostDnsValidator::resolveSafeIp($url))->toBeNull()
            ->and($method->invoke($job, $url))->toBeNull()
            ->and($prober->probe($url))->toBeNull();
    }
    $http->assertNothingSent();
})->with([
    '0:0:0:0:0:0:0:1', '::0001', '0:0:0:0:0:0:0:0', '::0000',
    'fec0::1', '::ffff:127.0.0.1', '64:ff9b::7f00:1', '64:ff9b:1::7f00:1',
    '2002:7f00:1::', '2001::1', '2001:2::1', '2001:10::1', '2001:20::1',
    '2001:db8::1', '3fff::1', '100.64.0.1', '198.18.0.1',
]);
