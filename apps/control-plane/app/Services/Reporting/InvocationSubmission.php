<?php

declare(strict_types=1);

namespace App\Services\Reporting;

final class InvocationSubmission
{
    // OpenRouter records billing_denied only when reserving credit fails before sending the request.
    // Unknown costs or missing provider IDs on their own do not prove a request was never sent.
    // The calling query must alias the invocation as i and the canonical priced observation as chosen.
    public const string NOT_SUBMITTED_SQL = <<<'SQL'
        (
            (i.status = 'cancelled' AND i.error_code IS NOT DISTINCT FROM 'provider_not_submitted')
            OR (i.provider = 'openrouter'
                AND i.status = 'failed'
                AND i.error_code IS NOT DISTINCT FROM 'billing_denied'
                AND i.provider_request_id IS NULL
                AND i.resolved_model IS NULL
                AND chosen.amount IS NULL)
        )
        SQL;
}
