<?php

declare(strict_types=1);

use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\StrayRequestException;
use PHPUnit\Framework\ExpectationFailedException;
use Tests\Support\HttpIsolation;

it('blocks unmocked transport and reports it even when application code swallows the exception', function (): void {
    $http = new Factory;
    $isolation = new HttpIsolation($http);
    $transportCalled = false;
    $request = $http->createPendingRequest()->setHandler(function () use (&$transportCalled) {
        $transportCalled = true;

        throw new RuntimeException('Actual network transport must never execute');
    });
    try {
        $request->post('https://unmocked.example/webhook');
    } catch (StrayRequestException) {
    }

    expect($transportCalled)->toBeFalse()
        ->and(fn () => $isolation->assertClean())->toThrow(ExpectationFailedException::class, 'Every outbound HTTP request must have an explicit test fake.');
});

it('permits explicit provider and webhook fixtures without replacing their assertions', function (): void {
    $http = new Factory;
    $isolation = new HttpIsolation($http);
    $http->fake([
        'https://provider.example/generate' => Factory::response(['id' => 'generation-fixture'], 201),
        'https://example.com/webhook' => Factory::response('', 204),
    ]);

    expect($http->post('https://provider.example/generate')->json('id'))->toBe('generation-fixture')
        ->and($http->post('https://example.com/webhook')->status())->toBe(204);
    $http->assertSentCount(2);
    $isolation->assertClean();
});
