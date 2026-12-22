<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use Closure;
use Illuminate\Http\Request;
use Illuminate\Session\Middleware\StartSession;

final class StartSessionWithoutAuthorization extends StartSession
{
    public function handle($request, Closure $next)
    {
        if ($request instanceof Request && $request->headers->has('Authorization')) {
            return $next($request);
        }

        return parent::handle($request, $next);
    }
}
