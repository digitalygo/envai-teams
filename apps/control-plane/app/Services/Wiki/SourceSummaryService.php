<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\AiInvocation;
use App\Models\WikiOperation;
use App\Models\WikiOperationFile;
use App\Models\WikiSource;
use Illuminate\Support\Str;

final class SourceSummaryService
{
    private const STATUSES = ['submitting', 'ready', 'failed', 'outcome_unknown'];

    private const CHECKSUM_PATTERN = '/^[a-f0-9]{64}$/D';

    private const APPROVED_MODEL = 'scaledown/summarize';

    private const FALLBACK_MODEL = 'mistralai/mistral-5-flash';

    public function __construct(private WikiState $state) {}

    public function begin(WikiActor $actor, array $arguments): array
    {
        $actor->requireRole('inbox');
        $fileId = (string) ($arguments['file_id'] ?? '');
        $model = $this->configuredModel((string) ($arguments['model'] ?? ''));
        $promptVersion = $this->configuredPromptVersion('');
        $requestedPromptVersion = $this->requestedPromptVersion($arguments['prompt_version'] ?? null);
        $invocable = filter_var($arguments['invocable'] ?? false, FILTER_VALIDATE_BOOLEAN);

        return $actor->transaction(function () use ($actor, $fileId, $model, $promptVersion, $requestedPromptVersion, $invocable): array {
            $this->state->lock($actor->workspaceId);
            $assignment = $actor->assigned($fileId, 'inbox');
            $assignment = WikiOperationFile::query()->whereKey($assignment->id)->lockForUpdate()->firstOrFail();
            $source = WikiSource::query()->where('workspace_id', $actor->workspaceId)->whereKey($fileId)->lockForUpdate()->firstOrFail();
            $this->assertSourceAvailable($source);
            $checkpoint = $this->checkpoint($assignment);
            if ($checkpoint === null) {
                // A fresh operation is not a license to repeat an already
                // submitted source/revision, including uncertain paid outcomes.
                $priors = WikiOperationFile::query()->where('workspace_id', $actor->workspaceId)
                    ->where('file_id', $fileId)->where('phase', 'inbox')
                    ->where('source_revision', $source->source_revision)
                    ->whereKeyNot($assignment->id)->whereNotNull('source_summary')
                    ->orderByDesc('created_at')->orderByDesc('id')->lockForUpdate()->get();
                foreach ($priors as $prior) {
                    $checkpoint = $this->checkpoint($prior);
                    if ($checkpoint === null) {
                        throw new WikiException('summary_checkpoint_invalid');
                    }
                    $this->assertSourceBinding($checkpoint, $source);
                    if ($this->definitivelyFinishedFailure($actor, $prior, $checkpoint)) {
                        continue;
                    }
                    if ($requestedPromptVersion !== null && $requestedPromptVersion !== $promptVersion && $requestedPromptVersion !== $checkpoint['prompt_version']) {
                        throw new WikiException('summary_binding_mismatch');
                    }
                    // Only immutable ready descriptions are copied; an old
                    // submitting nonce cannot authorize completion by a new operation.
                    if ($checkpoint['status'] === 'ready') {
                        $assignment->update(['source_summary' => $checkpoint]);
                    }

                    return $this->response($checkpoint, false);
                }
                if ($requestedPromptVersion !== null && $requestedPromptVersion !== $promptVersion) {
                    throw new WikiException('summary_binding_mismatch');
                }
                if (! $invocable) {
                    throw new WikiException('summary_provider_unavailable');
                }
                $checkpoint = [
                    'status' => 'submitting',
                    'owner_nonce' => 'wsn_'.Str::ulid(),
                    'source_checksum' => $source->ffs_checksum,
                    'source_revision' => $source->source_revision,
                    'model' => $model,
                    'prompt_version' => $promptVersion,
                    'invocation_id' => null,
                    'description' => null,
                    'error_code' => null,
                    'started_at' => now()->toISOString(),
                ];
                $assignment->update(['source_summary' => $checkpoint]);

                return $this->response($checkpoint, true);
            }
            $this->assertSourceBinding($checkpoint, $source);
            if ($requestedPromptVersion !== null && $requestedPromptVersion !== $promptVersion && $requestedPromptVersion !== $checkpoint['prompt_version']) {
                throw new WikiException('summary_binding_mismatch');
            }

            return $this->response($checkpoint, false);
        });
    }

