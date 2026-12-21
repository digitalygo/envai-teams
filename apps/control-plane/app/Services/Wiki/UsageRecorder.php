<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\UsageCostObservation;
use App\Models\WikiOperation;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Billing\Integration\BillingIntegrationService;
use App\Services\Reporting\InvocationSubmission;
use App\Services\Tenancy\ProjectAccess;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class UsageRecorder
{
    public function openScope(array $attributes): AiUsageScope
    {
        $this->assertScopeAttributes($attributes);

        return DB::transaction(function () use ($attributes): AiUsageScope {
            $scope = AiUsageScope::query()->firstOrCreate(
                ['origin_type' => $attributes['origin_type'], 'origin_id' => $attributes['origin_id']],
                [
                    'project_id' => $attributes['project_id'],
                    'api_key_id' => $attributes['api_key_id'],
                    'actor_user_id' => $attributes['actor_user_id'] ?? null,
                    'workspace_id' => $attributes['workspace_id'],
                    'chat_id' => $attributes['chat_id'] ?? null,
                ],
            );
            $scope = AiUsageScope::query()->lockForUpdate()->findOrFail($scope->id);
            $this->assertScopeMatches($scope, $attributes);

            return $scope;
        });
    }

    public function prepare(array $attributes): AiInvocation
    {
        foreach (['project_id', 'api_key_id', 'workspace_id', 'origin_type', 'origin_id', 'purpose', 'provider', 'provider_account', 'requested_model', 'logical_request_id'] as $field) {
            if (! isset($attributes[$field]) || ! is_string($attributes[$field]) || $attributes[$field] === '') {
                throw new WikiException('invalid_invocation', 422);
            }
        }
        if (! in_array($attributes['origin_type'], ['upload', 'wiki_operation', 'turn'], true)) {
            throw new WikiException('invalid_invocation_origin', 422);
        }
        $this->assertActiveOrigin($attributes);

        return DB::transaction(function () use ($attributes): AiInvocation {
            $scope = $this->openScope($attributes);
            $scope = AiUsageScope::query()->lockForUpdate()->findOrFail($scope->id);
            $values = array_intersect_key($attributes, array_flip(['attempt_id', 'logical_request_id', 'previous_invocation_id', 'project_id', 'api_key_id', 'actor_user_id', 'workspace_id', 'origin_type', 'origin_id', 'phase', 'purpose', 'provider', 'provider_account', 'requested_model', 'owner_token', 'lease_expires_at']));
            $values['attempt_id'] ??= 'iat_'.Str::ulid();
            $existing = AiInvocation::query()->where('attempt_id', $values['attempt_id'])->first();
            if ($existing !== null) {
                foreach ($values as $field => $value) {
                    if ($existing->{$field} !== $value) {
                        throw new WikiException('idempotency_conflict');
                    }
                }

                return $existing;
            }

            if ($scope->status === 'closed' || $scope->close_requested_at !== null) {
                throw new WikiException('usage_scope_closed');
            }
            $scope->update(['revision' => $scope->revision + 1]);

            return AiInvocation::query()->create($values + ['status' => 'prepared', 'started_at' => now()]);
        });
    }

    public function mark(string $invocationId, string $status, array $metadata = []): AiInvocation
    {
        if (! in_array($status, ['prepared', 'submitting', 'running', 'completed', 'failed', 'cancelled', 'outcome_unknown'], true)) {
            throw new WikiException('invalid_invocation_status', 422);
        }
        $values = array_intersect_key($metadata, array_flip(['resolved_model', 'provider_request_id', 'usage', 'error_code']));
        $this->assertMetadata($values['usage'] ?? []);

        return DB::transaction(function () use ($invocationId, $status, $values): AiInvocation {
            $invocation = $this->lockInvocation($invocationId);
            if (($values['error_code'] ?? null) === 'provider_not_submitted' && ($status !== 'cancelled' || $invocation->status !== 'prepared' && ! ($invocation->status === 'cancelled' && $invocation->error_code === 'provider_not_submitted'))) {
                throw new WikiException('invalid_no_call_proof');
            }
            if (in_array($invocation->status, ['completed', 'failed', 'cancelled'], true) && in_array($status, ['prepared', 'submitting', 'running'], true)) {
                throw new WikiException('invocation_already_terminal');
            }
            $invocation->fill($values + ['status' => $status, 'revision' => $invocation->revision + 1]);
            if (in_array($status, ['completed', 'failed', 'cancelled'], true)) {
                $invocation->finished_at ??= now();
            }
            $invocation->save();
            $this->bump($invocation);
            $this->completeRequestedClose($invocation->origin_type, $invocation->origin_id);

            return $invocation;
        });
    }

    public function observe(string $invocationId, string $observationKey, array $evidence): UsageCostObservation
    {
        $provenance = $evidence['provenance'] ?? 'unknown';
        if (! in_array($provenance, ['provider_reported', 'tariff_calculated', 'unknown'], true)) {
            throw new WikiException('invalid_cost_provenance', 422);
        }
        $amount = $evidence['amount'] ?? null;
        $currency = $evidence['currency'] ?? null;
        if ($amount !== null && (! is_string($amount) || ! is_string($currency) || ! preg_match('/^[A-Z]{3}$/D', $currency))) {
            throw new WikiException('invalid_cost_evidence', 422);
        }
        if ($provenance === 'unknown' && $amount !== null || $provenance !== 'unknown' && $amount === null) {
            throw new WikiException('invalid_cost_evidence', 422);
        }
        if ($provenance === 'tariff_calculated' && (empty($evidence['tariff_id']) || empty($evidence['tariff_version']) || empty($evidence['units']) || empty($evidence['formula']))) {
            throw new WikiException('missing_tariff_evidence', 422);
        }
        $values = array_intersect_key($evidence, array_flip(['tariff_id', 'tariff_version', 'units', 'formula', 'reason']));
        $values += ['provenance' => $provenance, 'amount' => $amount === null ? null : DecimalAmount::normalize($amount), 'currency' => $currency];
        $this->assertMetadata($values['units'] ?? []);
        $this->assertMetadata($values['formula'] ?? []);
        $hash = hash('sha256', json_encode($values, JSON_THROW_ON_ERROR));

        $observation = DB::transaction(function () use ($invocationId, $observationKey, $values, $hash): UsageCostObservation {
            $invocation = $this->lockInvocation($invocationId);
            $existing = UsageCostObservation::query()->where('invocation_id', $invocationId)->where('observation_key', $observationKey)->first();
            if ($existing !== null) {
                if (! hash_equals($existing->payload_hash, $hash)) {
                    throw new WikiException('idempotency_conflict');
                }

                return $existing;
            }
            $observation = UsageCostObservation::query()->create($values + ['invocation_id' => $invocationId, 'observation_key' => $observationKey, 'payload_hash' => $hash, 'observed_at' => now()]);
            $invocation->increment('revision');
            $this->bump($invocation);

            return $observation;
        });

        app(BillingIntegrationService::class)->settleAiInvocation($invocationId);

        return $observation;
    }

    public function closeScope(string $originType, string $originId): void
    {
        DB::transaction(function () use ($originType, $originId): void {
            $scope = AiUsageScope::query()->where('origin_type', $originType)->where('origin_id', $originId)->lockForUpdate()->firstOrFail();
            if ($scope->close_requested_at === null) {
                $scope->update(['close_requested_at' => now(), 'revision' => $scope->revision + 1]);
            }
            $this->completeRequestedClose($originType, $originId);
        });
    }

    private function completeRequestedClose(string $originType, string $originId): void
    {
        $active = AiInvocation::query()->where('origin_type', $originType)->where('origin_id', $originId)->whereIn('status', ['prepared', 'submitting', 'running'])->exists();
        if (! $active) {
            AiUsageScope::query()->where('origin_type', $originType)->where('origin_id', $originId)->whereNotNull('close_requested_at')->where('status', 'open')->update(['status' => 'closed', 'revision' => DB::raw('revision + 1'), 'updated_at' => now()]);
        }
    }

    public function project(string $originType, string $originId): array
    {
        return DB::transaction(fn (): array => $this->lockedProjection($originType, $originId));
    }

    public function projectUploads(array $ids): array
    {
        $results = array_map(fn (string $id): array => $this->project('upload', $id), array_values(array_unique($ids)));
        $totals = [];
        $complete = true;
        $closed = true;
        $count = 0;
        $pending = 0;
        $revision = 0;
        $basis = [];
        foreach ($results as $result) {
            $complete = $complete && $result['status'] === 'complete';
            $closed = $closed && $result['scope_status'] === 'closed';
            $count += $result['invocation_count'];
            $pending += $result['pending_invocation_count'];
            $revision += $result['revision'];
            $basis[$result['basis']] = true;
            foreach ($result['priced_subtotals'] as $money) {
                $totals[$money['currency']] = DecimalAmount::add($totals[$money['currency']] ?? '0', $money['amount']);
            }
        }
        ksort($totals);
        $money = [];
        foreach ($totals as $currency => $amount) {
            $money[] = compact('currency', 'amount');
        }
        unset($basis['none']);

        return ['status' => $complete ? 'complete' : 'pending', 'basis' => count($basis) > 1 ? 'mixed' : (array_key_first($basis) ?? 'none'), 'scope_status' => $closed ? 'closed' : 'open', 'revision' => $revision, 'as_of' => now()->toISOString(), 'invocation_count' => $count, 'pending_invocation_count' => $pending, 'totals' => $complete ? $money : null, 'priced_subtotals' => $money];
    }

    private function lockedProjection(string $originType, string $originId): array
    {
        $scope = AiUsageScope::query()->where('origin_type', $originType)->where('origin_id', $originId)->lockForUpdate()->first();
        $invocations = AiInvocation::query()->where('origin_type', $originType)->where('origin_id', $originId)->get();
        $observations = UsageCostObservation::query()->whereIn('invocation_id', $invocations->modelKeys())->orderByDesc('observed_at')->orderByDesc('id')->get()->groupBy('invocation_id');
        $pending = 0;
        $invocationCount = $invocations->count();
        $totals = [];
        $basis = [];
        foreach ($invocations as $invocation) {
            $rows = $observations->get($invocation->id, collect());
            if ($invocation->status === 'cancelled' && $invocation->error_code === 'provider_not_submitted' && $rows->isEmpty()) {
                $invocationCount--;

                continue;
            }
            $cost = $rows->firstWhere('provenance', 'provider_reported') ?? $rows->firstWhere('provenance', 'tariff_calculated');
            if (InvocationSubmission::isBillingDenial($invocation, $cost)) {
                $invocationCount--;

                continue;
            }
            if ($cost === null || $cost->amount === null) {
                $pending++;

                continue;
            }
            $totals[$cost->currency] = DecimalAmount::add($totals[$cost->currency] ?? '0', $cost->amount);
            $basis[$cost->provenance] = true;
        }
        ksort($totals);
        $subtotals = [];
        foreach ($totals as $currency => $amount) {
            $subtotals[] = compact('currency', 'amount');
        }
        $closed = $scope !== null && $scope->status === 'closed';
        $complete = $closed && $pending === 0;

        return ['status' => $complete ? 'complete' : 'pending', 'basis' => count($basis) > 1 ? 'mixed' : (isset($basis['provider_reported']) ? 'reported' : (isset($basis['tariff_calculated']) ? 'calculated' : 'none')), 'scope_status' => $closed ? 'closed' : 'open', 'revision' => $scope?->revision ?? 0, 'as_of' => $scope?->updated_at?->toISOString(), 'invocation_count' => $invocationCount, 'pending_invocation_count' => $pending, 'totals' => $complete ? $subtotals : null, 'priced_subtotals' => $subtotals];
    }

    private function assertScopeAttributes(array $attributes): void
    {
        foreach (['project_id', 'api_key_id', 'workspace_id', 'origin_type', 'origin_id'] as $field) {
            if (! isset($attributes[$field]) || ! is_string($attributes[$field]) || $attributes[$field] === '') {
                throw new WikiException('invalid_usage_scope', 422);
            }
        }
        if (! in_array($attributes['origin_type'], ['upload', 'wiki_operation', 'turn'], true)) {
            throw new WikiException('invalid_invocation_origin', 422);
        }
        foreach (['actor_user_id', 'chat_id'] as $field) {
            if (isset($attributes[$field]) && (! is_string($attributes[$field]) || $attributes[$field] === '')) {
                throw new WikiException('invalid_usage_scope', 422);
            }
        }
    }

    private function assertScopeMatches(AiUsageScope $scope, array $attributes): void
    {
        if ($scope->project_id !== $attributes['project_id']
            || $scope->api_key_id !== $attributes['api_key_id']
            || $scope->workspace_id !== $attributes['workspace_id']
            || $scope->chat_id !== ($attributes['chat_id'] ?? null)) {
            throw new WikiException('forbidden_scope', 403);
        }
    }

    private function assertActiveOrigin(array $attributes): void
    {
        $projectId = $attributes['project_id'];
        $workspaceId = $attributes['workspace_id'];
        $chatId = $attributes['chat_id'] ?? null;
        $workspace = Workspace::query()
            ->whereKey($workspaceId)
            ->where('project_id', $projectId)
            ->whereHas('project', fn ($query) => $query->whereNull('deleted_at')->whereHas('company', fn ($company) => $company->whereNull('deleted_at')))
            ->exists();
        if (! $workspace) {
            throw new WikiException('forbidden_scope', 403);
        }
        try {
            app(ProjectAccess::class)->activeKey($projectId, $attributes['api_key_id']);
        } catch (\Throwable) {
            throw new WikiException('forbidden_scope', 403);
        }
        if ($chatId !== null && ! Chat::query()->whereKey($chatId)->where('project_id', $projectId)->where('workspace_id', $workspaceId)->exists()) {
            throw new WikiException('forbidden_scope', 403);
        }
        $originType = $attributes['origin_type'];
        $originId = $attributes['origin_id'];
        if ($originType === 'upload') {
            if (str_starts_with($originId, 'wsrc_')) {
                $source = WikiSource::query()->whereKey($originId)->where('project_id', $projectId)->where('workspace_id', $workspaceId)->first();
                if ($source === null || $source->withdrawn_at !== null || in_array($source->lifecycle, ['outbox', 'deleting', 'deleted'], true)) {
                    throw new WikiException('forbidden_scope', 403);
                }
            } elseif (str_starts_with($originId, 'catt_')) {
                $attachment = ChatAttachment::query()->whereKey($originId)->where('project_id', $projectId)->where('workspace_id', $workspaceId)->first();
                if ($attachment === null || $attachment->withdrawn_at !== null || ($chatId !== null && $attachment->chat_id !== $chatId) || in_array($attachment->lifecycle, ['deleting', 'deleted'], true) || $attachment->expires_at->isPast()) {
                    throw new WikiException('forbidden_scope', 403);
                }
            }

            return;
        }
        if ($originType === 'wiki_operation') {
            if (! WikiOperation::query()->whereKey($originId)->where('project_id', $projectId)->where('api_key_id', $attributes['api_key_id'])->where('workspace_id', $workspaceId)->whereIn('status', ['queued', 'running'])->exists()) {
                throw new WikiException('forbidden_scope', 403);
            }

            return;
        }
        if (! AiUsageScope::query()->where('origin_type', 'turn')->where('origin_id', $originId)->where('project_id', $projectId)->where('api_key_id', $attributes['api_key_id'])->where('workspace_id', $workspaceId)->where('status', 'open')->whereNull('close_requested_at')->exists()) {
            throw new WikiException('forbidden_scope', 403);
        }
    }

    private function lockInvocation(string $invocationId): AiInvocation
    {
        $identity = AiInvocation::query()->findOrFail($invocationId);
        AiUsageScope::query()->where('origin_type', $identity->origin_type)->where('origin_id', $identity->origin_id)->lockForUpdate()->firstOrFail();

        return AiInvocation::query()->lockForUpdate()->findOrFail($invocationId);
    }

    private function bump(AiInvocation $invocation): void
    {
        AiUsageScope::query()->where('origin_type', $invocation->origin_type)->where('origin_id', $invocation->origin_id)->increment('revision');
    }

    private function assertMetadata(array $value): void
    {
        foreach ($value as $key => $item) {
            if (is_string($key) && preg_match('/prompt|content|transcript|markdown|message|output_text/i', $key)) {
                throw new WikiException('content_in_usage_metadata', 422);
            }
            if (is_array($item)) {
                $this->assertMetadata($item);
            }
        }
    }
}
