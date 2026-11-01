<?php

declare(strict_types=1);

namespace App\Services\Billing;

use Illuminate\Http\JsonResponse;
use RuntimeException;

final class BillingException extends RuntimeException
{
    public function __construct(
        public readonly string $errorCode,
        public readonly int $status = 402,
        public readonly array $context = [],
    ) {
        parent::__construct(str_replace('_', ' ', $errorCode));
    }

    public function render(): JsonResponse
    {
        $notice = is_array($this->context['notice'] ?? null) ? $this->context['notice'] : [];
        $allowedNoticeKeys = ['id', 'type', 'reason', 'scope', 'reset_at', 'currency'];

        if (in_array($notice['scope'] ?? null, ['project', 'api_key'], true)) {
            $allowedNoticeKeys = [...$allowedNoticeKeys, 'amount', 'remaining'];
        }

        $notice = array_intersect_key($notice, array_flip($allowedNoticeKeys));
        $safeNotice = [];

        foreach ($notice as $key => $value) {
            if (is_string($value) && $value !== '') {
                $safeNotice[$key] = $value;
            }
        }

        return response()->json([
            'error' => [
                'type' => 'billing_error',
                'code' => $this->errorCode,
                'details' => $safeNotice === [] ? null : ['notice' => $safeNotice],
            ],
        ], $this->status);
    }
}
