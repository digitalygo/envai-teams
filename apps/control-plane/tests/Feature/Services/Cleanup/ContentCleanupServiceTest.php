<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\ContentCleanupIntent;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Models\Workspace;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Cleanup\CleanupException;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\WorkspaceContentCleanup;
use App\Services\Media\MediaObjectJournal;
use App\Services\Reporting\UsageReport;
use App\Services\Wiki\WikiState;
use Carbon\CarbonImmutable;
use Illuminate\Http\Client\Request as ClientRequest;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Str;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Project skill content cuts', function (): void {
    it('hard deletes skills when a project is cut', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'content' => 'project cut content',
        ]);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        expect(ProjectSkill::query()->whereKey($skill->getKey())->exists())->toBeFalse()
            ->and(DB::table('project_skills')->where('content', 'project cut content')->exists())->toBeFalse();
    });

    it('hard deletes skills for every project when a company is cut', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $first = $this->createProject($company, 'First');
        $second = $this->createProject($company, 'Second');
        $firstSkill = ProjectSkill::factory()->create([
            'project_id' => $first->getKey(),
            'content' => 'first company cut content',
        ]);
        $secondSkill = ProjectSkill::factory()->create([
            'project_id' => $second->getKey(),
            'content' => 'second company cut content',
        ]);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey())
            ->assertOk();

        expect(ProjectSkill::query()->whereKey($firstSkill->getKey())->exists())->toBeFalse()
            ->and(ProjectSkill::query()->whereKey($secondSkill->getKey())->exists())->toBeFalse()
            ->and(DB::table('project_skills')->whereIn('content', ['first company cut content', 'second company cut content'])->exists())->toBeFalse();
    });

    it('retains shared project skills when only one workspace is cut', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $skill = ProjectSkill::factory()->create([
            'project_id' => $project->getKey(),
            'content' => '# Shared project guidance',
        ]);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        expect(ProjectSkill::query()->find($skill->getKey())->content)->toBe('# Shared project guidance')
            ->and(DB::table('project_skills')->where('project_id', $project->getKey())->count())->toBe(1);
    });
});

