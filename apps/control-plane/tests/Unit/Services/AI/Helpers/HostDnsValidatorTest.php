<?php

declare(strict_types=1);

use App\Services\AI\Helpers\HostDnsValidator;

describe('HostDnsValidator isDeniedIp', function (): void {
    $ref = new ReflectionClass(HostDnsValidator::class);
    $method = $ref->getMethod('isDeniedIp');

    it('denies non-IP strings', function () use ($method): void {
        expect($method->invoke(null, 'not-an-ip'))->toBeTrue();
    });

    it('denies loopback IPv4', function () use ($method): void {
        expect($method->invoke(null, '127.0.0.1'))->toBeTrue();
        expect($method->invoke(null, '127.255.255.255'))->toBeTrue();
    });

    it('denies private IPv4 ranges', function () use ($method): void {
        expect($method->invoke(null, '10.0.0.1'))->toBeTrue();
        expect($method->invoke(null, '10.255.255.255'))->toBeTrue();
        expect($method->invoke(null, '172.16.0.1'))->toBeTrue();
        expect($method->invoke(null, '172.31.255.255'))->toBeTrue();
        expect($method->invoke(null, '192.168.0.1'))->toBeTrue();
        expect($method->invoke(null, '192.168.255.255'))->toBeTrue();
    });

    it('denies link-local and special IPv4', function () use ($method): void {
        expect($method->invoke(null, '169.254.1.1'))->toBeTrue();
        expect($method->invoke(null, '169.254.169.254'))->toBeTrue();
        expect($method->invoke(null, '0.0.0.0'))->toBeTrue();
        expect($method->invoke(null, '0.255.255.255'))->toBeTrue();
        expect($method->invoke(null, '100.64.0.1'))->toBeTrue();
        expect($method->invoke(null, '100.127.255.255'))->toBeTrue();
        expect($method->invoke(null, '198.18.0.1'))->toBeTrue();
        expect($method->invoke(null, '198.19.255.255'))->toBeTrue();
        expect($method->invoke(null, '224.0.0.1'))->toBeTrue();
        expect($method->invoke(null, '239.255.255.255'))->toBeTrue();
        expect($method->invoke(null, '240.0.0.1'))->toBeTrue();
        expect($method->invoke(null, '255.255.255.255'))->toBeTrue();
    });

    it('allows public IPv4', function () use ($method): void {
        expect($method->invoke(null, '8.8.8.8'))->toBeFalse();
        expect($method->invoke(null, '1.1.1.1'))->toBeFalse();
        expect($method->invoke(null, '93.184.216.34'))->toBeFalse();
    });

    it('denies loopback and unspecified IPv6', function () use ($method): void {
        expect($method->invoke(null, '::1'))->toBeTrue();
        expect($method->invoke(null, '::'))->toBeTrue();
    });

    it('denies link-local and unique-local IPv6', function () use ($method): void {
        expect($method->invoke(null, 'fe80::1'))->toBeTrue();
        expect($method->invoke(null, 'fe80::dead:beef'))->toBeTrue();
        expect($method->invoke(null, 'fc00::1'))->toBeTrue();
        expect($method->invoke(null, 'fdff:ffff:ffff:ffff:ffff:ffff:ffff:ffff'))->toBeTrue();
    });

    it('denies multicast IPv6', function () use ($method): void {
        expect($method->invoke(null, 'ff02::1'))->toBeTrue();
        expect($method->invoke(null, 'ff00::'))->toBeTrue();
    });

    it('allows public IPv6', function () use ($method): void {
        expect($method->invoke(null, '2606:4700:4700::1111'))->toBeFalse();
        expect($method->invoke(null, '2a00:1450:4001:82b::200e'))->toBeFalse();
    });

    it('denies IPv4-mapped IPv6 unconditionally', function () use ($method): void {
        expect($method->invoke(null, '::ffff:127.0.0.1'))->toBeTrue();
        expect($method->invoke(null, '::ffff:169.254.169.254'))->toBeTrue();
        expect($method->invoke(null, '::ffff:10.0.0.1'))->toBeTrue();
        expect($method->invoke(null, '::ffff:192.168.1.1'))->toBeTrue();
        expect($method->invoke(null, '::ffff:8.8.8.8'))->toBeTrue();
    });

    it('denies IPv4-mapped IPv6 with zero-prefix notation', function () use ($method): void {
        expect($method->invoke(null, '0:0:0:0:0:ffff:127.0.0.1'))->toBeTrue();
    });
});

