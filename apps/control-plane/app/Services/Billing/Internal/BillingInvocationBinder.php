<?php

declare(strict_types=1);

namespace App\Services\Billing\Internal;

use App\Models\AiInvocation;
use App\Models\BillingReservation;
use App\Models\Company;
use App\Models\Project;
use App\Services\Billing\BillingException;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use Illuminate\Support\Facades\DB;

final class BillingInvocationBinder
{
    public function bind(
        array $data,
        bool $requireLiveLease = true,
        bool $requireActiveKey = true,
        bool $includeTrashedParents = false,
    ): BoundInvocation {
        $invocation = AiInvocation::query()->whereKey($data['invocation_id'])->first();

        if ($invocation === null
            || $invocation->project_id !== $data['project_id']
            || $invocation->api_key_id !== $data['api_key_id']
            || $invocation->workspace_id !== $data['workspace_id']
            || $invocation->origin_type !== $data['origin_type']
            || $invocation->origin_id !== $data['origin_id']
            || ! is_string($invocation->owner_token)
            || ! is_string($data['owner_token'])
            || ! hash_equals($invocation->owner_token, $data['owner_token'])) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if (! in_array($invocation->origin_type, ['turn', 'wiki_operation', 'upload', 'classification'], true)) {
            throw new BillingException('billing_source_unbound', 409);
        }

        if ($requireLiveLease && (! in_array($invocation->status, ['prepared', 'submitting', 'running'], true) || ! $this->leaseIsLive($invocation))) {
            throw new BillingException('billing_source_unbound', 409);
        }

        if (array_key_exists('purpose', $data) && $data['purpose'] !== $invocation->purpose) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if (array_key_exists('operation', $data)) {
            $operation = $invocation->origin_type === 'classification' ? 'decisions' : ($invocation->phase ?? $invocation->purpose);

            if ($data['operation'] !== $operation) {
                throw new BillingException('billing_source_mismatch', 409);
            }
        }

        $project = ($includeTrashedParents ? Project::withTrashed() : Project::query())
            ->whereKey($invocation->project_id)
            ->first();
        $company = $project === null
            ? null
            : ($includeTrashedParents ? Company::withTrashed() : Company::query())
                ->whereKey($project->company_id)
                ->first();

        if ($project === null || $company === null) {
            throw new BillingException('billing_project_not_found', 404);
        }

        if ($requireActiveKey && ! DB::table('api_keys')
            ->where('id', $invocation->api_key_id)
            ->where('project_id', $invocation->project_id)
            ->whereNull('revoked_at')
            ->where(fn ($query) => $query->whereNull('expires_at')->orWhere('expires_at', '>', DB::raw($this->databaseNowExpression())))
            ->exists()) {
            throw new BillingException('billing_api_key_not_found', 404);
        }

        $scope = DB::table('ai_usage_scopes')
            ->where('origin_type', $invocation->origin_type)
            ->where('origin_id', $invocation->origin_id)
            ->where('project_id', $invocation->project_id)
            ->where('api_key_id', $invocation->api_key_id)
            ->where('workspace_id', $invocation->workspace_id)
            ->first();

        if ($scope === null) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        if ($requireLiveLease && ($scope->close_requested_at !== null || $scope->status !== 'open')) {
            throw new BillingException('billing_source_unbound', 409);
        }

        $chatId = is_string($scope->chat_id) ? $scope->chat_id : null;

        if (array_key_exists('chat_id', $data) && $data['chat_id'] !== $chatId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $claimToken = isset($data['claim_token']) ? (string) $data['claim_token'] : null;
        $rawFence = $data['claim_fence'] ?? null;
        $fence = is_int($rawFence)
            ? $rawFence
            : (is_string($rawFence) && ctype_digit($rawFence) ? (int) $rawFence : null);
        $this->assertClaimPair($claimToken, $fence);

        if ($requireLiveLease) {
            $this->assertParentProof($invocation, $claimToken, $fence, $chatId);
        }

        $context = new ReservationContext(
            (string) $project->company_id,
            (string) $invocation->project_id,
            (string) $invocation->api_key_id,
            (string) $invocation->workspace_id,
            $chatId,
            $invocation->origin_type === 'turn' ? (string) $invocation->origin_id : null,
            (string) $invocation->origin_type,
            (string) $invocation->origin_id,
        );

        $source = new ReservationSource(
            BillingReservation::SOURCE_AI_INVOCATION,
            (string) $invocation->getKey(),
            (string) $invocation->owner_token,
            $claimToken,
            $fence,
        );

        return new BoundInvocation($invocation, $context, $source);
    }

    public function assertReservationIdentity(BillingReservation $reservation, array $data): BoundInvocation
    {
        if ($reservation->source_kind !== BillingReservation::SOURCE_AI_INVOCATION
            || $reservation->invocation_id !== $data['invocation_id']
            || $reservation->project_id !== $data['project_id']
            || $reservation->api_key_id !== $data['api_key_id']
            || $reservation->workspace_id !== $data['workspace_id']
            || $reservation->origin_type !== $data['origin_type']
            || $reservation->origin_id !== $data['origin_id']
            || $reservation->owner_token !== $data['owner_token']
            || $reservation->claim_token !== ($data['claim_token'] ?? null)
            || (int) ($reservation->fence ?? 0) !== (int) ($data['claim_fence'] ?? 0)) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $bound = $this->bind($data, false, false, true);

        if ($reservation->company_id !== $bound->context->companyId
            || $reservation->chat_id !== $bound->context->chatId
            || $reservation->turn_id !== $bound->context->turnId) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        return $bound;
    }

    private function assertClaimPair(?string $claimToken, ?int $fence): void
    {
        if (($claimToken === null) !== ($fence === null) || ($fence !== null && $fence < 1)) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function assertParentProof(AiInvocation $invocation, ?string $claimToken, ?int $fence, ?string $chatId): void
    {
        if ($invocation->origin_type === 'classification') {
            if ($claimToken !== null || $fence !== null || $chatId === null || ! DB::table('workspaces')->where('id', $invocation->workspace_id)->where('project_id', $invocation->project_id)->whereNull('deleted_at')->exists() || ! DB::table('chats')
                ->where('id', $chatId)
                ->where('project_id', $invocation->project_id)
                ->where('workspace_id', $invocation->workspace_id)
                ->whereNull('deleted_at')
                ->exists()) {
                throw new BillingException('billing_source_unbound', 409);
            }

            return;
        }

        if ($invocation->origin_type === 'turn') {
            $matches = $claimToken !== null && $fence !== null && DB::table('execution_turn_journal')
                ->where('turn_id', $invocation->origin_id)
                ->where('project_id', $invocation->project_id)
                ->where('api_key_id', $invocation->api_key_id)
                ->where('workspace_id', $invocation->workspace_id)
                ->where('chat_id', $chatId)
                ->where('claim_token', $claimToken)
                ->where('fence', $fence)
                ->where('status', 'running')
                ->whereRaw('lease_expires_at > '.$this->databaseNowExpression())
                ->exists();

            if (! $matches) {
                throw new BillingException('billing_source_unbound', 409);
            }

            return;
        }

        if ($invocation->origin_type === 'wiki_operation') {
            $matches = $claimToken !== null && $fence !== null && DB::table('wiki_operations')
                ->where('id', $invocation->origin_id)
                ->where('project_id', $invocation->project_id)
                ->where('api_key_id', $invocation->api_key_id)
                ->where('workspace_id', $invocation->workspace_id)
                ->where('claim_token', $claimToken)
                ->where('fence', $fence)
                ->where('status', 'running')
                ->whereRaw('lease_expires_at > '.$this->databaseNowExpression())
                ->exists();

            if (! $matches) {
                throw new BillingException('billing_source_unbound', 409);
            }

            $this->assertLiveWikiFileAttempt($invocation);

            return;
        }

        $this->assertLiveConversionAttempt($invocation, $claimToken, $fence);
    }

    private function assertLiveWikiFileAttempt(AiInvocation $invocation): void
    {
        $attempt = DB::table('wiki_file_attempts')->where('id', $invocation->attempt_id)->first();

        if ($attempt === null) {
            return;
        }

        $matches = DB::table('wiki_operation_files as files')
            ->join('wiki_file_attempts as attempts', 'attempts.id', '=', 'files.active_attempt_id')
            ->join('wiki_operations as operations', 'operations.id', '=', 'files.operation_id')
            ->where('attempts.id', $invocation->attempt_id)
            ->where('attempts.operation_id', $invocation->origin_id)
            ->where('attempts.phase', $invocation->phase)
            ->where('attempts.model', $invocation->requested_model)
            ->where('attempts.status', 'running')
            ->whereColumn('attempts.file_id', 'files.file_id')
            ->whereColumn('attempts.phase', 'files.phase')
            ->whereColumn('attempts.fence', 'files.attempt_fence')
            ->where('attempts.lease_expires_at', '>', DB::raw($this->databaseNowExpression()))
            ->where('operations.project_id', $invocation->project_id)
            ->where('operations.api_key_id', $invocation->api_key_id)
            ->where('operations.workspace_id', $invocation->workspace_id)
            ->where('operations.phase', $invocation->phase)
            ->where('operations.status', 'running')
            ->where('operations.lease_expires_at', '>', DB::raw($this->databaseNowExpression()))
            ->exists();

        if (! $matches) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function assertLiveConversionAttempt(AiInvocation $invocation, ?string $claimToken, ?int $fence): void
    {
        $matches = $claimToken !== null && $fence !== null && DB::table('file_conversion_attempts as attempts')
            ->join('file_conversion_jobs as jobs', 'jobs.id', '=', 'attempts.conversion_job_id')
            ->where('attempts.invocation_id', $invocation->getKey())
            ->where('attempts.id', $invocation->attempt_id)
            ->where('attempts.provider', $invocation->provider)
            ->where('attempts.provider_account', $invocation->provider_account)
            ->where(function ($query) use ($invocation): void {
                $query->where('jobs.file_id', $invocation->origin_id)
                    ->orWhere('jobs.chat_attachment_id', $invocation->origin_id);
            })
            ->where('jobs.status', 'running')
            ->where('jobs.invocation_id', $invocation->getKey())
            ->where('jobs.id', $invocation->logical_request_id)
            ->where('jobs.claim_token', $claimToken)
            ->where('jobs.fence', $fence)
            ->where('jobs.active_attempt_id', $invocation->attempt_id)
            ->where('jobs.lease_expires_at', '>', DB::raw($this->databaseNowExpression()))
            ->whereIn('attempts.status', ['prepared', 'submitting', 'accepted'])
            ->exists();

        if (! $matches) {
            throw new BillingException('billing_source_unbound', 409);
        }
    }

    private function leaseIsLive(AiInvocation $invocation): bool
    {
        return DB::table('ai_invocations')
            ->where('id', $invocation->getKey())
            ->whereRaw('lease_expires_at > '.$this->databaseNowExpression())
            ->exists();
    }

    private function databaseNowExpression(): string
    {
        return DB::getDriverName() === 'pgsql' ? 'clock_timestamp()' : 'CURRENT_TIMESTAMP';
    }
}
