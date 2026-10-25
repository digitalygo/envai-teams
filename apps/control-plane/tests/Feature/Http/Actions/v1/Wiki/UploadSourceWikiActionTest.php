<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\UploadSourceWikiAction;
use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiUsageScope;
use App\Models\FileConversionJob;
use App\Models\User;
use App\Models\WikiSource;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config(['queue.default' => 'database', 'wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'wiki.service_token' => 'testing-service-token']);
    Storage::fake('wiki-test');
    Queue::fake();
    $tenant = WikiFixtures::tenant();
    $this->workspace = $tenant['workspace'];
    $this->project = $tenant['project'];
    $this->key = $tenant['key'];
    $this->token = $tenant['token'];
    $this->withToken($this->token);
    $this->base = '/api/v1/workspaces/'.$this->workspace->id;
});

it('accepts a durable conversion source and deduplicates replay', function (): void {
    $file = UploadedFile::fake()->createWithContent('manual.md', "# Manual\n");
    $result = $this->withHeader('Idempotency-Key', 'upload-1')->post($this->base.'/files/sources', ['file' => $file])->assertAccepted()->assertJsonPath('data.conversion.status', 'queued')->assertJsonPath('data.indexing.status', 'pending_conversion');
    $id = $result->json('data.file_id');
    $source = WikiSource::query()->findOrFail($id);
    Storage::disk('wiki-test')->assertExists($source->storage_key);
    expect(Storage::disk('wiki-test')->get($source->storage_key))->toBe("# Manual\n");
    $this->withHeader('Idempotency-Key', 'upload-1')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('manual.md', "# Manual\n")])->assertAccepted()->assertJsonPath('data.file_id', $id);
    expect(WikiSource::query()->count())->toBe(1);
    Queue::assertPushed(ConvertWikiSource::class, 1);
});

it('stages an explicit original source without conversion scope or automatic analysis', function (): void {
    $file = UploadedFile::fake()->createWithContent('original.md', "# Original source\n");
    $result = $this->withHeader('Idempotency-Key', 'original-1')->post($this->base.'/files/sources', ['file' => $file, 'processing' => 'original'])->assertAccepted()->assertJsonPath('data.conversion.status', 'not_required')->assertJsonPath('data.indexing.status', 'pending')->assertJsonPath('data.lifecycle', 'inbox');
    $source = WikiSource::query()->findOrFail($result->json('data.file_id'));
    expect(Storage::disk('wiki-test')->get($source->storage_key))->toBe("# Original source\n");
    expect(FileConversionJob::query()->count())->toBe(0)->and(AiUsageScope::query()->count())->toBe(0);
    Queue::assertNothingPushed();
    $this->withHeader('Idempotency-Key', 'original-1')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', "# Original source\n"), 'processing' => 'original'])->assertAccepted()->assertJsonPath('data.file_id', $source->id);
    $this->withHeader('Idempotency-Key', 'original-1')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', "# Original source\n")])->assertConflict();
    $this->postJson($this->base.'/wiki/outbox/files', ['file_id' => $source->id])->assertSuccessful()->assertJsonPath('data.lifecycle', 'outbox');
    expect(WikiSource::query()->count())->toBe(1);
});

it('rejects changed upload replay unsupported formats missing key and byte overflow', function (): void {
    $this->post($this->base.'/files/sources', [])->assertUnprocessable();
    $this->withHeader('Idempotency-Key', 'bad')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('x.png', 'x')])->assertUnprocessable();
    $this->withHeader('Idempotency-Key', 'stable')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('x.txt', 'one')])->assertAccepted();
    $this->withHeader('Idempotency-Key', 'stable')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('x.txt', 'two')])->assertConflict();
    config(['wiki.max_upload_bytes' => 2]);
    $this->withHeader('Idempotency-Key', 'large')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('x.txt', 'three')])->assertStatus(413);
});

it('accepts only the durable obligation when a synchronous queue is misconfigured', function (): void {
    config(['queue.default' => 'sync']);
    $result = $this->withHeader('Idempotency-Key', 'sync-boundary')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('source.txt', 'text')])->assertAccepted();
    expect(WikiSource::query()->findOrFail($result->json('data.file_id'))->conversion_status)->toBe('queued');
    Queue::assertNotPushed(ConvertWikiSource::class);
});

it('runs durable source upload from validated data without an HTTP request', function (): void {
    auth()->logout();
    WikiFixtures::bindContext($this->workspace, $this->key->id);
    $content = "# Direct upload\n";
    $data = collect(['file' => UploadedFile::fake()->createWithContent('direct.md', $content), 'idempotency_key' => 'direct-upload']);

    $source = UploadSourceWikiAction::run($data, $this->workspace);

    expect($source)->toBeInstanceOf(WikiSource::class)
        ->and($source->workspace_id)->toBe($this->workspace->id)
        ->and($source->project_id)->toBe($this->project->id)
        ->and($source->api_key_id)->toBe($this->key->id)
        ->and($source->conversion_status)->toBe('queued')
        ->and(Storage::disk('wiki-test')->get($source->storage_key))->toBe($content)
        ->and(UploadSourceWikiAction::run($data, $this->workspace)->is($source))->toBeTrue();
    Queue::assertPushed(ConvertWikiSource::class, 1);
});

it('keeps the original project key when another valid key replays the same upload intent', function (): void {
    $file = UploadedFile::fake()->createWithContent('manual.md', "# Manual\n");
    $first = $this->withHeader('Idempotency-Key', 'tenant-retry')->post($this->base.'/files/sources', ['file' => $file])->assertAccepted()->json('data.file_id');
    [, $secondToken] = WikiFixtures::secondKey($this->workspace);
    $this->app['auth']->forgetGuards();
    $this->flushHeaders()->withHeader('X-Envai-Contract-Version', '3')->withToken($secondToken);
    $this->withHeader('Idempotency-Key', 'tenant-retry')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('manual.md', "# Manual\n")])->assertAccepted()->assertJsonPath('data.file_id', $first);

    expect(WikiSource::query()->count())->toBe(1)->and(WikiSource::query()->findOrFail($first)->api_key_id)->toBe($this->key->id);
});

it('keeps a project key usable after its creator is removed and rejects a foreign project key', function (): void {
    $creator = User::factory()->create();
    $tenant = WikiFixtures::tenant($creator);
    $source = WikiFixtures::source($tenant['workspace']);
    expect($source->created_by_user_id)->toBeNull();
    $creator->delete();
    $this->flushHeaders()->withHeader('X-Envai-Contract-Version', '3')->withToken($tenant['token']);
    $this->getJson('/api/v1/workspaces/'.$tenant['workspace']->id.'/files/sources/'.$source->id)->assertSuccessful()->assertJsonPath('data.file_id', $source->id);

    $foreign = WikiFixtures::tenant();
    $this->app['auth']->forgetGuards();
    $this->flushHeaders()->withHeader('X-Envai-Contract-Version', '3')->withToken($foreign['token']);
    $this->withHeader('Idempotency-Key', 'foreign')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('manual.md', 'foreign')])->assertNotFound();
    expect(WikiSource::query()->where('workspace_id', $this->workspace->id)->where('original_name', 'manual.md')->count())->toBe(0);
});
