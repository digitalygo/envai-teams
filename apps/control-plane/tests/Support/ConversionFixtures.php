<?php

declare(strict_types=1);

use App\Models\AiUsageScope;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\ManagedFilesystem;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\WikiFixtures;

final class ConversionTestFilesystem extends ManagedFilesystem
{
    public function registerScope(string $workspaceId): array
    {
        return ['workspace_id' => $workspaceId];
    }

    public array $receipts = [];

    public array $writes = [];

    public ?Closure $onMutation = null;

    public ?Closure $onReceipt = null;

    public function receipt(string $workspaceId, string $mutationId): ?array
    {
        if ($this->onReceipt !== null) {
            ($this->onReceipt)();
        }

        return $this->receipts[$workspaceId][$mutationId] ?? null;
    }

    public function leaseFence(string $workspaceId, string $resource): int
    {
        return 0;
    }

    public function mutate(string $workspaceId, array $payload, string $holder, string $operationId, string $priority = 'lifecycle', ?string $leaseRequestId = null, ?int $expectedFence = null): array
    {
        $this->writes[] = $payload;
        $receipt = ['mutation_id' => $payload['mutation_id'], 'status' => 'applied', 'handle' => $payload['handle'] ?? 'opaque-handle', 'path' => $payload['path'] ?? 'inbox/deleted.md', 'kind' => 'raw', 'revision' => isset($payload['expected_revision']) ? $payload['expected_revision'] + 1 : 1, 'checksum' => hash('sha256', $payload['content'] ?? ''), 'deleted' => $payload['operation'] === 'delete'];
        $this->receipts[$workspaceId][$payload['mutation_id']] = $receipt;
        if ($this->onMutation !== null) {
            ($this->onMutation)($payload);
        }

        return $receipt;
    }
}

function conversionSource(string $content = "exact\r\nRAW Ω", string $format = 'txt'): array
{
    $tenant = WikiFixtures::tenant();
    $workspace = $tenant['workspace'];
    $source = WikiSource::query()->create(['workspace_id' => $workspace->id, 'project_id' => $workspace->project_id, 'api_key_id' => $tenant['key']->id, 'created_by_user_id' => null, 'original_name' => 'source.'.$format, 'mime_type' => 'text/plain', 'byte_size' => strlen($content), 'original_sha256' => hash('sha256', $content), 'storage_disk' => 's3', 'storage_key' => 'wiki-originals/'.$workspace->project_id.'/'.$workspace->id.'/'.Str::ulid().'/original', 'canonical_raw_path' => 'raw/pending.md', 'metadata' => ['format' => $format]]);
    $source->update(['canonical_raw_path' => 'raw/'.$source->id.'.md']);
    AiUsageScope::query()->create(['project_id' => $workspace->project_id, 'api_key_id' => $tenant['key']->id, 'actor_user_id' => null, 'workspace_id' => $source->workspace_id, 'origin_type' => 'upload', 'origin_id' => $source->id]);
    Storage::disk('s3')->put($source->storage_key, $content);
    $job = FileConversionJob::query()->create(['file_id' => $source->id, 'converter' => 'native_text', 'converter_version' => '1', 'mutation_id' => 'wmut_'.Str::ulid()]);

    return [$source, $job];
}

function submittedConversionAttempt(WikiSource $source, FileConversionJob $job): FileConversionAttempt
{
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'elevenlabs', ['audio' => ['conversion_mode' => 'audio_only', 'visual_analysis' => false, 'duration_seconds' => '10']]);
    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    $job->refresh()->update(['claim_token' => null, 'lease_expires_at' => null]);

    return $attempt->fresh();
}

function callbackForConversion(WikiSource $source, FileConversionAttempt $attempt, string $requestId = 'provider-request', string $text = 'Spoken words.'): array
{
    $body = json_encode(['type' => 'speech_to_text_transcription', 'data' => ['request_id' => $requestId, 'transcription_id' => 'transcript-distinct', 'webhook_metadata' => ['conversion_attempt_id' => $attempt->id, 'file_id' => $source->id, 'invocation_id' => $attempt->invocation_id, 'nonce' => $attempt->metadata['callback_nonce']], 'transcription' => ['text' => $text, 'audio_duration_secs' => 10.5, 'words' => []]]], JSON_THROW_ON_ERROR);

    return [$body, 't='.time().',v0='.hash_hmac('sha256', time().'.'.$body, 'callback-secret')];
}
