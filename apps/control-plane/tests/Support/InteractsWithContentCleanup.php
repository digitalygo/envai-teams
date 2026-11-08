<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\Completion;
use App\Models\Project;
use App\Models\Team;
use App\Models\Workspace;
use App\Services\Cleanup\ContentCleanupService;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

trait InteractsWithContentCleanup
{
    protected function conversation(Project $project, ?Workspace $workspace = null): array
    {
        $workspace ??= Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);

        return [$workspace, $team, $chat];
    }

    protected function seedChatContent(Project $project, Workspace $workspace, Chat $chat, ApiKey $apiKey, string $sentinel = 'sentinel-content'): void
    {
        DB::table('chat_contexts')->insert([
            'chat_id' => $chat->getKey(),
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'context' => json_encode(['messages' => [['role' => 'user', 'content' => $sentinel]]], JSON_THROW_ON_ERROR),
            'compact_at_seq' => null,
            'updated_at' => now(),
        ]);

        DB::table('chat_events')->insert([
            'id' => 'evt_'.Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'actor_api_key_id' => null,
            'chat_id' => $chat->getKey(),
            'workspace_id' => $workspace->getKey(),
            'seq' => 1,
            'turn_id' => 'cmpl_'.Str::ulid(),
            'type' => 'message.delta',
            'ts' => now(),
            'agent' => json_encode(['id' => 'agt_test', 'role' => 'orchestrator'], JSON_THROW_ON_ERROR),
            'data' => json_encode(['status' => 'ok', 'text' => $sentinel, 'usage' => ['prompt_tokens' => 1]], JSON_THROW_ON_ERROR),
        ]);

        DB::table('chat_message_inputs')->insert([
            'id' => 'cmi_'.Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'actor_user_id' => null,
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'idempotency_key' => 'idem-'.Str::ulid(),
            'payload_hash' => hash('sha256', $sentinel),
            'turn_id' => 'cmpl_'.Str::ulid(),
            'message' => $sentinel,
            'prepared_input' => $sentinel,
            'manifest' => json_encode([], JSON_THROW_ON_ERROR),
            'retention_days' => 14,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        DB::table('execution_turn_journal')->insert([
            'turn_id' => 'cmpl_'.Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'actor_user_id' => null,
            'chat_id' => $chat->getKey(),
            'workspace_id' => $workspace->getKey(),
            'team_id' => $chat->team_id,
            'status' => 'completed',
            'started_at' => now(),
            'finished_at' => now(),
            'terminal_payload' => json_encode(['text' => $sentinel], JSON_THROW_ON_ERROR),
            'created_at' => now(),
            'updated_at' => now(),
        ]);
    }

    protected function seedAttachment(Project $project, Workspace $workspace, Chat $chat, ApiKey $apiKey, string $sentinel = 'attachment-content'): ChatAttachment
    {
        return ChatAttachment::query()->create([
            'id' => 'catt_'.Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'created_by_user_id' => null,
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'idempotency_key' => 'attachment-'.Str::ulid(),
            'payload_hash' => hash('sha256', $sentinel),
            'original_name' => $sentinel.'.txt',
            'mime_type' => 'text/plain',
            'byte_size' => strlen($sentinel),
            'original_sha256' => hash('sha256', $sentinel),
            'storage_disk' => 'local',
            'storage_key' => 'chat-attachments/'.$project->getKey().'/'.$workspace->getKey().'/'.$chat->getKey().'/missing/original',
            'storage_version_id' => null,
            'lifecycle' => 'ready',
            'conversion_status' => 'completed',
            'source_revision' => 1,
            'metadata' => [],
            'expires_at' => now()->addHour(),
            'created_at' => now(),
            'updated_at' => now(),
        ]);
    }

    protected function seedCompletion(Project $project, Workspace $workspace, Chat $chat, ApiKey $apiKey): Completion
    {
        return Completion::factory()->create([
            'project_id' => $project->getKey(),
            'workspace_id' => $workspace->getKey(),
            'chat_id' => $chat->getKey(),
            'team_id' => $chat->team_id,
            'api_key_id' => $apiKey->getKey(),
            'created_by_user_id' => null,
            'started_at' => now()->subDay()->setTime(12, 0),
            'finished_at' => now()->subDay()->setTime(12, 1),
        ]);
    }

    protected function seedInvocation(Project $project, Workspace $workspace, ApiKey $apiKey, string $currency = 'USD', string $amount = '1.250000000000', string $provenance = 'provider_reported', string $day = '-1 day'): array
    {
        $invocationId = 'ainv_'.Str::ulid();
        $observationId = 'ucob_'.Str::ulid();
        $startedAt = CarbonImmutable::parse($day)->setTime(12, 0)->utc();

        DB::table('ai_invocations')->insert([
            'id' => $invocationId,
            'attempt_id' => 'iat_'.$invocationId,
            'logical_request_id' => 'lr_'.$invocationId,
            'project_id' => $project->getKey(),
            'api_key_id' => $apiKey->getKey(),
            'workspace_id' => $workspace->getKey(),
            'origin_type' => 'turn',
            'origin_id' => 'cmpl_fixture',
            'purpose' => 'orchestrator',
            'provider' => 'openrouter',
            'provider_account' => 'fixture',
            'requested_model' => 'model/fixture',
            'status' => 'completed',
            'started_at' => $startedAt,
            'finished_at' => $startedAt->copy()->addSecond(),
            'created_at' => $startedAt,
            'updated_at' => $startedAt,
        ]);

        DB::table('usage_cost_observations')->insert([
            'id' => $observationId,
            'invocation_id' => $invocationId,
            'observation_key' => 'fixture',
            'payload_hash' => hash('sha256', $invocationId),
            'provenance' => $provenance,
            'currency' => $currency,
            'amount' => $amount,
            'tariff_id' => $provenance === 'tariff_calculated' ? 'tariff' : null,
            'tariff_version' => $provenance === 'tariff_calculated' ? '1' : null,
            'units' => json_encode(['tokens' => 10], JSON_THROW_ON_ERROR),
            'formula' => json_encode([], JSON_THROW_ON_ERROR),
            'observed_at' => $startedAt,
            'created_at' => $startedAt,
            'updated_at' => $startedAt,
        ]);

        return [$invocationId, $observationId, $startedAt];
    }

    protected function processCleanup(): void
    {
        app(ContentCleanupService::class)->processDue();
    }
}
