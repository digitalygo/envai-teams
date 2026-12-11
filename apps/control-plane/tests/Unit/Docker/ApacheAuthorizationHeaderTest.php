<?php

declare(strict_types=1);

use App\Http\Middleware\RejectBearerOnHumanRoutes;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

it('uses CGIPassAuth in the production apache document root', function (): void {
    $contents = (string) file_get_contents(base_path('docker/production/apache-laravel.conf'));

    expect($contents)->not->toContain('SetEnvIf Authorization')
        ->toContain('CGIPassAuth On')
        ->toContain('Options -Indexes +FollowSymLinks')
        ->toContain('AllowOverride None')
        ->toContain('Require all granted')
        ->toContain('CustomLog /proc/self/fd/1 envai');

    expect(substr_count($contents, 'CGIPassAuth On'))->toBe(1);

    preg_match('#<Directory /var/www/html/public>(?<directory>.*?)</Directory>#s', $contents, $matches);

    expect($matches['directory'] ?? null)->toBeString()
        ->toContain('CGIPassAuth On')
        ->not->toContain('SetEnvIf');
});

it('keeps strict authorization presence on human routes', function (array $server, bool $present, int $status): void {
    $request = Request::create('/api/v1/auth/csrf', 'GET', [], [], [], $server);
    $middleware = app(RejectBearerOnHumanRoutes::class);
    $response = $middleware->handle($request, fn (): Response => new JsonResponse([], Response::HTTP_OK));

    expect($request->headers->has('Authorization'))->toBe($present)
        ->and($response->getStatusCode())->toBe($status);
})->with([
    'absent' => [[], false, Response::HTTP_OK],
    'explicit empty' => [['HTTP_AUTHORIZATION' => ''], true, Response::HTTP_UNAUTHORIZED],
    'bearer bogus' => [['HTTP_AUTHORIZATION' => 'Bearer envai_sk_bogus'], true, Response::HTTP_UNAUTHORIZED],
    'basic bogus' => [['HTTP_AUTHORIZATION' => 'Basic bogus'], true, Response::HTTP_UNAUTHORIZED],
    'malformed opaque' => [['HTTP_AUTHORIZATION' => 'opaque-without-scheme'], true, Response::HTTP_UNAUTHORIZED],
]);
