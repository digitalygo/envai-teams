<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Enums\CompanyRole;
use App\Models\AiUsageScope;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\User;
use App\Models\WikiOperation;
use App\Models\WikiOperationFile;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Auth\ApiKeyService;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\OperationService;
use App\Services\Wiki\WikiActor;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class WikiFixtures
{
    public static function tenant(?User $actor = null, string $name = 'Wiki'): array
    {
        $company = Company::factory()->create(['created_by_user_id' => null]);
        $project = Project::factory()->create(['company_id' => $company->getKey(), 'name' => $name]);
        if ($actor !== null) {
            CompanyMembership::factory()->create([
                'company_id' => $company->getKey(),
                'user_id' => $actor->getKey(),
                'role' => CompanyRole::Admin,
            ]);
        }
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => null,
        ]);
        [$key, $token] = app(ApiKeyService::class)->createForProject($project, $actor, 'Wiki fixture', null, 'never');

        return compact('company', 'project', 'key', 'token', 'workspace', 'actor');
    }

    public static function humanTenant(?User $actor = null): array
    {
        $actor ??= User::factory()->create();
        $tenant = self::tenant($actor);

        return [$actor, $tenant['workspace'], $tenant['token']];
    }

    public static function key(Workspace $workspace): array
    {
        $existing = ApiKey::query()->where('project_id', $workspace->project_id)->whereNull('revoked_at')->orderBy('id')->first();
        if ($existing !== null) {
            return [$existing, ''];
        }

        return app(ApiKeyService::class)->createForProject(Project::query()->findOrFail($workspace->project_id), null, 'Wiki fixture', null, 'never');
    }

    public static function secondKey(Workspace $workspace): array
    {
        return app(ApiKeyService::class)->createForProject(Project::query()->findOrFail($workspace->project_id), null, 'Wiki second key', null, 'never');
    }

    public static function context(Workspace $workspace, ?string $apiKeyId = null): ProjectContext
    {
        $apiKeyId ??= self::key($workspace)[0]->getKey();

        return ProjectContext::forJob($workspace->project_id, $apiKeyId, null);
    }

    public static function bindContext(Workspace $workspace, string $apiKeyId): ProjectContext
    {
        $context = ProjectContext::forJob($workspace->project_id, $apiKeyId, null);
        app()->instance(ProjectContext::class, $context);

        return $context;
    }

    public static function source(Workspace $workspace, array $overrides = []): WikiSource
    {
        [$key] = self::key($workspace);
        $id = 'wsrc_'.Str::ulid();
        $source = WikiSource::query()->create(array_merge([
            'id' => $id,
            'workspace_id' => $workspace->id,
            'project_id' => $workspace->project_id,
            'api_key_id' => $key->id,
            'created_by_user_id' => null,
            'original_name' => 'source.md',
            'mime_type' => 'text/plain',
            'byte_size' => 4,
            'original_sha256' => hash('sha256', 'text'),
            'storage_disk' => 'wiki-test',
            'storage_key' => 'wiki-originals/'.$workspace->project_id.'/'.$workspace->id.'/'.$id.'/original',
            'canonical_raw_path' => 'raw/'.$id.'.md',
            'lifecycle' => 'inbox',
            'conversion_status' => 'completed',
            'indexing_status' => 'pending',
            'ffs_handle' => 'doc-'.$id,
            'ffs_revision' => 1,
            'ffs_checksum' => hash('sha256', 'text'),
        ], $overrides));
        AiUsageScope::query()->create(['project_id' => $workspace->project_id, 'api_key_id' => $key->id, 'actor_user_id' => null, 'workspace_id' => $workspace->id, 'origin_type' => 'upload', 'origin_id' => $source->id, 'status' => 'closed']);

        return $source;
    }

    public static function operation(Workspace $workspace, string $kind = 'inbox'): WikiOperation
    {
        $operation = app(OperationService::class)->accept($workspace, $kind, 'https://hooks.example/wiki', (string) Str::uuid(), self::context($workspace));
        $operation->update(['status' => 'running', 'claim_token' => (string) Str::uuid(), 'fence' => 1, 'phase' => $kind === 'sync' ? 'inbox' : $kind, 'lease_expires_at' => now()->addMinutes(2), 'phase_results' => [$kind === 'sync' ? 'inbox' : $kind => ['snapshot_at' => now()->toISOString(), 'status' => 'running']]]);

        return $operation;
    }

    public static function assign(WikiOperation $operation, WikiSource $source, int $ordinal = 1): WikiOperationFile
    {
        return WikiOperationFile::query()->create(['operation_id' => $operation->id, 'workspace_id' => $source->workspace_id, 'file_id' => $source->id, 'phase' => $operation->phase, 'ordinal' => $ordinal, 'batch_index' => 0, 'assigned_path' => $operation->phase.'/'.$source->id.'.md', 'source_revision' => $source->source_revision]);
    }

    public static function retrieval(Workspace $workspace): WikiActor
    {
        [$key] = self::key($workspace);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->id, 'project_id' => $workspace->project_id, 'created_by_user_id' => null]);
        $turn = 'turn_'.Str::ulid();
        AiUsageScope::query()->create(['project_id' => $workspace->project_id, 'api_key_id' => $key->id, 'actor_user_id' => null, 'workspace_id' => $workspace->id, 'chat_id' => $chat->id, 'origin_type' => 'turn', 'origin_id' => $turn]);

        $claim = 'claim_'.Str::ulid();
        DB::table('execution_turn_journal')->insert(['turn_id' => $turn, 'project_id' => $workspace->project_id, 'api_key_id' => $key->id, 'actor_user_id' => null, 'chat_id' => $chat->id, 'workspace_id' => $workspace->id, 'team_id' => $chat->team_id, 'status' => 'running', 'claim_token' => $claim, 'fence' => 1, 'lease_expires_at' => now()->addMinutes(2), 'started_at' => now(), 'created_at' => now(), 'updated_at' => now()]);

        return new WikiActor($workspace->project_id, $key->id, null, $workspace->id, ['chat_id' => $chat->id, 'turn_id' => $turn, 'claim_token' => $claim, 'fence' => 1]);
    }

    public static function actor(WikiOperation $operation): WikiActor
    {
        return new WikiActor($operation->project_id, $operation->api_key_id, $operation->actor_user_id, $operation->workspace_id, ['operation_id' => $operation->id, 'claim_token' => $operation->claim_token, 'fence' => $operation->fence, 'phase' => $operation->phase]);
    }
}
