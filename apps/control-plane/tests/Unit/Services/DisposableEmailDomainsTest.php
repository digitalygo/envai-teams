<?php

declare(strict_types=1);

use App\Services\DisposableEmailDomains;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Illuminate\Validation\ValidationException;

it('checks the bundled disposable list locally by domain boundaries', function (string $email, bool $blocked): void {
    Http::fake();
    expect(app(DisposableEmailDomains::class)->isBlocked($email))->toBe($blocked);
    Http::assertNothingSent();
})->with([
    ['person@guerrillamailblock.com', true],
    ['PERSON@MAILINATOR.COM', true],
    ['person@nested.mailinator.com', true],
    ['person@mailinator.com.', true],
    ['person@ｍａｉｌｉｎａｔｏｒ.com', true],
    ['person@mailinator.com.example.org', false],
    ['person@qa-notmailinator.com', false],
    ['person@mailinator.com.evil.example.org', false],
    ['person@example.com', false],
    ['person@envai.it', false],
    ['missing-domain', false],
    ['person@', false],
]);

it('allows an explicit trusted domain by DNS boundary', function (): void {
    config(['disposable-email-domains.allowed_domains' => ['mailinator.com']]);
    $service = app(DisposableEmailDomains::class);
    expect($service->isBlocked('person@sub.mailinator.com'))->toBeFalse()
        ->and($service->isBlocked('person@guerrillamailblock.com'))->toBeTrue();
});

it('returns a validation error for a blocked mail domain', function (): void {
    expect(fn () => app(DisposableEmailDomains::class)->assertAllowed('abc@mailinator.com'))
        ->toThrow(ValidationException::class);
    app(DisposableEmailDomains::class)->assertAllowed('abc@example.com');
});

it('refreshes without making per-address requests or discarding last-known-good data on errors', function (): void {
    $fresh = trim((string) file_get_contents(resource_path('disposable-email-domains/domains.txt')))."\nqa-disposable-20270101.example.com\n";
    $badResponses = [Http::response('server error', 503), Http::response('redirect', 302), Http::response("guerrillamailblock.com\nmailinator.com\n"), Http::response($fresh."<html>invalid</html>\n"), Http::response(str_repeat('x', 8 * 1024 * 1024 + 1)), Http::response(str_replace('mailinator.com', 'modified-not-required.example.com', $fresh))];
    $responses = Http::fakeSequence(DisposableEmailDomains::SOURCE)->push($fresh);

    foreach ($badResponses as $bad) {
        $responses->pushResponse($bad);
    }
    $this->artisan('security:refresh-disposable-email-domains')->assertSuccessful();
    $service = app(DisposableEmailDomains::class);
    expect($service->isBlocked('person@qa-disposable-20270101.example.com'))->toBeTrue();
    Http::assertSentCount(1);
    $good = Cache::get(DisposableEmailDomains::CACHE_KEY);
    expect($good)->toBeString();

    foreach ($badResponses as $bad) {
        $this->artisan('security:refresh-disposable-email-domains')->assertFailed();
        expect(Cache::get(DisposableEmailDomains::CACHE_KEY))->toBe($good)
            ->and($service->isBlocked('person@qa-disposable-20270101.example.com'))->toBeTrue();
    }
});

it('retains the offline bundled protection on cache corruption or outage', function (): void {
    Cache::forever(DisposableEmailDomains::CACHE_KEY, 'malformed');
    expect(app(DisposableEmailDomains::class)->isBlocked('person@mailinator.com'))->toBeTrue();
    Cache::shouldReceive('get')->with(DisposableEmailDomains::CACHE_KEY)->andThrow(new RuntimeException('Cache offline'));
    expect(app(DisposableEmailDomains::class)->isBlocked('person@guerrillamailblock.com'))->toBeTrue();
});