    public function complete(WikiActor $actor, array $arguments): array
    {
        $actor->requireRole('inbox');
        $fileId = (string) ($arguments['file_id'] ?? '');
        $nonce = (string) ($arguments['owner_nonce'] ?? '');
        $checksum = (string) ($arguments['source_checksum'] ?? '');
        $invocationId = trim((string) ($arguments['invocation_id'] ?? ''));
        $description = $this->assertDescription((string) ($arguments['description'] ?? ''));
        $model = $this->requestedModel($arguments['model'] ?? null);
        $promptVersion = $this->requestedPromptVersion($arguments['prompt_version'] ?? null);
        $this->assertNonce($nonce);
        $this->assertChecksum($checksum);
        $this->assertInvocationId($invocationId);

        return $actor->transaction(function () use ($actor, $fileId, $nonce, $checksum, $invocationId, $description, $model, $promptVersion): array {
            $this->state->lock($actor->workspaceId);
            $assignment = $actor->assigned($fileId, 'inbox');
            $assignment = WikiOperationFile::query()->whereKey($assignment->id)->lockForUpdate()->firstOrFail();
            $source = WikiSource::query()->where('workspace_id', $actor->workspaceId)->whereKey($fileId)->lockForUpdate()->firstOrFail();
            $this->assertSourceAvailable($source);
            $checkpoint = $this->checkpoint($assignment);
            if ($checkpoint === null) {
                throw new WikiException('summary_not_started');
            }
            $this->assertSourceBinding($checkpoint, $source);
            $this->assertCheckpointOwner($checkpoint, $nonce, $checksum);
            $this->assertRequestedBinding($checkpoint, $model, $promptVersion);
            if ($checkpoint['status'] === 'ready') {
                if ($checkpoint['description'] !== $description || $checkpoint['invocation_id'] !== $invocationId) {
                    throw new WikiException('summary_ready_conflict');
                }

                return $this->response($checkpoint, false);
            }
            if ($checkpoint['status'] !== 'submitting') {
                throw new WikiException('summary_state_conflict');
            }
            $checkpoint = [
                ...$checkpoint,
                'status' => 'ready',
                'invocation_id' => $invocationId,
                'description' => $description,
                'description_sha256' => hash('sha256', $description),
                'error_code' => null,
                'ready_at' => now()->toISOString(),
            ];
            $assignment->update(['source_summary' => $checkpoint]);

            return $this->response($checkpoint, false);
        });
    }

