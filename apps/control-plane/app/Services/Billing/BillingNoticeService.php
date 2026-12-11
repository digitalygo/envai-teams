<?php

declare(strict_types=1);

namespace App\Services\Billing;

use App\Models\ApiKey;
use App\Models\BillingNotice;
use App\Models\BillingWallet;
use App\Models\Company;
use App\Models\Project;
use App\Services\Billing\Data\NoticeRequest;
use App\Services\Billing\Data\NoticeSnapshot;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class BillingNoticeService
{
    public function record(NoticeRequest $request): NoticeSnapshot
    {
        if (! Company::query()->whereKey($request->companyId)->exists()) {
            throw new BillingException('billing_company_not_found', 404);
        }

        if ($request->projectId !== null) {
            $project = Project::query()->whereKey($request->projectId)->first();

            if ($project === null || (string) $project->company_id !== $request->companyId) {
                throw new BillingException('billing_notice_invalid', 422);
            }

            if ($request->apiKeyId !== null) {
                $apiKey = ApiKey::query()
                    ->whereKey($request->apiKeyId)
                    ->where('project_id', $request->projectId)
                    ->first();

                if ($apiKey === null) {
                    throw new BillingException('billing_notice_invalid', 422);
                }
            }
        }

        if ($request->scope !== 'company' && $request->projectId === null) {
            throw new BillingException('billing_notice_invalid', 422);
        }

        return DB::transaction(function () use ($request): NoticeSnapshot {
            $existing = BillingNotice::query()->where('dedupe_key', $request->dedupeKey)->first();

            if ($existing !== null) {
                if ($existing->type !== $request->type
                    || $existing->reason !== $request->reason
                    || $existing->scope !== $request->scope
                    || $existing->company_id !== $request->companyId) {
                    throw new BillingException('billing_notice_conflict', 409);
                }

                return NoticeSnapshot::fromModel($existing);
            }

            $walletRevision = (int) (BillingWallet::query()
                ->where('company_id', $request->companyId)
                ->value('revision') ?? 0);

            $notice = BillingNotice::query()->create([
                'dedupe_key' => $request->dedupeKey,
                'company_id' => $request->companyId,
                'project_id' => $request->projectId,
                'api_key_id' => $request->apiKeyId,
                'chat_id' => $request->chatId,
                'turn_id' => $request->turnId,
                'type' => $request->type,
                'reason' => $request->reason,
                'scope' => $request->scope,
                'public_data' => $this->sanitizePublicData($request),
                'status' => 'pending',
                'wallet_revision' => $walletRevision,
            ]);

            return NoticeSnapshot::fromModel($notice);
        });
    }

    public function markDispatched(string $noticeId): NoticeSnapshot
    {
        return DB::transaction(function () use ($noticeId): NoticeSnapshot {
            $notice = BillingNotice::query()->whereKey($noticeId)->lockForUpdate()->first();

            if ($notice === null) {
                throw new BillingException('billing_notice_not_found', 404);
            }

            if ($notice->dispatched_at !== null) {
                return NoticeSnapshot::fromModel($notice);
            }

            $notice->forceFill([
                'status' => 'dispatched',
                'dispatched_at' => CarbonImmutable::now('UTC'),
                'last_error_code' => null,
            ])->save();

            return NoticeSnapshot::fromModel($notice->refresh());
        });
    }

    public function markFailed(string $noticeId, string $errorCode): NoticeSnapshot
    {
        return DB::transaction(function () use ($noticeId, $errorCode): NoticeSnapshot {
            $notice = BillingNotice::query()->whereKey($noticeId)->lockForUpdate()->first();

            if ($notice === null) {
                throw new BillingException('billing_notice_not_found', 404);
            }

            if ($notice->dispatched_at !== null) {
                return NoticeSnapshot::fromModel($notice);
            }

            $notice->forceFill([
                'status' => 'failed',
                'last_error_code' => $errorCode,
            ])->save();

            return NoticeSnapshot::fromModel($notice->refresh());
        });
    }

    private function sanitizePublicData(NoticeRequest $request): array
    {
        if ($request->type === 'billing.credit_exhausted') {
            return array_intersect_key($request->publicData, array_flip(['scope', 'currency']));
        }

        $allowed = array_intersect_key($request->publicData, array_flip(['scope', 'currency', 'reset_at', 'amount', 'remaining']));
        $clean = [];

        foreach ($allowed as $key => $value) {
            if ($value === null || is_string($value) || is_bool($value)) {
                $clean[$key] = $value;
            }
        }

        return $clean;
    }
}
