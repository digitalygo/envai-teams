<?php

declare(strict_types=1);

use App\Services\AI\Helpers\DnsResolver;
use App\Services\AI\Helpers\RemoteImageProber;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\Request;
use Tests\Support\FakeDnsResolver;

it('pins the checked DNS answer through an attempted rebind', function (): void {
    $resolver = new FakeDnsResolver(['images.example' => ['93.184.216.34']]);
    app()->instance(DnsResolver::class, $resolver);
    $seen = [];
    $http = new Factory;
    $http->fake(function (Request $request, array $options) use ($resolver, &$seen) {
        expect($request->url())->toBe('https://images.example:8443/image.png');
        $seen = $options;
        $resolver->addresses['images.example'] = ['127.0.0.1'];

        return Factory::response(base64_decode(validPngBase64()), 200, ['Content-Type' => 'image/png']);
    });

    expect((new RemoteImageProber($http))->probe('https://images.example:8443/image.png'))->toBe([1, 1])
        ->and($resolver->queries)->toBe(['images.example'])
        ->and($seen['curl'][CURLOPT_RESOLVE])->toBe(['images.example:8443:93.184.216.34'])
        ->and($seen['allow_redirects'])->toBeFalse()
        ->and($seen['proxy'])->toBe('')
        ->and($seen['verify'] ?? true)->toBeTrue()
        ->and($seen['timeout'])->toBe(10)
        ->and($seen['connect_timeout'])->toBe(5);
});

it('pins IPv6-only DNS and supports public IP literals', function (string $url, ?string $pin): void {
    app()->instance(DnsResolver::class, new FakeDnsResolver(['ipv6.example' => ['2606:4700:4700::1111']]));
    $seen = [];
    $http = new Factory;
    $http->fake(function (Request $request, array $options) use (&$seen) {
        $seen = $options;

        return Factory::response(base64_decode(validPngBase64()), 200, ['Content-Type' => 'image/png']);
    });

    expect((new RemoteImageProber($http))->probe($url))->toBe([1, 1]);
    if ($pin === null) {
        expect($seen['curl'] ?? [])->not->toHaveKey(CURLOPT_RESOLVE);
    } else {
        expect($seen['curl'][CURLOPT_RESOLVE])->toBe([$pin]);
    }
})->with([
    ['http://ipv6.example/image.png', 'ipv6.example:80:[2606:4700:4700::1111]'],
    ['https://8.8.8.8/image.png', null],
    ['https://[2606:4700:4700::1111]/image.png', null],
]);

it('rejects unsafe or unresolved probe targets before any HTTP request', function (string $url): void {
    app()->instance(DnsResolver::class, new FakeDnsResolver(['mixed.example' => ['93.184.216.34', 'fd00::1']]));
    $http = new Factory;
    $http->fake();

    expect((new RemoteImageProber($http))->probe($url))->toBeNull();
    $http->assertNothingSent();
})->with([
    'file:///etc/passwd',
    'https://mixed.example/image.png',
    'https://unknown.example/image.png',
    'https://127.0.0.1/image.png',
    'https://100.64.0.1/image.png',
    'https://[::ffff:127.0.0.1]/image.png',
    'https://metadata.google.internal/image.png',
]);

it('fails closed on resolver exceptions', function (): void {
    $resolver = Mockery::mock(DnsResolver::class);
    $resolver->shouldReceive('resolve')->once()->andThrow(new RuntimeException('DNS unavailable'));
    app()->instance(DnsResolver::class, $resolver);
    $http = new Factory;
    $http->fake();

    expect((new RemoteImageProber($http))->probe('https://broken.example/image.png'))->toBeNull();
    $http->assertNothingSent();
});

it('rejects unsuccessful non-image oversized or invalid probe responses', function (string $body, int $status, array $headers): void {
    $http = new Factory;
    $http->fake(['*' => Factory::response($body, $status, $headers)]);

    expect((new RemoteImageProber($http))->probe('https://example.com/image.png'))->toBeNull();
})->with([
    ['image', 503, ['Content-Type' => 'image/png']],
    ['redirect', 302, ['Location' => 'https://127.0.0.1/']],
    ['<html></html>', 200, ['Content-Type' => 'text/html']],
    ['', 200, ['Content-Type' => 'image/png']],
    ['not an image', 200, ['Content-Type' => 'image/png']],
    [str_repeat('x', 2 * 1024 * 1024 + 1), 200, ['Content-Type' => 'image/png']],
]);

it('returns no probe result on transport failure', function (): void {
    $http = new Factory;
    $http->fake(fn () => throw new RuntimeException('transport failure'));

    expect((new RemoteImageProber($http))->probe('https://example.com/image.png'))->toBeNull();
});
