<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Auth\ProjectKeyPrincipal;
use App\Models\User;
use Closure;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Contracts\Auth\Middleware\AuthenticatesRequests;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Symfony\Component\HttpFoundation\Response;

final class AuthenticatePrincipal implements AuthenticatesRequests
{
    public function handle(Request $request, Closure $next): Response
    {
        if ($request->headers->has('Authorization')) {
            $principal = Auth::guard('api-key')->user();

            if (! $principal instanceof ProjectKeyPrincipal) {
                throw new AuthenticationException;
            }

            Auth::shouldUse('api-key');

            return $next($request);
        }

        $user = Auth::guard('web')->user();

        if (! $user instanceof User) {
            throw new AuthenticationException;
        }

        Auth::shouldUse('web');

        return $next($request);
    }
}