    public function fail(WikiActor $actor, array $arguments): array
    {
        $actor->requireRole('inbox');
        $fileId = (string) ($arguments['file_id'] ?? '');
        $nonce = (string) ($arguments['owner_nonce'] ?? '');
        $checksum = (string) ($arguments['source_checksum'] ?? '');
        $status = (string) ($arguments['status'] ?? '');
        $invocationId = trim((string) ($arguments['invocation_id'] ?? ''));
        $errorCode = trim((string) ($arguments['error_code'] ?? 'summary_failed'));
        $model = $this->requestedModel($arguments['model'] ?? null);
        $promptVersion = $this->requestedPromptVersion($arguments['prompt_version'] ?? null);
        $this->assertNonce($nonce);
        $this->assertChecksum($checksum);
        if (! in_array($status, ['failed', 'outcome_unknown'], true)) {
            throw new WikiException('summary_state_conflict', 422);
        }
        if ($invocationId !== '') {
            $this->assertInvocationId($invocationId);
        }
        if ($errorCode === '' || Str::length($errorCode) > 120) {
            throw new WikiException('summary_error_invalid', 422);
        }

        return $actor->transaction(function () use ($actor, $fileId, $nonce, $checksum, $status, $invocationId, $errorCode, $model, $promptVersion): array {
            $this->state->lock($actor->workspaceId);
            $assignment = $actor->assigned($fileId, 'inbox');
            $assignment = WikiOperationFile::query()->whereKey($assignment->id)->lockForUpdate()->firstOrFail();
            $source = WikiSource::query()->where('workspace_id', $actor->workspaceId)->whereKey($fileId)->lockForUpdate()->firstOrFail();
            $this->assertSourceAvailable($source);
            $checkpoint = $this->checkpoint($assignment);
            if ($checkpoint === null) {
                throw new WikiException('summary_not_started');
            }
            $this->assertSourceBinding($checkpoint, $source);
            $this->assertCheckpointOwner($checkpoint, $nonce, $checksum);
            $this->assertRequestedBinding($checkpoint, $model, $promptVersion);
            if ($checkpoint['status'] === 'ready') {
                return $this->response($checkpoint, false);
            }
            if (in_array($checkpoint['status'], ['failed', 'outcome_unknown'], true)) {
                $storedInvocation = $checkpoint['invocation_id'];
                $requestedInvocation = $invocationId === '' ? null : $invocationId;
                if ($checkpoint['status'] !== $status || $checkpoint['error_code'] !== $errorCode || $storedInvocation !== $requestedInvocation) {
                    throw new WikiException('summary_state_conflict');
                }

                return $this->response($checkpoint, false);
            }
            if ($checkpoint['status'] !== 'submitting') {
                throw new WikiException('summary_state_conflict');
            }
            $checkpoint = [
                ...$checkpoint,
                'status' => $status,
                'invocation_id' => $invocationId === '' ? null : $invocationId,
                'error_code' => $errorCode,
                'failed_at' => now()->toISOString(),
            ];
            $assignment->update(['source_summary' => $checkpoint]);

            return $this->response($checkpoint, false);
        });
    }

    public function authoritativeDescription(WikiActor $actor, string $fileId, ?string $provided): string
    {
        $actor->requireRole('inbox');
        $assignment = $actor->assigned($fileId, 'inbox');
        $source = WikiSource::query()->where('workspace_id', $actor->workspaceId)->whereKey($fileId)->lockForUpdate()->firstOrFail();
        $this->assertSourceAvailable($source);
        $checkpoint = $this->checkpoint($assignment);
        if ($checkpoint === null) {
            throw new WikiException('summary_not_started');
        }
        $this->assertSourceBinding($checkpoint, $source);
        if ($checkpoint['status'] !== 'ready') {
            throw new WikiException('summary_not_ready');
        }
        $description = $this->assertDescription($checkpoint['description']);
        if ($provided !== null && $this->assertDescription($provided) !== $description) {
            throw new WikiException('summary_description_mismatch', 422);
        }

        return $description;
    }

    public function clearForSource(string $workspaceId, string $fileId): void
    {
        WikiOperationFile::query()->where('workspace_id', $workspaceId)->where('file_id', $fileId)->whereNotNull('source_summary')->update(['source_summary' => null]);
    }

