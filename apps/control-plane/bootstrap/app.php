<?php

use App\Exceptions\CronApiException;
use App\Http\Middleware\AuthenticateCronService;
use App\Http\Middleware\NegotiateContractVersion;
use App\Http\Middleware\PreserveWikiRawDescriptionWhitespace;
use App\Http\Middleware\RequireDevelopmentOrTestingEnvironment;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemFailure;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;
use Illuminate\Foundation\Configuration\Middleware;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Routing\Exceptions\InvalidSignatureException;
use Illuminate\Support\Facades\Route;
use Illuminate\Validation\ValidationException;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Symfony\Component\HttpKernel\Exception\TooManyRequestsHttpException;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        web: __DIR__.'/../routes/web.php',
        api: __DIR__.'/../routes/api.php',
        commands: __DIR__.'/../routes/console.php',
        health: '/up',
        then: function (): void {
            Route::middleware(['cron.service'])->prefix('internal')->group(base_path('routes/internal.php'));
        },
    )
    ->withMiddleware(function (Middleware $middleware): void {
        $middleware->api(append: [PreserveWikiRawDescriptionWhitespace::class]);

        $middleware->alias([
            'env.local_testing' => RequireDevelopmentOrTestingEnvironment::class,
            'cron.service' => AuthenticateCronService::class,
            'contract' => NegotiateContractVersion::class,
        ]);

        $middleware->trustProxies(
            at: '*',
            headers: Request::HEADER_X_FORWARDED_FOR | Request::HEADER_X_FORWARDED_PORT | Request::HEADER_X_FORWARDED_PROTO,
        );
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
            if ($request->is('api/*') || $request->is('internal/*')) {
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

        $exceptions->render(function (InvalidSignatureException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => [
                        'type' => 'access_denied',
                        'message' => 'Invalid or expired signature.',
                    ],
                ], 403);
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

        $exceptions->render(function (UnknownModelException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => [
                        'type' => 'validation_error',
                        'message' => 'The given data was invalid.',
                        'details' => [
                            'model' => ['Unknown or unsupported model.'],
                        ],
                    ],
                ], 422);
            }

            return null;
        });

        $exceptions->render(function (ProviderResponseException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                $hasIntentionalStatusCode = $e->statusCode > 0;

                $safeMeta = [];
                $allowedKeys = ['field', 'model', 'error_type'];
                foreach ($allowedKeys as $key) {
                    if (array_key_exists($key, $e->meta)) {
                        $safeMeta[$key] = $e->meta[$key];
                    }
                }

                return response()->json([
                    'error' => [
                        'type' => $hasIntentionalStatusCode ? 'provider_error' : 'validation_error',
                        'message' => $e->getMessage(),
                        'details' => $safeMeta !== [] ? $safeMeta : null,
                    ],
                ], $hasIntentionalStatusCode ? $e->statusCode : 422);
            }

            return null;
        });

        $exceptions->render(function (TooManyRequestsHttpException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                return response()->json([
                    'error' => [
                        'type' => 'too_many_requests',
                        'message' => 'Too Many Attempts.',
                    ],
                ], 429, $e->getHeaders());
            }

            return null;
        });

        $exceptions->render(function (FakeFilesystemException $e, Request $request): ?JsonResponse {
            if ($request->is('api/*')) {
                [$type, $message, $status] = match ($e->failure()) {
                    FakeFilesystemFailure::NotFound => ['file_not_found', 'The requested file or directory was not found.', 404],
                    FakeFilesystemFailure::Conflict => ['file_conflict', 'The operation conflicts with the current state of the file or directory.', 409],
                    FakeFilesystemFailure::InvalidPath => ['invalid_path', 'The provided path is invalid.', 422],
                    FakeFilesystemFailure::Truncated => ['file_too_large', 'The file is too large to read.', 422],
                    FakeFilesystemFailure::MalformedResponse => ['file_service_error', 'The file service returned an invalid response.', 422],
                    FakeFilesystemFailure::Unavailable => ['file_service_unavailable', 'The file service is temporarily unavailable.', 503],
                };

                return response()->json([
                    'error' => [
                        'type' => $type,
                        'message' => $message,
                    ],
                ], $status);
            }

            return null;
        });

        $exceptions->render(function (CronApiException $e, Request $request): ?JsonResponse {
            return response()->json([
                'error' => [
                    'type' => $e->errorType,
                    'code' => $e->errorType,
                    'message' => 'The cron request could not be completed.',
                ],
            ], $e->statusCode);
        });

        $exceptions->render(function (Throwable $e, Request $request): ?JsonResponse {
            if (($request->is('api/*') || $request->is('internal/*')) && ! $e instanceof AuthenticationException && ! $e instanceof ValidationException && ! $e instanceof NotFoundHttpException && ! $e instanceof AccessDeniedHttpException && ! $e instanceof UnknownModelException && ! $e instanceof ProviderResponseException && ! $e instanceof FakeFilesystemException) {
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
