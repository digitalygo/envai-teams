<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use Closure;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

final class RejectBearerOnHumanRoutes
{
    public function handle(Request $request, Closure $next): Response
    {
        if ($request->headers->has('Authorization')) {
            return new JsonResponse([
                'error' => [
                    'type' => 'unauthenticated',
                    'message' => 'Bearer credentials are not accepted on human authentication routes.',
                ],
            ], 401);
        }

        return $next($request);
    }
}
