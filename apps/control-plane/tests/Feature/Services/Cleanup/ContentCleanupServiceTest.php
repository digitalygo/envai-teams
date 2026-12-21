<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ContentCleanupIntent;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Models\ProjectSkill;
use App\Models\WikiOperation;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Cleanup\CleanupException;
use App\Services\Cleanup\ContentCleanupService;
use App\Services\Cleanup\ContentCutService;
use App\Services\Cleanup\WorkspaceContentCleanup;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaBillingAggregateService;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\MediaObjectReclaimer;
use App\Services\Reporting\UsageReport;
use App\Services\Wiki\WikiState;
use Carbon\CarbonImmutable;
use Illuminate\Http\Client\Request as ClientRequest;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;
use Tests\Support\WikiFixtures;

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
            ->and($projectIntent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($projectIntent->fresh()->last_error_code)->toBe('cleanup_media_unconfirmed')
            ->and($projectIntent->fresh()->finished_at)->toBeNull()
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

        advanceToCleanupDeadline($generation);
        $this->travel(3)->hours();
        Storage::fake('local');
        expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(1);
        $this->processCleanup();

        expect(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeFalse()
            ->and(MediaStorageObject::query()->where('request_id', $generation->getKey())->exists())->toBeFalse()
            ->and(DB::table('media_billing_aggregates')->where('project_id', $project->getKey())->exists())->toBeTrue();
        assertUnconfirmedProjectCleanup();
    });

    it('never promotes an unqualified historical project even after ordinary reclamation succeeds', function (bool $companyCut, bool $schedulerFirst, bool $synthetic): void {
        if ($synthetic) {
            config(['envai.media.synthetic_writer_epoch' => true]);
        }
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
        if ($schedulerFirst) {
            expect(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(1);
        }
        $response = $this->actingAs($admin)
            ->deleteJson($companyCut ? '/api/v1/companies/'.$company->getKey() : '/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $projectIntent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();
        $workspaceIntent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_WORKSPACE)->sole();
        expect($key->fresh()->revoked_at)->not->toBeNull()
            ->and($generation->fresh())->toBeNull()
            ->and($workspaceIntent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($projectIntent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($projectIntent->last_error_code)->toBe('cleanup_dependencies_pending')
            ->and(MediaStorageObject::query()->where('request_id', $generation->getKey())->exists())->toBeTrue()
            ->and(collect($response->json('data.cleanup'))->pluck('status'))->toContain(ContentCleanupIntent::STATUS_PENDING);

        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);
        $this->processCleanup();
        expect($workspaceIntent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($projectIntent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($projectIntent->fresh()->last_error_code)->toBe('cleanup_media_unconfirmed')
            ->and($generation->fresh())->toBeNull()
            ->and(DB::table('pending_media_removals')->count())->toBe(0)
            ->and(app(MediaObjectReclaimer::class)->reclaim())->toBe(0);

        $disk = Storage::fake('not-configured-disk');
        $disk->put('media/unknown-object', 'synthetic');
        MediaStorageObject::query()->where('request_id', $generation->getKey())->update(['next_attempt_at' => null]);
        expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(1);
        ContentCleanupIntent::query()->open()->update(['deadline_at' => now()->subMinute()]);
        Log::spy();
        $this->processCleanup();
        $disk->assertMissing('media/unknown-object');
        assertUnconfirmedProjectCleanup();
        expect($generation->fresh())->toBeNull()
            ->and(MediaStorageObject::query()->where('request_id', $generation->getKey())->exists())->toBeFalse()
            ->and(DB::table('media_writer_epochs')->count())->toBe(0)
            ->and(ContentCleanupIntent::query()->open()->count())->toBe($companyCut ? 2 : 1);
        foreach (ContentCleanupIntent::query()->open()->get() as $intent) {
            expect($intent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)->and($intent->finished_at)->toBeNull();
            Log::shouldHaveReceived('warning')->withArgs(fn (string $message, array $context): bool => $message === 'content_cleanup_overrun'
                && $context['intent_id'] === $intent->getKey());
        }
    })->with([
        'synthetic guard without coverage' => [false, false, true],
        'project first' => [false, false, false],
        'scheduler before project' => [false, true, false],
        'company first' => [true, false, false],
        'scheduler before company' => [true, true, false],
    ]);

    it('requires own project intents and independent proof even when old completed children are not reopened', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $this->createProject($company);
        $this->actingAs($admin)->deleteJson('/api/v1/companies/'.$company->getKey())->assertOk();
        $parent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_COMPANY)->sole();
        $child = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();
        $service = app(ContentCleanupService::class);
        DB::beginTransaction();
        $child->delete();
        expect($service->process($parent->getKey()))->toBeFalse()
            ->and($parent->fresh()->last_error_code)->toBe('cleanup_dependencies_pending');
        DB::rollBack();
        ContentCleanupIntent::query()->whereKey($child->getKey())->update(['status' => ContentCleanupIntent::STATUS_COMPLETED, 'finished_at' => now()]);
        $completed = ContentCleanupIntent::query()->findOrFail($child->getKey());
        expect($service->process($parent->getKey()))->toBeFalse()
            ->and($parent->fresh()->last_error_code)->toBe('cleanup_media_unconfirmed')
            ->and($parent->fresh()->finished_at)->toBeNull()
            ->and($service->claim($completed->getKey()))->toBeNull()
            ->and($completed->fresh()->getAttributes())->toBe($completed->getAttributes());
    });

    it('rotates pending projects behind an unrelated company retry without waiting for workspace cleanup to purge media', function (): void {
        $this->freezeSecond();
        $cut = app(ContentCutService::class);
        $service = app(ContentCleanupService::class);
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);
        $generation = ImageGenerationRequestRecord::factory()->expired()->create([
            'project_id' => $project->getKey(),
            'status' => GenerationStatus::Succeeded,
        ]);
        foreach (range(1, 25) as $number) {
            $this->createProject($company, 'Pending '.$number);
        }
        $intents = collect($cut->deleteCompany($this->companyAdmin($company), $company->getKey()));
        $workspaceIntent = $intents->firstWhere('workspace_id', $workspace->getKey());
        $service->claim($workspaceIntent->getKey());
        $projects = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT);

        $this->travel(1)->second();
        $other = $this->createCompany('Other');
        [$retry] = $cut->deleteCompany($this->companyAdmin($other), $other->getKey());
        $service->release($service->claim($retry->getKey()), 'cleanup_dependencies_pending');
        $this->travel(1)->second();
        expect($service->processDue())->toBe(0)
            ->and((clone $projects)->where('attempts', 1)->count())->toBe(25)
            ->and($retry->fresh()->attempts)->toBe(1);

        $this->travel(1)->second();
        expect($service->processDue())->toBe(1)
            ->and($retry->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($retry->fresh()->attempts)->toBe(2)
            ->and($projects->where('status', ContentCleanupIntent::STATUS_PENDING)
                ->whereNull('finished_at')->where('attempts', '>', 0)->count())->toBe(26)
            ->and($workspaceIntent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PROCESSING)
            ->and($generation->fresh())->toBeNull();
    });

    it('can finish a cut company with no projects or dependent intents', function (): void {
        $company = $this->createCompany();
        $this->actingAs($this->companyAdmin($company))->deleteJson('/api/v1/companies/'.$company->getKey())->assertOk();
        $intent = ContentCleanupIntent::query()->sole();
        expect($intent->kind)->toBe(ContentCleanupIntent::KIND_COMPANY)
            ->and($intent->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($intent->finished_at)->not->toBeNull();
    });

    it('rechecks covered projects and missing children at company completion without consulting other tenants', function (): void {
        config(['envai.media.synthetic_writer_epoch' => true]);
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $first = $this->createProject($company, 'First');
        $second = $this->createProject($company, 'Second');
        $other = $this->createProject($this->createCompany('Other'));
        foreach ([$first, $second, $other] as $project) {
            DB::table('media_writer_epochs')->insert(['project_id' => $project->getKey(), 'covered_from_birth' => true]);
        }
        $unrelated = ImageGenerationRequestRecord::factory()->create(['project_id' => $other->getKey()]);
        app(MediaObjectJournal::class)->reserveOutput('attempt', $unrelated->getKey(), 'local');
        $intents = collect(app(ContentCutService::class)->deleteCompany($admin, $company->getKey()));
        $parent = $intents->firstWhere('kind', ContentCleanupIntent::KIND_COMPANY);
        $child = $intents->firstWhere('project_id', $first->getKey());
        $service = app(ContentCleanupService::class);
        $lease = $service->claim($parent->getKey());
        expect($service->complete($lease, true))->toBeFalse();
        expect($service->process($child->getKey()))->toBeTrue()
            ->and($service->process($intents->firstWhere('project_id', $second->getKey())->getKey()))->toBeTrue();
        DB::beginTransaction();
        $child->delete();
        expect($service->process($parent->getKey()))->toBeFalse();
        DB::rollBack();
        config(['envai.media.synthetic_writer_epoch' => false]);
        expect($service->process($parent->getKey()))->toBeFalse();
        config(['envai.media.synthetic_writer_epoch' => true]);
        expect($service->process($parent->getKey()))->toBeTrue()
            ->and(DB::table('pending_media_removals')->sole()->project_id)->toBe($other->getKey());
    });

    it('checks graph and pending references again under the project lease and isolates a recreated project', function (): void {
        config(['envai.media.synthetic_writer_epoch' => true]);
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        DB::table('media_writer_epochs')->insert(['project_id' => $project->getKey(), 'covered_from_birth' => true]);
        $generation = ImageGenerationRequestRecord::factory()->create(['project_id' => $project->getKey()]);
        [$journal] = app(MediaObjectJournal::class)->reserveOutput('attempt', $generation->getKey(), 'local');
        $cut = app(ContentCutService::class);
        [$intent] = $cut->deleteProject($admin, $project->getKey());
        $service = app(ContentCleanupService::class);
        expect($service->complete($service->claim($intent->getKey()), true))->toBeFalse()
            ->and($service->process($intent->getKey()))->toBeFalse()
            ->and($intent->fresh()->last_error_code)->toBe('cleanup_media_pending');
        advanceToCleanupDeadline($generation);
        $this->freezeSecond();
        expect($service->process($intent->getKey()))->toBeFalse()
            ->and($generation->fresh())->toBeNull()
            ->and($service->complete($service->claim($intent->getKey()), true))->toBeFalse()
            ->and($intent->fresh()->last_error_code)->toBe('cleanup_media_unconfirmed');
        $replacement = $this->createProject($company);
        DB::table('media_writer_epochs')->insert(['project_id' => $replacement->getKey(), 'covered_from_birth' => true]);
        [$next] = $cut->deleteProject($admin, $replacement->getKey());
        expect($service->processDue(1))->toBe(1)
            ->and($next->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($journal->getKey())
            ->and(json_encode($service->describe([$intent]), JSON_THROW_ON_ERROR))->not->toContain($journal->getKey(), $journal->object_key, 'pending_media_removals');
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

    it('purges completed Wiki file attempts before deleting their workspace operations', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);
        [$otherWorkspace] = $this->conversation($project);
        Storage::fake('wiki-test');

        $indexedAttempt = function (Workspace $owner): array {
            $source = WikiFixtures::source($owner, ['lifecycle' => 'raw', 'indexing_status' => 'processed']);
            Storage::disk('wiki-test')->put($source->storage_key, 'text');
            $operation = WikiFixtures::operation($owner);
            WikiFixtures::assign($operation, $source)->update(['status' => 'succeeded']);
            $operation->update(['status' => 'completed', 'finished_at' => now()]);
            $attemptId = 'wfa_'.Str::ulid();
            DB::table('wiki_file_attempts')->insert([
                'id' => $attemptId,
                'operation_id' => $operation->id,
                'file_id' => $source->id,
                'phase' => 'inbox',
                'model' => 'configured-primary',
                'fence' => 1,
                'status' => 'completed',
                'lease_expires_at' => now()->subMinute(),
                'created_at' => now(),
                'updated_at' => now(),
            ]);

            return [$source, $operation, $attemptId];
        };

        [$source, $operation, $attemptId] = $indexedAttempt($workspace);
        [$otherSource, $otherOperation, $otherAttemptId] = $indexedAttempt($otherWorkspace);
        new FakeFilesystemHttpFake(directories: [
            '/workspaces/'.$workspace->getKey(),
            '/workspaces/'.$otherWorkspace->getKey(),
        ]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();
        $this->processCleanup();

        $intent = ContentCleanupIntent::query()->where('workspace_id', $workspace->getKey())->sole();
        expect($intent->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and($intent->last_error_code)->toBeNull()
            ->and(DB::table('wiki_file_attempts')->where('id', $attemptId)->exists())->toBeFalse()
            ->and(WikiOperation::query()->whereKey($operation->id)->exists())->toBeFalse()
            ->and(WikiSource::query()->whereKey($source->id)->exists())->toBeFalse()
            ->and(DB::table('wiki_file_attempts')->where('id', $otherAttemptId)->exists())->toBeTrue()
            ->and(WikiOperation::query()->whereKey($otherOperation->id)->exists())->toBeTrue()
            ->and(WikiSource::query()->whereKey($otherSource->id)->exists())->toBeTrue();
        Storage::disk('wiki-test')->assertMissing($source->storage_key);
        Storage::disk('wiki-test')->assertExists($otherSource->storage_key);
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

    it('accepts a protected empty shell only after independently proving that both filesystem views are empty', function (string $variant, bool $completed, ?string $failure): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);
        $root = '/workspaces/'.$workspace->getKey();
        $children = ['artifact', ' notes.md '];
        $inventoryCalls = 0;
        $listCalls = 0;
        $deletions = [];

        config([
            'envai.fake_filesystem.api_url' => 'http://vfs.test',
            'wiki.ffs.base_url' => 'http://managed.test',
            'wiki.ffs.service_token' => $variant === 'no credentials' ? '' : 'managed-token',
        ]);
        Http::preventStrayRequests();
        Http::fake(function (ClientRequest $request) use ($root, $variant, &$children, &$inventoryCalls, &$listCalls, &$deletions) {
            $endpoint = (string) parse_url($request->url(), PHP_URL_PATH);

            if (str_ends_with($endpoint, '/v1/filesystem/commands/rm')) {
                $path = $request['path'];
                expect($request['recursive'])->toBeTrue();
                $deletions[] = $path;

                if ($path === $root) {
                    return Http::response(['response' => $variant === 'unknown denial'
                        ? 'unexpected managed namespace access denied'
                        : 'managed namespace access denied']);
                }

                expect($path)->toBeIn([$root.'/artifact', $root.'/ notes.md ']);
                if ($variant !== 'raw residue') {
                    $children = array_values(array_filter($children, fn (string $name): bool => $root.'/'.$name !== $path));
                }

                return Http::response(['response' => '']);
            }

            if (str_ends_with($endpoint, '/v1/filesystem/commands/ls')) {
                $listCalls++;
                expect($request['path'])->toBe($root);

                return Http::response([
                    'response' => $variant === 'ambiguous raw list' ? "artifact\n../elsewhere" : implode("\n", $children),
                    'truncated' => $variant === 'truncated raw list',
                ]);
            }

            if (str_ends_with($endpoint, '/inventory')) {
                $inventoryCalls++;

                if ($variant === 'unknown managed scope') {
                    return Http::response(['error' => ['code' => 'not_found']], 404);
                }

                return Http::response([
                    'entries' => $variant === 'malformed managed inventory' ? null : [],
                    'inventory_revision' => 1,
                    'total_count' => $variant === 'inconsistent managed inventory' ? 1 : 0,
                    'is_complete' => true,
                    'next_cursor' => null,
                ]);
            }

            throw new RuntimeException('Unexpected cleanup request: '.$endpoint);
        });

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $intent = ContentCleanupIntent::query()->sole();
        expect($intent->status)->toBe($completed ? ContentCleanupIntent::STATUS_COMPLETED : ContentCleanupIntent::STATUS_PENDING)
            ->and($intent->last_error_code)->toBe($failure);

        if ($completed) {
            expect($deletions)->toBe([$root, $root.'/artifact', $root.'/ notes.md '])
                ->and($listCalls)->toBe(2)
                ->and($inventoryCalls)->toBe(2)
                ->and($children)->toBe([]);
        }

        if (in_array($variant, ['unknown denial', 'no credentials', 'ambiguous raw list', 'truncated raw list'], true)) {
            expect($deletions)->toBe([$root])->and($inventoryCalls)->toBe(0);
        }
    })->with([
        ['confirmed empty views', true, null],
        ['no credentials', false, 'cleanup_storage_unavailable'],
        ['unknown denial', false, 'cleanup_storage_unknown'],
        ['ambiguous raw list', false, 'cleanup_storage_unknown'],
        ['truncated raw list', false, 'cleanup_storage_unknown'],
        ['raw residue', false, 'cleanup_residual_content'],
        ['unknown managed scope', false, 'cleanup_storage_unknown'],
        ['malformed managed inventory', false, 'cleanup_storage_unknown'],
        ['inconsistent managed inventory', false, 'cleanup_storage_unconfirmed'],
    ]);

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

        expect($service->process((string) $projectIntent->getKey()))->toBeFalse();
        assertUnconfirmedProjectCleanup();
    });

    it('rejects covered project completion at lease expiry and after replacement', function (): void {
        config(['envai.media.synthetic_writer_epoch' => true]);
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        DB::table('media_writer_epochs')->insert(['project_id' => $project->getKey(), 'covered_from_birth' => true]);
        [$intent] = app(ContentCutService::class)->deleteProject($admin, $project->getKey());
        $service = app(ContentCleanupService::class);
        $this->freezeSecond();
        $stale = $service->claim($intent->getKey());
        expect($stale->intent->kind)->toBe(ContentCleanupIntent::KIND_PROJECT);

        $this->travel(300)->seconds();
        expect($service->complete($stale, true))->toBeFalse()
            ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PROCESSING)
            ->and($intent->fresh()->attempts)->toBe($stale->attempt);

        $current = $service->claim($intent->getKey());
        expect($current->attempt)->toBe($stale->attempt + 1)
            ->and($service->complete($stale, true))->toBeFalse()
            ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_PROCESSING)
            ->and($service->complete($current, true))->toBeTrue()
            ->and($intent->fresh()->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED);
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

        advanceToCleanupDeadline($generation);
        $this->travel(3)->hours();
        $this->processCleanup();

        expect(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeFalse()
            ->and(DB::table('media_billing_aggregates')->where('project_id', $project->getKey())->exists())->toBeFalse();
        assertUnconfirmedProjectCleanup();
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
        expect($upload->fresh())->not->toBeNull();
        advanceToCleanupDeadline($upload);
        $this->processCleanup();

        expect(ImageUploadRecord::query()->whereKey($upload->getKey())->exists())->toBeFalse();
        assertUnconfirmedProjectCleanup();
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

        advanceToCleanupDeadline($generation);
        $this->travel(3)->hours();
        Storage::fake('local');
        expect(app(MediaObjectReclaimer::class)->reclaim())->toBe(1);
        $this->processCleanup();

        assertUnconfirmedProjectCleanup();
        expect(ImageGenerationRequestRecord::query()->whereKey($generation->getKey())->exists())->toBeFalse()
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
        $generation = ImageGenerationRequestRecord::factory()->create([
            'project_id' => $project->getKey(),
            'api_key_id' => $key->getKey(),
            'status' => GenerationStatus::Succeeded,
        ]);
        $attempt = cleanupTerminalAttempt($generation, 1_500_000, 'USD');
        app(MediaBillingAggregateService::class)->reconcile($generation);
        $attempt->update(['price_amount_micros' => 2_500_000]);
        advanceToCleanupDeadline($generation);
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
            ->and((int) $priced->unknown_observations)->toBe(0);
        assertUnconfirmedProjectCleanup();
    });
});

