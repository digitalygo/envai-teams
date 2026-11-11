<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Auth\ProjectKeyPrincipal;
use App\Models\User;
use Closure;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

final class RequireVerifiedHumanEmail
{
    public function handle(Request $request, Closure $next): Response
    {
        $user = $request->user();

        if ($user instanceof ProjectKeyPrincipal) {
            return $next($request);
        }

        if (! $user instanceof User || ! $user->hasVerifiedEmail()) {
            return new JsonResponse([
                'error' => [
                    'type' => 'email_not_verified',
                    'message' => 'Your email address is not verified.',
                ],
            ], 403);
        }

        return $next($request);
    }
}
