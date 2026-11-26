<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiOperationFile;
use App\Models\WikiSource;
use Illuminate\Support\Str;

final class SourceSummaryService
{
    private const STATUSES = ['submitting', 'ready', 'failed', 'outcome_unknown'];

    private const CHECKSUM_PATTERN = '/^[a-f0-9]{64}$/D';

    private const APPROVED_MODEL = 'scaledown/summarize';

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
            if ($checkpoint['model'] !== $model || ($requestedPromptVersion !== null && $requestedPromptVersion !== $promptVersion && $requestedPromptVersion !== $checkpoint['prompt_version'])) {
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
        if (! is_string($status) || ! in_array($status, self::STATUSES, true) || ! is_string($nonce) || $nonce === '' || Str::length($nonce) > 64 || ! is_string($checksum) || preg_match(self::CHECKSUM_PATTERN, $checksum) !== 1 || ! is_int($revision) || $revision < 1 || $model !== self::APPROVED_MODEL || ! is_string($promptVersion) || $promptVersion === '' || Str::length($promptVersion) > 64 || ! $this->isSupportedPromptVersion($promptVersion)) {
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
        if ($requested !== self::APPROVED_MODEL) {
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
        if ($requested !== '' && $requested !== $configured) {
            throw new WikiException('summary_binding_mismatch');
        }

        return $configured;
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
