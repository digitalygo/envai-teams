<?php

declare(strict_types=1);

namespace Tests\Support;

use Closure;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\StrayRequestException;
use PHPUnit\Framework\Assert;

final class HttpIsolation
{
    private array $unexpectedRequests = [];

    public function __construct(Factory $http)
    {
        $http->preventStrayRequests();
        $http->globalMiddleware(function (callable $handler): Closure {
            return function ($request, array $options) use ($handler) {
                try {
                    return $handler($request, $options);
                } catch (StrayRequestException $exception) {
                    $this->unexpectedRequests[] = $request->getMethod().' '.(string) $request->getUri();

                    throw $exception;
                }
            };
        });
    }

    public function assertClean(): void
    {
        Assert::assertSame([], $this->unexpectedRequests, 'Every outbound HTTP request must have an explicit test fake.');
    }
}