    private function checkpoint(WikiOperationFile $assignment): ?array
    {
        $raw = $assignment->source_summary;
        if ($raw === null) {
            return null;
        }
        if (! is_array($raw)) {
            throw new WikiException('summary_checkpoint_invalid');
        }
        $status = $raw['status'] ?? null;
        $nonce = $raw['owner_nonce'] ?? null;
        $checksum = $raw['source_checksum'] ?? null;
        $revision = $raw['source_revision'] ?? null;
        $model = $raw['model'] ?? null;
        $promptVersion = $raw['prompt_version'] ?? null;
        $invocationId = $raw['invocation_id'] ?? null;
        $description = $raw['description'] ?? null;
        $descriptionHash = $raw['description_sha256'] ?? null;
        $errorCode = $raw['error_code'] ?? null;
        if (! is_string($status) || ! in_array($status, self::STATUSES, true) || ! is_string($nonce) || $nonce === '' || Str::length($nonce) > 64 || ! is_string($checksum) || preg_match(self::CHECKSUM_PATTERN, $checksum) !== 1 || ! is_int($revision) || $revision < 1 || ! in_array($model, [self::APPROVED_MODEL, self::FALLBACK_MODEL], true) || ! is_string($promptVersion) || $promptVersion === '' || Str::length($promptVersion) > 64 || ! $this->isSupportedPromptVersion($promptVersion)) {
            throw new WikiException('summary_checkpoint_invalid');
        }
        if ($invocationId !== null && (! is_string($invocationId) || $invocationId === '' || Str::length($invocationId) > 64)) {
            throw new WikiException('summary_checkpoint_invalid');
        }
        if ($errorCode !== null && (! is_string($errorCode) || $errorCode === '' || Str::length($errorCode) > 120)) {
            throw new WikiException('summary_checkpoint_invalid');
        }
        if ($status === 'ready') {
            if (! is_string($description) || str_contains($description, "\0") || preg_match('//u', $description) !== 1) {
                throw new WikiException('summary_checkpoint_invalid');
            }
            if (trim($description) === '' || ! is_string($descriptionHash) || preg_match(self::CHECKSUM_PATTERN, $descriptionHash) !== 1 || ! hash_equals($descriptionHash, hash('sha256', $description)) || $invocationId === null || $errorCode !== null) {
                throw new WikiException('summary_checkpoint_invalid');
            }
        } elseif ($description !== null) {
            throw new WikiException('summary_checkpoint_invalid');
        }
        if (in_array($status, ['failed', 'outcome_unknown'], true) && $errorCode === null) {
            throw new WikiException('summary_checkpoint_invalid');
        }

        return [...$raw, 'source_revision' => $revision, 'invocation_id' => $invocationId, 'description' => $description, 'error_code' => $errorCode];
    }

    private function definitivelyFinishedFailure(WikiActor $actor, WikiOperationFile $prior, array $checkpoint): bool
    {
        if ($checkpoint['status'] !== 'failed') {
            return false;
        }
        if ($checkpoint['invocation_id'] === null) {
            // These are static local validation failures before any call.
            return in_array($checkpoint['error_code'], ['summary_input_empty', 'summary_input_too_large', 'summary_source_changed', 'summary_configuration_invalid', 'summary_model_unavailable', 'summary_prompt_unavailable', 'summary_source_unavailable'], true);
        }
        // A generic failed checkpoint is insufficient: only exact, terminal
        // ledger evidence tied to the same operation/file/model admits a new intent.
        $operation = WikiOperation::query()->whereKey($prior->operation_id)
            ->where('workspace_id', $actor->workspaceId)->where('project_id', $actor->projectId)->first();
        if ($operation === null) {
            return false;
        }
        $invocation = AiInvocation::query()->whereKey($checkpoint['invocation_id'])
            ->where('workspace_id', $actor->workspaceId)->where('project_id', $actor->projectId)
            ->where('api_key_id', $operation->api_key_id)->where('origin_type', 'wiki_operation')
            ->where('origin_id', $prior->operation_id)->where('phase', 'inbox')->where('purpose', 'wiki_summary')
            ->where('provider', 'openrouter')->where('requested_model', $checkpoint['model'])
            ->where('metadata->file_id', $prior->file_id)->whereNotNull('finished_at')->first(['status', 'error_code']);
        if ($invocation === null) {
            return false;
        }

        return ($invocation->status === 'completed' && $invocation->error_code === null)
            || ($invocation->status === 'failed' && $invocation->error_code === 'http_429' && $checkpoint['error_code'] === 'summary_provider_failed');
    }

    private function response(array $checkpoint, bool $invoke): array
    {
        return [
            'status' => $checkpoint['status'],
            'invoke' => $invoke,
            'owner_nonce' => $checkpoint['owner_nonce'],
            'source_checksum' => $checkpoint['source_checksum'],
            'source_revision' => $checkpoint['source_revision'],
            'model' => $checkpoint['model'],
            'prompt_version' => $checkpoint['prompt_version'],
            'invocation_id' => $checkpoint['invocation_id'],
            'description' => $checkpoint['description'],
            'error_code' => $checkpoint['error_code'],
        ];
    }

    private function assertSourceAvailable(WikiSource $source): void
    {
        if ($source->withdrawn_at !== null || ! in_array($source->lifecycle, ['inbox', 'raw'], true)) {
            throw new WikiException('source_withdrawn');
        }
        if ($source->ffs_handle === null || ! is_string($source->ffs_checksum) || preg_match(self::CHECKSUM_PATTERN, $source->ffs_checksum) !== 1) {
            throw new WikiException('source_unavailable', 404);
        }
    }

