<?php

declare(strict_types=1);

it('does not expose the retired admin login behind a proxy or over plain HTTP', function (array $headers): void {
    $this->withServerVariables(['REMOTE_ADDR' => '10.0.0.5'])
        ->withHeaders($headers)
        ->get('http://edge-laravel.test/admin/login')
        ->assertNotFound();
})->with([
    'trusted ingress' => [['X-Forwarded-Proto' => 'https', 'X-Forwarded-Port' => '443']],
    'plain HTTP' => [[]],
]);
