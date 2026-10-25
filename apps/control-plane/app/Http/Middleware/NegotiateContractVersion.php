<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Support\ContractVersion;
use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

final class NegotiateContractVersion
{
    public function handle(Request $request, Closure $next, string $minimum = '2'): Response
    {
        $version = ContractVersion::selected($request);
        if ($version < (int) $minimum) {
            ContractVersion::upgradeRequired();
        }
        $response = $next($request);
        if ($response->isSuccessful()) {
            $response->headers->set(ContractVersion::HEADER, (string) $version);
            $response->setVary(ContractVersion::HEADER, false);
        }

        return $response;
    }
}