describe('Content cleanup durability', function (): void {
    it('keeps workspace and rollup intents pending until storage removal is confirmed', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        [$key] = $this->projectKey($project);
        $this->seedChatContent($project, $workspace, $chat, $key);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $workspaceIntent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_WORKSPACE)->sole();
        $projectIntent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();

        expect($workspaceIntent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($workspaceIntent->last_error_code)->toBe('cleanup_storage_unavailable')
            ->and($projectIntent->status)->toBe(ContentCleanupIntent::STATUS_PENDING);

        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->processCleanup();

        expect($workspaceIntent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($projectIntent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($workspaceIntent->fresh()->attempts)->toBe(2)
            ->and(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeFalse();
    });

    it('alerts once when an intent exceeds its deadline and never marks it complete early', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $intent = ContentCleanupIntent::query()->sole();
        $intent->forceFill(['deadline_at' => now()->subMinute(), 'status' => ContentCleanupIntent::STATUS_PENDING])->save();
        Log::spy();

        $this->processCleanup();

        expect($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PENDING);

        Log::shouldHaveReceived('warning')
            ->withArgs(fn (string $message, array $context): bool => $message === 'content_cleanup_overrun'
                && $context['intent_id'] === $intent->getKey());
    });

    it('keeps a failed intent retryable and then completes it without false success', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        [$key] = $this->projectKey($project);
        $this->seedChatContent($project, $workspace, $chat, $key);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $intent = ContentCleanupIntent::query()->sole();

        expect($intent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($intent->last_error_code)->not->toBeNull();

        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);
        app(ContentCleanupService::class)->process($intent->getKey());

        $event = DB::table('chat_events')->where('chat_id', $chat->getKey())->sole();
        $journal = DB::table('execution_turn_journal')->where('chat_id', $chat->getKey())->sole();

        expect($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($intent->fresh()->last_error_code)->toBeNull()
            ->and(json_decode((string) $event->data, true))->not->toHaveKey('text')
            ->and((string) $event->data)->not->toContain('sentinel-content')
            ->and((string) $journal->terminal_payload)->not->toContain('sentinel-content')
            ->and($journal->status)->toBe('completed');
    });

    it('purges project media generations while keeping billing aggregates', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $generation = ImageGenerationRequestRecord::factory()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'status' => GenerationStatus::Succeeded,
        ]);
        MediaStorageObject::query()->create([
            'object_kind' => 'generation_output',
            'scope_id' => $generation->getKey(),
            'request_id' => $generation->getKey(),
            'disk' => 'local',
            'object_key' => 'media/missing-object',
            'delete_state' => MediaObjectJournal::STATE_WRITTEN,
            'written_at' => now(),
        ]);
        DB::table('media_billing_aggregates')->insert([
            'id' => 'mba_'.Str::ulid(),
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'admission_day' => now()->toDateString(),
            'currency' => 'USD',
            'cost_category' => 'image_generation',
            'priced_total' => '2.000000000000',
            'priced_observations' => 1,
            'unknown_observations' => 0,
            'created_at' => now(),
            'updated_at' => now(),
        ]);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $this->processCleanup();

        expect(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeTrue()
            ->and(MediaStorageObject::query()->where('request_id', $generation->getKey())->exists())->toBeTrue()
            ->and(DB::table('media_billing_aggregates')->where('project_id', $project->getKey())->exists())->toBeTrue()
            ->and(ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole()->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and(ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole()->last_error_code)->toBe('cleanup_media_pending');

        $this->travel(3)->hours();
        $this->processCleanup();

        expect(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeFalse()
            ->and(MediaStorageObject::query()->where('request_id', $generation->getKey())->exists())->toBeFalse()
            ->and(DB::table('media_billing_aggregates')->where('project_id', $project->getKey())->exists())->toBeTrue()
            ->and(ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);
    });

    it('keeps the project intent pending when a media object cannot be confirmed absent', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $generation = ImageGenerationRequestRecord::factory()->expired()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'status' => GenerationStatus::Succeeded,
        ]);
        MediaStorageObject::query()->create([
            'object_kind' => 'generation_output',
            'scope_id' => $generation->getKey(),
            'request_id' => $generation->getKey(),
            'disk' => 'not-configured-disk',
            'object_key' => 'media/unknown-object',
            'delete_state' => MediaObjectJournal::STATE_WRITTEN,
            'written_at' => now(),
        ]);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $response = $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $projectIntent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();

        expect($projectIntent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($projectIntent->last_error_code)->toBe('cleanup_media_unconfirmed')
            ->and(MediaStorageObject::query()->where('request_id', $generation->getKey())->exists())->toBeTrue()
            ->and(collect($response->json('data.cleanup'))->pluck('status'))->toContain(ContentCleanupIntent::STATUS_PENDING);
    });

    it('keeps the project intent pending while a live generation remains', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        ImageGenerationRequestRecord::factory()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'status' => GenerationStatus::Processing,
        ]);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $projectIntent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();

        expect($projectIntent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($projectIntent->last_error_code)->toBe('cleanup_media_pending');
    });

    it('removes managed filesystem documents with confirmed delete receipts', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);
        $entries = [['handle' => 'doc_fixture', 'kind' => 'raw', 'path' => 'raw/doc.md', 'revision' => 1, 'checksum' => hash('sha256', 'body')]];
        $mutations = [];

        config([
            'envai.fake_filesystem.api_url' => 'http://vfs.test',
            'wiki.ffs.base_url' => 'http://managed.test',
            'wiki.ffs.service_token' => 'managed-token',
        ]);
        Http::preventStrayRequests();
        Http::fake(function (ClientRequest $request) use (&$entries, &$mutations) {
            $path = (string) parse_url($request->url(), PHP_URL_PATH);

            if (str_ends_with($path, '/v1/filesystem/commands/rm')) {
                return Http::response(['response' => 'ok', 'truncated' => false]);
            }

            if (str_ends_with($path, '/v1/filesystem/commands/get_file_metadata')) {
                return Http::response(['response' => 'get_file_metadata: /workspaces/missing: No such file or directory', 'truncated' => false]);
            }

            if (str_ends_with($path, '/inventory')) {
                return Http::response([
                    'entries' => $entries,
                    'inventory_revision' => 1,
                    'examined_count' => count($entries),
                    'total_count' => count($entries),
                    'is_complete' => true,
                    'next_cursor' => null,
                ]);
            }

            if (str_ends_with($path, '/leases/resource')) {
                return Http::response(['fence' => 0]);
            }

            if (str_ends_with($path, '/leases/acquire')) {
                return Http::response(['status' => 'granted', 'grant' => ['lease_request_id' => 'lease', 'resource' => 'handle:doc_fixture', 'holder' => 'cleanup', 'operation_id' => 'cleanup', 'fence' => 1, 'expires_at' => now()->addMinute()->toISOString()]]);
            }

            if (str_ends_with($path, '/leases/release')) {
                return Http::response([]);
            }

            if (str_ends_with($path, '/mutations')) {
                $payload = $request->data();
                $mutations[] = $payload;
                $entries = [];

                return Http::response([
                    'mutation_id' => $payload['mutation_id'],
                    'status' => 'applied',
                    'handle' => $payload['handle'],
                    'path' => 'raw/doc.md',
                    'kind' => 'raw',
                    'revision' => 2,
                    'checksum' => hash('sha256', 'body'),
                    'deleted' => true,
                ]);
            }

            return Http::response(['error' => ['code' => 'not_found']], 404);
        });

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $intent = ContentCleanupIntent::query()->sole();

        expect($intent->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($mutations)->toHaveCount(1)
            ->and($mutations[0]['operation'])->toBe('delete')
            ->and($entries)->toBe([]);
    });

    it('permits terminal metadata reconciliation after the workspace and project are cut', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);
        $workspace->delete();
        $project->delete();

        $state = app(WikiState::class)->lockTerminal($workspace->getKey());

        expect($state->workspace_id)->toBe($workspace->getKey());
    });

    it('scrubs trace agent content and tolerates a workspace without chats', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        [$key] = $this->projectKey($project);
        $this->seedChatContent($project, $workspace, $chat, $key, 'agent-sentinel');
        DB::table('chat_events')->where('chat_id', $chat->getKey())->update([
            'agent' => json_encode(['id' => 'agt_fixture', 'role' => 'orchestrator', 'name' => 'Leaky agent'], JSON_THROW_ON_ERROR),
        ]);
        [$emptyWorkspace] = $this->conversation($project);
        new FakeFilesystemHttpFake(directories: [
            '/workspaces/'.$workspace->getKey(),
            '/workspaces/'.$emptyWorkspace->getKey(),
        ]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();
        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$emptyWorkspace->getKey())
            ->assertOk();

        $this->processCleanup();

        $agent = json_decode((string) DB::table('chat_events')->where('chat_id', $chat->getKey())->value('agent'), true);

        expect($agent)->toBe(['id' => 'agt_fixture', 'role' => 'orchestrator'])
            ->and(ContentCleanupIntent::query()->where('workspace_id', $emptyWorkspace->getKey())->sole()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);
    });

    it('rejects a cleanup intent without a workspace or chat target', function (): void {
        $cleanup = app(WorkspaceContentCleanup::class);

        expect(fn () => $cleanup->cleanupWorkspace(new ContentCleanupIntent(['kind' => 'workspace'])))
            ->toThrow(CleanupException::class, 'cleanup_target_missing')
            ->and(fn () => $cleanup->cleanupChat(new ContentCleanupIntent(['kind' => 'chat'])))
            ->toThrow(CleanupException::class, 'cleanup_target_missing');
    });

    it('never completes a project intent without a successful media purge when dependencies finish late', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $this->conversation($project);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $service = app(ContentCleanupService::class);
        $projectIntent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();
        $lease = $service->claim((string) $projectIntent->getKey());

        expect($lease)->not->toBeNull();

        ContentCleanupIntent::query()
            ->where('kind', ContentCleanupIntent::KIND_WORKSPACE)
            ->update(['status' => ContentCleanupIntent::STATUS_COMPLETED, 'finished_at' => now()]);

        expect($service->complete($lease, false))->toBeFalse()
            ->and($projectIntent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($projectIntent->fresh()->last_error_code)->toBe('cleanup_dependencies_pending');

        expect($service->process((string) $projectIntent->getKey()))->toBeTrue()
            ->and($projectIntent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);
    });

    it('fences stale claims from completing or failing the current attempt', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $service = app(ContentCleanupService::class);
        $intent = ContentCleanupIntent::query()->sole();
        $stale = $service->claim((string) $intent->getKey());

        ContentCleanupIntent::query()->whereKey($intent->getKey())->update(['started_at' => now()->subSeconds(400)]);
        $fresh = $service->claim((string) $intent->getKey());

        expect($stale)->not->toBeNull()
            ->and($fresh)->not->toBeNull()
            ->and($fresh->attempt)->toBe($stale->attempt + 1);

        $service->recordFailure($stale, 'cleanup_internal_error');

        expect($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PROCESSING)
            ->and($intent->fresh()->last_error_code)->toBeNull()
            ->and($intent->fresh()->attempts)->toBe($fresh->attempt);

        expect($service->complete($stale, true))->toBeFalse()
            ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PROCESSING);

        $service->release($stale, 'cleanup_dependencies_pending');

        expect($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PROCESSING)
            ->and($intent->fresh()->last_error_code)->toBeNull();

        expect($service->complete($fresh, true))->toBeTrue()
            ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);

        expect($service->complete($stale, true))->toBeFalse()
            ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);
    });

    it('alerts an overrun while the intent is still processing instead of waiting for lease expiry', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $intent = ContentCleanupIntent::query()->sole();
        ContentCleanupIntent::query()->whereKey($intent->getKey())->update([
            'status' => ContentCleanupIntent::STATUS_PROCESSING,
            'attempts' => 1,
            'started_at' => now()->subSeconds(70),
            'deadline_at' => now()->subSeconds(10),
        ]);
        Log::spy();

        $this->processCleanup();

        expect($intent->fresh()->attempts)->toBe(1)
            ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PROCESSING);

        Log::shouldHaveReceived('warning')
            ->withArgs(fn (string $message, array $context): bool => $message === 'content_cleanup_overrun'
                && $context['intent_id'] === $intent->getKey());
    });

    it('uses the configurable cleanup deadline', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);
        config(['envai.cleanup.deadline_seconds' => 7]);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $intent = ContentCleanupIntent::query()->sole();

        expect($intent->deadline_at->diffInSeconds(now()))->toBeLessThanOrEqual(7);
    });

    it('keeps paid journal and cost metadata while removing content after the cut', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        [$key] = $this->projectKey($project);
        $this->seedChatContent($project, $workspace, $chat, $key, 'paid-sentinel');
        $this->seedCompletion($project, $workspace, $chat, $key);
        [, , $amountDay] = $this->seedInvocation($project, $workspace, $key, 'USD', '1.250000000000');
        $journal = DB::table('execution_turn_journal')->where('chat_id', $chat->getKey())->sole();
        DB::table('execution_turn_journal')->where('turn_id', $journal->turn_id)->update([
            'claim_token' => 'claim_paid',
            'fence' => 3,
            'completion_payload' => json_encode([
                'ID' => $journal->turn_id,
                'ProjectID' => $project->getKey(),
                'APIKeyID' => $key->getKey(),
                'Status' => 'succeeded',
                'CostUSD' => 1.25,
                'Usage' => ['PromptTokens' => 10, 'CompletionTokens' => 5, 'CostUSD' => 1.25],
            ], JSON_THROW_ON_ERROR),
            'terminal_payload' => json_encode([
                'v' => 3,
                'event_id' => 'evt_paid',
                'event_type' => 'turn.completed',
                'occurred_at' => now()->toISOString(),
                'data' => ['turn_id' => $journal->turn_id, 'status' => 'completed', 'text' => 'paid-sentinel', 'usage' => ['prompt_tokens' => 10]],
            ], JSON_THROW_ON_ERROR),
        ]);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $this->processCleanup();

        $freshJournal = DB::table('execution_turn_journal')->where('turn_id', $journal->turn_id)->sole();
        $event = DB::table('chat_events')->where('chat_id', $chat->getKey())->sole();

        expect($freshJournal->status)->toBe('completed')
            ->and($freshJournal->claim_token)->toBe('claim_paid')
            ->and((int) $freshJournal->fence)->toBe(3)
            ->and(DB::selectOne("SELECT completion_payload->>'CostUSD' AS cost FROM execution_turn_journal WHERE turn_id = ?", [$journal->turn_id])->cost)->toBe('1.25')
            ->and((string) $freshJournal->terminal_payload)->not->toContain('paid-sentinel')
            ->and(json_decode((string) $freshJournal->terminal_payload, true)['event_id'])->toBe('evt_paid')
            ->and(json_decode((string) $freshJournal->terminal_payload, true)['data']['usage']['prompt_tokens'])->toBe(10)
            ->and(json_decode((string) $freshJournal->terminal_payload, true)['data']['turn_id'])->toBe($journal->turn_id)
            ->and((string) $event->data)->not->toContain('paid-sentinel');

        $report = app(UsageReport::class)->project(
            Project::withTrashed()->findOrFail($project->getKey()),
            CarbonImmutable::parse($amountDay->toDateString()),
            CarbonImmutable::parse($amountDay->toDateString()),
            null,
            1,
            31,
        );

        expect(collect($report->items()[0]['totals'])->firstWhere('currency', 'USD')['amount'])->toBe('1.250000000000');
    });

    it('waits for an already paid turn to finish and keeps its cost after the cut', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        [$key, $token] = $this->projectKey($project);
        $this->seedChatContent($project, $workspace, $chat, $key, 'inflight-sentinel');
        [, , $amountDay] = $this->seedInvocation($project, $workspace, $key, 'USD', '2.500000000000');
        $journal = DB::table('execution_turn_journal')->where('chat_id', $chat->getKey())->sole();
        DB::table('execution_turn_journal')->where('turn_id', $journal->turn_id)->update([
            'status' => 'running',
            'claim_token' => 'claim_inflight',
            'fence' => 1,
            'lease_expires_at' => now()->addMinute(),
            'finished_at' => null,
        ]);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $this->processCleanup();

        $intent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_WORKSPACE)->sole();

        expect($intent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($intent->last_error_code)->toBe('cleanup_paid_work_pending')
            ->and(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(DB::table('execution_turn_journal')->where('turn_id', $journal->turn_id)->exists())->toBeTrue()
            ->and(ApiKey::query()->findOrFail($key->getKey())->revoked_at)->not->toBeNull();

        $this->withToken($token)
            ->withHeader('X-Envai-Project-Id', $project->getKey())
            ->getJson('/api/v1/agents')
            ->assertUnauthorized();

        DB::table('execution_turn_journal')->where('turn_id', $journal->turn_id)->update([
            'status' => 'completed',
            'finished_at' => now(),
            'terminal_event_type' => 'turn.completed',
            'terminal_payload' => json_encode(['v' => 3, 'event_id' => 'evt_finish', 'event_type' => 'turn.completed', 'occurred_at' => now()->toISOString(), 'data' => ['turn_id' => $journal->turn_id, 'usage' => ['prompt_tokens' => 10]]], JSON_THROW_ON_ERROR),
            'completion_payload' => json_encode(['ID' => $journal->turn_id, 'Status' => 'succeeded', 'CostUSD' => 2.5], JSON_THROW_ON_ERROR),
        ]);

        $this->processCleanup();

        expect($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and(DB::selectOne("SELECT completion_payload->>'CostUSD' AS cost FROM execution_turn_journal WHERE turn_id = ?", [$journal->turn_id])->cost)->toBe('2.5');

        $report = app(UsageReport::class)->project(
            Project::withTrashed()->findOrFail($project->getKey()),
            CarbonImmutable::parse($amountDay->toDateString()),
            CarbonImmutable::parse($amountDay->toDateString()),
            null,
            1,
            31,
        );

        expect(collect($report->items()[0]['totals'])->firstWhere('currency', 'USD')['amount'])->toBe('2.500000000000');
    });

    it('purges a provably unsubmitted generation after the cut without inventing cost', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $generation = ImageGenerationRequestRecord::factory()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'status' => GenerationStatus::Accepted,
            'submitted_at' => null,
        ]);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $this->processCleanup();

        expect(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeTrue()
            ->and(DB::table('media_billing_aggregates')->where('project_id', $project->getKey())->exists())->toBeFalse()
            ->and(ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole()->status)->toBe(ContentCleanupIntent::STATUS_PENDING);

        $this->travel(3)->hours();
        $this->processCleanup();

        expect(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeFalse()
            ->and(DB::table('media_billing_aggregates')->where('project_id', $project->getKey())->exists())->toBeFalse()
            ->and(ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);
    });

    it('holds unbound uploads until their own deadline before purging them', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'request_id' => null,
            'expires_at' => now()->addHour(),
        ]);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $this->processCleanup();

        expect(ImageUploadRecord::query()->whereKey($upload->getKey())->exists())->toBeTrue()
            ->and(ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole()->status)->toBe(ContentCleanupIntent::STATUS_PENDING);

        $this->travel(3)->hours();
        $this->processCleanup();

        expect(ImageUploadRecord::query()->whereKey($upload->getKey())->exists())->toBeFalse()
            ->and(ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);
    });

    it('holds an ambiguous in-flight generation until the hard media TTL and records unknown cost', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $generation = ImageGenerationRequestRecord::factory()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'status' => GenerationStatus::Processing,
            'submitted_at' => now(),
        ]);
        $journal = MediaStorageObject::query()->create([
            'object_kind' => 'generation_output',
            'scope_id' => $generation->getKey(),
            'request_id' => $generation->getKey(),
            'disk' => 'local',
            'object_key' => 'media/ambiguous-object',
            'delete_state' => MediaObjectJournal::STATE_WRITTEN,
            'written_at' => now(),
        ]);
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $this->processCleanup();

        $intent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();

        expect($intent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($intent->last_error_code)->toBe('cleanup_media_pending')
            ->and(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeTrue()
            ->and(MediaStorageObject::query()->whereKey($journal->getKey())->exists())->toBeTrue();

        DB::table('content_cleanup_intents')->where('id', $intent->getKey())->update(['deadline_at' => now()->subMinute()]);
        Log::spy();
        $this->processCleanup();

        Log::shouldHaveReceived('warning')
            ->withArgs(fn (string $message, array $context): bool => $message === 'content_cleanup_overrun'
                && $context['intent_id'] === $intent->getKey());

        $this->travel(3)->hours();
        $this->processCleanup();

        expect($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeFalse()
            ->and(MediaStorageObject::query()->whereKey($journal->getKey())->exists())->toBeFalse();

        $aggregate = DB::table('media_billing_aggregates')->where('project_id', $project->getKey())->where('currency', 'XXX')->sole();

        expect((string) $aggregate->priced_total)->toBe('0.000000000000')
            ->and((int) $aggregate->priced_observations)->toBe(0)
            ->and((int) $aggregate->unknown_observations)->toBe(1);
    });

    it('reconciles an already paid generation exactly before purging it', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$key] = $this->projectKey($project);
        [$workspace] = $this->conversation($project);
        $generation = ImageGenerationRequestRecord::factory()->expired()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'status' => GenerationStatus::Succeeded,
        ]);
        cleanupTerminalAttempt($generation, 1_500_000, 'USD');
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $this->processCleanup();

        $priced = DB::table('media_billing_aggregates')->where('project_id', $project->getKey())->where('currency', 'USD')->sole();

        expect(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeFalse()
            ->and((string) $priced->priced_total)->toBe('1.500000000000')
            ->and((int) $priced->priced_observations)->toBe(1)
            ->and((int) $priced->unknown_observations)->toBe(0)
            ->and(ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);
    });
});

function cleanupTerminalAttempt(ImageGenerationRequestRecord $request, int $amountMicros, string $currency): ImageGenerationAttemptRecord
{
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $request->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->callback_token = (string) Str::uuid();
    $attempt->status = GenerationStatus::Succeeded;
    $attempt->request_payload = [];
    $attempt->effective_payload = [];
    $attempt->price_amount_micros = $amountMicros;
    $attempt->price_currency = $currency;
    $attempt->submitted_at = now();
    $attempt->completed_at = now();
    $attempt->save();

    return $attempt;
}
