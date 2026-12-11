<?php

declare(strict_types=1);

use App\Jobs\Wiki\DeliverWikiWebhook;
use App\Models\FileConversionJob;
use App\Models\WikiMutationIntent;
use App\Models\WikiSource;
use App\Models\WikiUploadIntent;
use App\Models\Workspace;
use App\Services\Wiki\ArtifactService;
use App\Services\Wiki\CatalogService;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\WebhookEvents;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\MemoryManagedFilesystem;
use Tests\Support\WikiFixtures;

it('recovers durable originals receipts references and webhook obligations after process failure', function (): void {
    config(['wiki.enabled' => false, 'wiki.source_disk' => 'wiki-test', 'queue.default' => 'database']);
    Queue::fake();
    Storage::fake('wiki-test');
    $workspace = Workspace::factory()->create();
    $filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $filesystem);
    $source = WikiFixtures::source($workspace, ['lifecycle' => 'raw']);
    $actor = WikiFixtures::retrieval($workspace);
    $category = app(CatalogService::class)->createWithRaw($workspace->id, $source->id, 'Topic', 'Topic details', 'Source');
    $service = app(ArtifactService::class);
    $registration = $service->register($actor, ['mutation_id' => 'recover-create', 'operation' => 'create', 'path' => 'artifacts/recover.md', 'expected_checksum' => hash('sha256', 'text'), 'expected_fence' => 0, 'payload_hash' => hash('sha256', 'create')]);
    $service->register($actor, ['mutation_id' => 'missing-receipt', 'operation' => 'create', 'path' => 'artifacts/missing.md', 'expected_checksum' => hash('sha256', 'text'), 'expected_fence' => 0, 'payload_hash' => hash('sha256', 'missing')]);
    $filesystem->mutate($workspace->id, ['mutation_id' => 'recover-create', 'operation' => 'create', 'kind' => 'artifact', 'path' => 'artifacts/recover.md', 'content' => 'text'], 'holder', 'turn');
    [$fixtureKey] = WikiFixtures::key($workspace);
    foreach (['stored', 'missing'] as $name) {
        $id = 'wsrc_recover_'.$name;
        WikiSource::query()->create(['id' => $id, 'workspace_id' => $workspace->id, 'project_id' => $workspace->project_id, 'api_key_id' => $fixtureKey->id, 'created_by_user_id' => null, 'original_name' => 'source.txt', 'mime_type' => 'text/plain', 'byte_size' => 4, 'original_sha256' => hash('sha256', 'text'), 'storage_disk' => 'wiki-test', 'storage_key' => $name, 'canonical_raw_path' => 'raw/'.$id.'.md', 'lifecycle' => 'uploaded', 'conversion_status' => 'queued', 'indexing_status' => 'pending_conversion']);
        WikiUploadIntent::query()->create(['workspace_id' => $workspace->id, 'created_by_user_id' => null, 'idempotency_key' => $name, 'payload_hash' => hash('sha256', $name), 'file_id' => $id, 'storage_disk' => 'wiki-test', 'storage_key' => $name, 'original_sha256' => hash('sha256', 'text'), 'byte_size' => 4, 'original_name' => 'source.txt', 'mime_type' => 'text/plain', 'format' => 'txt', 'converter' => 'native_text', 'converter_version' => '1', 'created_at' => now()->subMinutes(3)]);
    }
    Storage::disk('wiki-test')->put('stored', 'text');
    $operation = WikiFixtures::operation($workspace);
    $event = app(WebhookEvents::class)->file($operation, $source, 'processed');
    $this->artisan('wiki:recover-work')->assertSuccessful();
    expect(WikiUploadIntent::query()->where('idempotency_key', 'stored')->value('status'))->toBe('prepared');
    expect(FileConversionJob::query()->where('file_id', 'wsrc_recover_stored')->exists())->toBeFalse();
    config(['wiki.enabled' => true]);
    $this->artisan('wiki:recover-work')->assertSuccessful();
    expect(WikiUploadIntent::query()->where('idempotency_key', 'stored')->value('status'))->toBe('accepted');
    expect(FileConversionJob::query()->where('file_id', 'wsrc_recover_stored')->exists())->toBeTrue();
    expect(WikiUploadIntent::query()->where('idempotency_key', 'missing')->first()->error_code)->toBe('upload_recovery_pending');
    expect(WikiMutationIntent::query()->findOrFail('missing-receipt')->error_code)->toBe('artifact_projection_pending');
    expect(WikiMutationIntent::query()->findOrFail('recover-create')->status)->toBe('applied');
    Queue::assertPushed(DeliverWikiWebhook::class, fn ($job): bool => $job->eventId === $event->id);
    $service->requestReference($actor, ['mutation_id' => 'recover-reference', 'artifact_id' => $registration['artifact_id'], 'category_id' => $category['category_id'], 'expected_revision' => 1, 'description' => 'Reference']);
    $this->artisan('wiki:recover-work')->assertSuccessful();
    expect(WikiMutationIntent::query()->findOrFail('recover-reference')->status)->toBe('applied');
    expect($filesystem->mutationCalls)->toBe(1);
});
