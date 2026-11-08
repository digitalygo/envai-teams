<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Services\Tenancy\TenantLocks;
use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpFoundation\Response;
use Throwable;

final class GuardCompanyContent
{
    public function __construct(private readonly TenantLocks $locks) {}

    public function handle(Request $request, Closure $next): Response
    {
        if ($request->isMethodSafe()) {
            return $next($request);
        }

        $company = $request->route()?->parameter('company');

        if (! is_string($company) || $company === '') {
            return $next($request);
        }

        DB::beginTransaction();

        try {
            $this->locks->lockLiveCompany($company);
            $response = $next($request);
            DB::commit();

            return $response;
        } catch (Throwable $exception) {
            DB::rollBack();

            throw $exception;
        }
    }
}