function assertUnconfirmedProjectCleanup(): void
{
    $intent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_PROJECT)->sole();
    expect($intent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
        ->and($intent->last_error_code)->toBe('cleanup_media_unconfirmed')
        ->and($intent->finished_at)->toBeNull();
}

function advanceToCleanupDeadline(ImageGenerationRequestRecord|ImageUploadRecord $request): void
{
    DB::statement(sprintf(
        <<<'SQL'
        create or replace function public.clock_timestamp() returns timestamptz language sql immutable as $body$ select timestamptz '%s' $body$
        SQL,
        $request->expires_at->toIso8601String(),
    ));
    DB::statement('set local search_path = public, pg_catalog');
}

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

describe('PII dictionary cleanup', function (): void {
    it('deletes encrypted PII rows on soft-deleted chat cleanup while preserving journals, accounting, and unrelated chats', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        [, , $siblingChat] = $this->conversation($project, $workspace);
        [$otherWorkspace, , $otherChat] = $this->conversation($project);
        [$key] = $this->projectKey($project);

        $this->seedChatContent($project, $workspace, $chat, $key, 'pii-chat-sentinel');
        $this->seedCompletion($project, $workspace, $chat, $key);
        [, , $amountDay] = $this->seedInvocation($project, $workspace, $key, 'USD', '1.750000000000');

        $journal = DB::table('execution_turn_journal')->where('chat_id', $chat->getKey())->sole();
        DB::table('execution_turn_journal')->where('turn_id', $journal->turn_id)->update([
            'claim_token' => 'claim_pii_chat',
            'fence' => 2,
            'completion_payload' => json_encode([
                'ID' => $journal->turn_id,
                'ProjectID' => $project->getKey(),
                'APIKeyID' => $key->getKey(),
                'Status' => 'succeeded',
                'CostUSD' => 1.75,
                'anonymize' => true,
                'dictionary_revision' => 1,
            ], JSON_THROW_ON_ERROR),
        ]);

        seedPiiDictionaryRows($chat, $journal->turn_id, $key);
        $siblingTurnId = seedPiiDictionaryRowsWithJournal($siblingChat, $key);
        $otherTurnId = seedPiiDictionaryRowsWithJournal($otherChat, $key);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey().'/chats/'.$chat->getKey())
            ->assertOk();

        $this->processCleanup();

        $intent = ContentCleanupIntent::query()->where('kind', ContentCleanupIntent::KIND_CHAT)->sole();
        $freshJournal = DB::table('execution_turn_journal')->where('turn_id', $journal->turn_id)->sole();

        expect($intent->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and(DB::table('pii_dictionary_turns')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(DB::table('pii_dictionary_turns')->where('turn_id', $siblingTurnId)->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $siblingChat->getKey())->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_turns')->where('turn_id', $otherTurnId)->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $otherChat->getKey())->exists())->toBeTrue()
            ->and($freshJournal->status)->toBe('completed')
            ->and($freshJournal->claim_token)->toBe('claim_pii_chat')
            ->and((int) $freshJournal->fence)->toBe(2)
            ->and((string) $freshJournal->terminal_payload)->not->toContain('pii-chat-sentinel')
            ->and(DB::selectOne("SELECT completion_payload->>'CostUSD' AS cost FROM execution_turn_journal WHERE turn_id = ?", [$journal->turn_id])->cost)->toBe('1.75');

        $report = app(UsageReport::class)->project(
            Project::withTrashed()->findOrFail($project->getKey()),
            CarbonImmutable::parse($amountDay->toDateString()),
            CarbonImmutable::parse($amountDay->toDateString()),
            null,
            1,
            31,
        );

        expect(collect($report->items()[0]['totals'])->firstWhere('currency', 'USD')['amount'])->toBe('1.750000000000');
    });

    it('deletes encrypted PII rows on soft-deleted workspace and project cleanup while preserving journals, accounting, and unrelated workspaces or projects', function (): void {
        $company = $this->createCompany();
        $admin = $this->companyAdmin($company);
        $project = $this->createProject($company, 'Target Project');
        $otherProject = $this->createProject($company, 'Other Project');

        [$workspace, , $chatOne] = $this->conversation($project);
        [, , $chatTwo] = $this->conversation($project, $workspace);
        [$otherWorkspace, , $otherWorkspaceChat] = $this->conversation($project);
        [$unrelatedProjectWorkspace, , $otherProjectChat] = $this->conversation($otherProject);

        [$key] = $this->projectKey($project);
        [$otherKey] = $this->projectKey($otherProject);

        $this->seedChatContent($project, $workspace, $chatOne, $key, 'pii-workspace-sentinel');
        $this->seedCompletion($project, $workspace, $chatOne, $key);
        [, , $amountDay] = $this->seedInvocation($project, $workspace, $key, 'USD', '3.250000000000');

        $journalOne = DB::table('execution_turn_journal')->where('chat_id', $chatOne->getKey())->sole();
        seedPiiDictionaryRows($chatOne, $journalOne->turn_id, $key);
        $turnTwo = seedPiiDictionaryRowsWithJournal($chatTwo, $key);
        $otherWorkspaceTurn = seedPiiDictionaryRowsWithJournal($otherWorkspaceChat, $key);
        $otherProjectTurn = seedPiiDictionaryRowsWithJournal($otherProjectChat, $otherKey);

        new FakeFilesystemHttpFake(directories: [
            '/workspaces/'.$workspace->getKey(),
            '/workspaces/'.$otherWorkspace->getKey(),
        ]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $this->processCleanup();

        $workspaceIntent = ContentCleanupIntent::query()
            ->where('kind', ContentCleanupIntent::KIND_WORKSPACE)
            ->where('workspace_id', $workspace->getKey())
            ->sole();

        expect($workspaceIntent->status)->toBe(ContentCleanupIntent::STATUS_COMPLETED)
            ->and(DB::table('pii_dictionary_turns')->where('workspace_id', $workspace->getKey())->exists())->toBeFalse()
            ->and(DB::table('pii_dictionary_scopes')->where('workspace_id', $workspace->getKey())->exists())->toBeFalse()
            ->and(DB::table('pii_dictionary_turns')->whereIn('turn_id', [$journalOne->turn_id, $turnTwo])->exists())->toBeFalse()
            ->and(DB::table('pii_dictionary_turns')->where('turn_id', $otherWorkspaceTurn)->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $otherWorkspaceChat->getKey())->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_turns')->where('turn_id', $otherProjectTurn)->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $otherProjectChat->getKey())->exists())->toBeTrue()
            ->and(DB::table('execution_turn_journal')->where('turn_id', $journalOne->turn_id)->exists())->toBeTrue();

        $this->actingAs($admin)
            ->deleteJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();

        $this->processCleanup();

        $projectIntent = ContentCleanupIntent::query()
            ->where('kind', ContentCleanupIntent::KIND_PROJECT)
            ->where('project_id', $project->getKey())
            ->sole();

        expect($projectIntent->status)->toBe(ContentCleanupIntent::STATUS_PENDING)
            ->and($projectIntent->finished_at)->toBeNull()
            ->and($projectIntent->last_error_code)->toBe('cleanup_media_unconfirmed')
            ->and(DB::table('pii_dictionary_turns')->where('project_id', $project->getKey())->exists())->toBeFalse()
            ->and(DB::table('pii_dictionary_scopes')->where('project_id', $project->getKey())->exists())->toBeFalse()
            ->and(DB::table('pii_dictionary_turns')->where('turn_id', $otherProjectTurn)->exists())->toBeTrue()
            ->and(DB::table('pii_dictionary_scopes')->where('chat_id', $otherProjectChat->getKey())->exists())->toBeTrue()
            ->and(DB::table('execution_turn_journal')->where('turn_id', $journalOne->turn_id)->exists())->toBeTrue();

        $report = app(UsageReport::class)->project(
            Project::withTrashed()->findOrFail($project->getKey()),
            CarbonImmutable::parse($amountDay->toDateString()),
            CarbonImmutable::parse($amountDay->toDateString()),
            null,
            1,
            31,
        );

        expect(collect($report->items()[0]['totals'])->firstWhere('currency', 'USD')['amount'])->toBe('3.250000000000');
    });

    it('rejects cleanup completion if encrypted PII dictionary rows remain present', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        [$key] = $this->projectKey($project);
        $turnId = seedPiiDictionaryRowsWithJournal($chat, $key);

        $cleanup = app(WorkspaceContentCleanup::class);
        $assertChatClean = new ReflectionMethod(WorkspaceContentCleanup::class, 'assertChatClean');
        $assertWorkspaceClean = new ReflectionMethod(WorkspaceContentCleanup::class, 'assertWorkspaceClean');

        expect(fn () => $assertChatClean->invoke($cleanup, $project->getKey(), $workspace->getKey(), $chat->getKey()))
            ->toThrow(CleanupException::class, 'cleanup_residual_content')
            ->and(fn () => $assertWorkspaceClean->invoke($cleanup, $workspace->getKey(), false))
            ->toThrow(CleanupException::class, 'cleanup_residual_content');

        DB::table('pii_dictionary_turns')->where('turn_id', $turnId)->delete();

        expect(fn () => $assertChatClean->invoke($cleanup, $project->getKey(), $workspace->getKey(), $chat->getKey()))
            ->toThrow(CleanupException::class, 'cleanup_residual_content')
            ->and(fn () => $assertWorkspaceClean->invoke($cleanup, $workspace->getKey(), false))
            ->toThrow(CleanupException::class, 'cleanup_residual_content');
    });
});

