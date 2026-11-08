<?php

declare(strict_types=1);

namespace App\Services\Billing\Data;

use App\Services\Billing\BillingException;

final readonly class NoticeRequest
{
    public function __construct(
        public string $companyId,
        public ?string $projectId,
        public ?string $apiKeyId,
        public ?string $chatId,
        public ?string $turnId,
        public string $type,
        public string $reason,
        public string $scope,
        public string $dedupeKey,
        public array $publicData = [],
    ) {
        if (! in_array($type, ['billing.limit_reached', 'billing.credit_exhausted'], true)) {
            throw new BillingException('billing_notice_invalid', 422);
        }

        if (! in_array($scope, ['company', 'project', 'api_key'], true)) {
            throw new BillingException('billing_notice_invalid', 422);
        }

        if (trim($companyId) === '' || trim($reason) === '' || trim($dedupeKey) === '') {
            throw new BillingException('billing_notice_invalid', 422);
        }

        if ($scope !== 'company' && $apiKeyId !== null && $projectId === null) {
            throw new BillingException('billing_notice_invalid', 422);
        }
    }
}