    private function assertSourceBinding(array $checkpoint, WikiSource $source): void
    {
        if ($checkpoint['source_checksum'] !== $source->ffs_checksum || $checkpoint['source_revision'] !== $source->source_revision) {
            throw new WikiException('summary_source_changed');
        }
    }

    private function assertCheckpointOwner(array $checkpoint, string $nonce, string $checksum): void
    {
        if (! hash_equals($checkpoint['owner_nonce'], $nonce)) {
            throw new WikiException('summary_owner_mismatch', 403);
        }
        if (! hash_equals($checkpoint['source_checksum'], $checksum)) {
            throw new WikiException('summary_source_changed');
        }
    }

    private function assertRequestedBinding(array $checkpoint, ?string $model, ?string $promptVersion): void
    {
        if (($model !== null && $checkpoint['model'] !== $model) || ($promptVersion !== null && $checkpoint['prompt_version'] !== $promptVersion)) {
            throw new WikiException('summary_binding_mismatch');
        }
    }

    private function requestedModel(mixed $model): ?string
    {
        if ($model === null) {
            return null;
        }
        if (! is_string($model)) {
            throw new WikiException('summary_binding_mismatch');
        }
        $requested = trim($model);
        if ($requested === '') {
            return null;
        }
        if (! in_array($requested, [self::APPROVED_MODEL, self::FALLBACK_MODEL], true)) {
            throw new WikiException('summary_binding_mismatch');
        }

        return $requested;
    }

    private function requestedPromptVersion(mixed $promptVersion): ?string
    {
        if ($promptVersion === null) {
            return null;
        }
        if (! is_string($promptVersion)) {
            throw new WikiException('summary_binding_mismatch');
        }
        $requested = trim($promptVersion);
        if ($requested === '') {
            return null;
        }
        if (Str::length($requested) > 64) {
            throw new WikiException('summary_binding_mismatch');
        }

        return $requested;
    }

    private function isSupportedPromptVersion(string $promptVersion): bool
    {
        return in_array($promptVersion, ['wiki-summary-v1', 'wiki-summary-v2'], true) || $promptVersion === $this->configuredPromptVersion('');
    }

    private function assertNonce(string $nonce): void
    {
        if ($nonce === '' || Str::length($nonce) > 64) {
            throw new WikiException('summary_owner_mismatch', 403);
        }
    }

    private function assertChecksum(string $checksum): void
    {
        if (preg_match(self::CHECKSUM_PATTERN, $checksum) !== 1) {
            throw new WikiException('summary_source_changed');
        }
    }

    private function assertInvocationId(string $invocationId): void
    {
        if ($invocationId === '' || Str::length($invocationId) > 64) {
            throw new WikiException('summary_invocation_invalid', 422);
        }
    }

    private function assertDescription(mixed $description): string
    {
        if (! is_string($description) || str_contains($description, "\0") || preg_match('//u', $description) !== 1) {
            throw new WikiException('summary_description_invalid', 422);
        }
        if (trim($description) === '') {
            throw new WikiException('summary_description_invalid', 422);
        }

        return $description;
    }

    private function configuredModel(string $requested): string
    {
        $configured = trim((string) config('wiki.summary_model', self::APPROVED_MODEL));
        $requested = trim($requested);
        if ($configured !== self::APPROVED_MODEL) {
            throw new WikiException('summary_configuration_invalid', 500);
        }
        if ($requested !== '' && ! in_array($requested, [$configured, self::FALLBACK_MODEL], true)) {
            throw new WikiException('summary_binding_mismatch');
        }

        return $requested === '' ? $configured : $requested;
    }

    private function configuredPromptVersion(string $requested): string
    {
        $configured = trim((string) config('wiki.summary_prompt_version', 'wiki-summary-v2'));
        $requested = trim($requested);
        if ($configured === '' || Str::length($configured) > 64) {
            throw new WikiException('summary_configuration_invalid', 500);
        }
        if ($requested !== '' && $requested !== $configured) {
            throw new WikiException('summary_binding_mismatch');
        }

        return $configured;
    }
}
