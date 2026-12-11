<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\ProjectContext;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

final class RequireProjectKey
{
    public function __construct(
        private readonly ProjectAccess $access,
        private readonly ProjectContext $context,
    ) {}

    public function handle(Request $request, Closure $next): Response
    {
        $this->access->assertPaidBoundary($this->context);

        return $next($request);
    }
}