describe('HostDnsValidator isHostSafe', function (): void {
    it('returns false for empty host URL', function (): void {
        expect(HostDnsValidator::isHostSafe('https:///path'))->toBeFalse();
    });

    it('returns false for denied literal IPv4', function (): void {
        expect(HostDnsValidator::isHostSafe('https://127.0.0.1/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://10.0.0.1/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://192.168.1.1/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://169.254.169.254/image.jpg'))->toBeFalse();
    });

    it('returns true for allowed public IPv4', function (): void {
        expect(HostDnsValidator::isHostSafe('https://8.8.8.8/image.jpg'))->toBeTrue();
        expect(HostDnsValidator::isHostSafe('https://1.1.1.1/image.jpg'))->toBeTrue();
    });

    it('returns false for denied literal IPv6', function (): void {
        expect(HostDnsValidator::isHostSafe('https://[::1]/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://[::]/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://[fe80::1]/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://[fc00::1]/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://[ff02::1]/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://[::ffff:127.0.0.1]/image.jpg'))->toBeFalse();
    });

    it('returns false for denied hostname patterns', function (): void {
        expect(HostDnsValidator::isHostSafe('https://localhost/image.jpg'))->toBeFalse();
        expect(HostDnsValidator::isHostSafe('https://metadata.google.internal/image.jpg'))->toBeFalse();
    });

    it('returns false for unresolvable hostname', function (): void {
        expect(HostDnsValidator::isHostSafe('https://nonexistent.internal.invalid/image.jpg'))->toBeFalse();
    });

    it('returns true for publicly resolvable hostname', function (): void {
        expect(HostDnsValidator::isHostSafe('https://example.com/image.jpg'))->toBeTrue();
    });
});

describe('HostDnsValidator resolveSafeIp', function (): void {
    $ref = new ReflectionClass(HostDnsValidator::class);
    $method = $ref->getMethod('resolveSafeIp');

    it('returns null for empty host URL', function () use ($method): void {
        expect($method->invoke(null, 'https:///path'))->toBeNull();
    });

    it('returns null for non-parseable URL', function () use ($method): void {
        expect($method->invoke(null, 'not-a-url'))->toBeNull();
    });

    it('returns the IP for an allowed public literal IPv4', function () use ($method): void {
        expect($method->invoke(null, 'https://8.8.8.8/image.jpg'))->toBe('8.8.8.8');
    });

    it('returns null for a denied literal IPv4', function () use ($method): void {
        expect($method->invoke(null, 'https://127.0.0.1/image.jpg'))->toBeNull();
        expect($method->invoke(null, 'https://10.0.0.1/image.jpg'))->toBeNull();
        expect($method->invoke(null, 'https://100.64.0.1/image.jpg'))->toBeNull();
        expect($method->invoke(null, 'https://198.18.0.1/image.jpg'))->toBeNull();
    });

    it('returns null for denied hostname patterns', function () use ($method): void {
        expect($method->invoke(null, 'https://localhost/image.jpg'))->toBeNull();
        expect($method->invoke(null, 'https://metadata.google.internal/image.jpg'))->toBeNull();
    });

    it('returns null for unresolvable hostname', function () use ($method): void {
        expect($method->invoke(null, 'https://nonexistent.internal.invalid/image.jpg'))->toBeNull();
    });

    it('returns an IP for a publicly resolvable hostname', function () use ($method): void {
        $ip = $method->invoke(null, 'https://example.com/image.jpg');
        expect($ip)->not->toBeNull();
        expect(filter_var($ip, FILTER_VALIDATE_IP))->not->toBeFalse();
    });
});
