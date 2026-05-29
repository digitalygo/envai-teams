<?php

use Illuminate\Auth\AuthenticationException;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;
use Illuminate\Foundation\Configuration\Middleware;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Validation\ValidationException;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        web: __DIR__.'/../routes/web.php',
        api: __DIR__.'/../routes/api.php',
        commands: __DIR__.'/../routes/console.php',
        health: '/up',
    )
    ->withMiddleware(function (Middleware $middleware): void {
        //
    })
    ->withExceptions(function (Exceptions $exceptions): void {
        $exceptions->render(function (AuthenticationException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => [
                        'type' => 'unauthenticated',
                        'message' => 'You must be authenticated to access this resource.',
                    ],
                ], 401);
            }

            return null;
        });

        $exceptions->render(function (ValidationException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => [
                        'type' => 'validation_error',
                        'message' => 'The given data was invalid.',
                        'details' => $e->errors(),
                    ],
                ], 422);
            }

            return null;
        });

        $exceptions->render(function (NotFoundHttpException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => [
                        'type' => 'not_found',
                        'message' => 'The requested resource was not found.',
                    ],
                ], 404);
            }

            return null;
        });

        $exceptions->render(function (AccessDeniedHttpException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => [
                        'type' => 'access_denied',
                        'message' => 'You do not have permission to access this resource.',
                    ],
                ], 403);
            }

            return null;
        });

        $exceptions->render(function (Throwable $e, Request $request): ?JsonResponse {
            if ($request->is('api/*') && ! $e instanceof AuthenticationException && ! $e instanceof ValidationException && ! $e instanceof NotFoundHttpException && ! $e instanceof AccessDeniedHttpException) {
                return response()->json([
                    'error' => [
                        'type' => 'server_error',
                        'message' => 'An unexpected error occurred.',
                    ],
                ], 500);
            }

            return null;
        });
    })->create();