function seedPiiDictionaryRowsWithJournal(Chat $chat, ApiKey $apiKey): string
{
    $turnId = 'cmpl_'.Str::ulid();

    DB::table('execution_turn_journal')->insert([
        'turn_id' => $turnId,
        'project_id' => $chat->project_id,
        'api_key_id' => $apiKey->getKey(),
        'actor_user_id' => null,
        'chat_id' => $chat->getKey(),
        'workspace_id' => $chat->workspace_id,
        'team_id' => $chat->team_id,
        'status' => 'completed',
        'started_at' => now(),
        'finished_at' => now(),
        'terminal_payload' => json_encode(['status' => 'completed'], JSON_THROW_ON_ERROR),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    seedPiiDictionaryRows($chat, $turnId, $apiKey);

    return $turnId;
}

function seedPiiDictionaryRows(Chat $chat, string $turnId, ApiKey $apiKey): void
{
    DB::table('pii_dictionary_scopes')->insert([
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'workspace_id' => $chat->workspace_id,
        'revision' => 1,
        'envelope' => json_encode(['v' => 1, 'kid' => 'v1', 'nonce' => 'nonce', 'ct' => 'ciphertext'], JSON_THROW_ON_ERROR),
        'expires_at' => now()->addDays(14),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    DB::table('pii_dictionary_turns')->insert([
        'turn_id' => $turnId,
        'chat_id' => $chat->getKey(),
        'project_id' => $chat->project_id,
        'workspace_id' => $chat->workspace_id,
        'api_key_id' => $apiKey->getKey(),
        'claim_token' => 'claim_'.Str::ulid(),
        'claim_fence' => 1,
        'revision' => 1,
        'envelope' => json_encode(['v' => 1, 'kid' => 'v1', 'nonce' => 'nonce', 'ct' => 'ciphertext'], JSON_THROW_ON_ERROR),
        'expires_at' => now()->addDays(14),
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}
