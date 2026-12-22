<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\UploadSourceWikiAction;
use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiUsageScope;
use App\Models\FileConversionJob;
use App\Models\User;
use App\Models\WikiSource;
use App\Models\WikiUploadIntent;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\WikiException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Symfony\Component\Process\Process;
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

it('stages a private original source with managed wiki disabled and replays the same key', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => true]);
    $content = "# Original staging\n";
    $result = $this->withHeader('Idempotency-Key', 'stage-original')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', $content), 'processing' => 'original'])->assertAccepted()->assertJsonPath('data.conversion.status', 'not_required')->assertJsonPath('data.indexing.status', 'pending')->assertJsonPath('data.lifecycle', 'inbox');
    $source = WikiSource::query()->findOrFail($result->json('data.file_id'));
    expect(Storage::disk('wiki-test')->get($source->storage_key))->toBe($content)
        ->and($source->metadata['processing'])->toBe('original')
        ->and(FileConversionJob::query()->count())->toBe(0)
        ->and(AiUsageScope::query()->count())->toBe(0);
    Queue::assertNothingPushed();

    $this->withHeader('Idempotency-Key', 'stage-original')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', $content), 'processing' => 'original'])->assertAccepted()->assertJsonPath('data.file_id', $source->id);
    expect(WikiSource::query()->count())->toBe(1)->and(WikiUploadIntent::query()->count())->toBe(1);
});

it('denies an authorized replay after the staged original was withdrawn without new writes', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => true]);
    $content = "# Withdrawn replay\n";
    $source = WikiSource::query()->findOrFail($this->withHeader('Idempotency-Key', 'withdrawn-replay')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', $content), 'processing' => 'original'])->assertAccepted()->json('data.file_id'));
    app(SourceStagingService::class)->withdraw($this->workspace->id, $source->id);
    $files = Storage::disk('wiki-test')->allFiles();
    expect($files)->toBe([$source->storage_key]);

    $this->withHeader('Idempotency-Key', 'withdrawn-replay')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', $content), 'processing' => 'original'])->assertNotFound();

    expect(Storage::disk('wiki-test')->allFiles())->toBe($files)
        ->and(WikiSource::query()->count())->toBe(1)
        ->and(WikiUploadIntent::query()->count())->toBe(1)
        ->and(FileConversionJob::query()->count())->toBe(0)
        ->and(AiUsageScope::query()->count())->toBe(0);
    Queue::assertNothingPushed();
});

it('rejects missing and convert processing before any write when managed wiki is disabled', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => true]);
    $this->withHeader('Idempotency-Key', 'missing-processing')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('a.md', 'a')])->assertUnprocessable();
    $this->withHeader('Idempotency-Key', 'convert-processing')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('a.md', 'a'), 'processing' => 'convert'])->assertUnprocessable();

    expect(WikiSource::query()->count())->toBe(0)
        ->and(WikiUploadIntent::query()->count())->toBe(0)
        ->and(AiUsageScope::query()->count())->toBe(0)
        ->and(Storage::disk('wiki-test')->allFiles())->toBe([]);
    Queue::assertNothingPushed();
});

it('denies staging and metadata when both wiki flags are off', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => false]);
    $this->withHeader('Idempotency-Key', 'both-off')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('a.md', 'a'), 'processing' => 'original'])->assertForbidden();
    $source = WikiFixtures::source($this->workspace);
    $this->getJson($this->base.'/files/sources/'.$source->id)->assertForbidden();
    $this->getJson($this->base.'/files/sources/'.$source->id.'/download')->assertForbidden();

    expect(WikiSource::query()->count())->toBe(1)->and(WikiUploadIntent::query()->count())->toBe(0);
});

it('denies direct staging and metadata runs when both wiki flags are off', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => false]);
    auth()->logout();
    WikiFixtures::bindContext($this->workspace, $this->key->id);
    $data = collect(['file' => UploadedFile::fake()->createWithContent('direct.md', 'direct'), 'idempotency_key' => 'direct-off', 'processing' => 'original']);

    expect(fn () => UploadSourceWikiAction::run($data, $this->workspace))->toThrow(WikiException::class, 'forbidden scope');
    expect(WikiSource::query()->count())->toBe(0);
});

it('rejects convert and omitted processing on a direct staging run with managed wiki disabled', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => true]);
    auth()->logout();
    WikiFixtures::bindContext($this->workspace, $this->key->id);
    $file = UploadedFile::fake()->createWithContent('direct.md', 'direct');

    expect(fn () => UploadSourceWikiAction::run(collect(['file' => $file, 'idempotency_key' => 'direct-convert', 'processing' => 'convert']), $this->workspace))->toThrow(WikiException::class, 'invalid processing')
        ->and(fn () => UploadSourceWikiAction::run(collect(['file' => $file, 'idempotency_key' => 'direct-omitted']), $this->workspace))->toThrow(WikiException::class, 'invalid processing');
    expect(WikiSource::query()->count())->toBe(0)->and(WikiUploadIntent::query()->count())->toBe(0);
});

it('keeps managed wiki routes and original download unavailable while staging originals', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => true]);
    $source = WikiSource::query()->findOrFail($this->withHeader('Idempotency-Key', 'managed-off')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', 'original'), 'processing' => 'original'])->assertAccepted()->json('data.file_id'));

    $this->getJson($this->base.'/files/sources/'.$source->id.'/download')->assertForbidden();
    $this->postJson($this->base.'/wiki/outbox/files', ['file_id' => $source->id])->assertForbidden();
    $this->postJson($this->base.'/wiki/inbox/runs', ['webhook_url' => 'https://hooks.example/wiki', 'idempotency_key' => 'inbox-off'])->assertForbidden();
    $this->postJson($this->base.'/wiki/outbox/runs', ['webhook_url' => 'https://hooks.example/wiki', 'idempotency_key' => 'outbox-off'])->assertForbidden();
    $this->postJson($this->base.'/wiki/syncs', ['webhook_url' => 'https://hooks.example/wiki', 'idempotency_key' => 'sync-off'])->assertForbidden();
    $this->getJson($this->base.'/wiki/categories')->assertForbidden();
    $this->getJson($this->base.'/wiki/operations/wop_missing')->assertForbidden();
    $this->getJson($this->base.'/wiki/categories/wcat_missing/index')->assertForbidden();
    $this->withToken('testing-service-token')->postJson('/api/v1/internal/wiki/dispatch', ['project_id' => $this->project->id, 'api_key_id' => $this->key->id, 'workspace_id' => $this->workspace->id, 'actor' => [], 'action' => 'mutation_status', 'arguments' => []])->assertForbidden();

    expect($source->fresh()->lifecycle)->toBe('inbox')->and(FileConversionJob::query()->count())->toBe(0);
});

it('rejects a foreign project key and a foreign workspace source while staging originals', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => true]);
    $foreign = WikiFixtures::tenant();
    $this->app['auth']->forgetGuards();
    $this->flushHeaders()->withHeader('X-Envai-Contract-Version', '3')->withToken($foreign['token']);
    $foreignSource = WikiSource::query()->findOrFail($this->withHeader('Idempotency-Key', 'foreign-staged')->post('/api/v1/workspaces/'.$foreign['workspace']->id.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('foreign.md', 'foreign'), 'processing' => 'original'])->assertAccepted()->json('data.file_id'));
    $this->getJson($this->base.'/files/sources/'.$foreignSource->id)->assertNotFound();
    $this->withHeader('Idempotency-Key', 'foreign-into-mine')->post($this->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('foreign.md', 'foreign'), 'processing' => 'original'])->assertNotFound();

    $this->app['auth']->forgetGuards();
    $this->flushHeaders()->withHeader('X-Envai-Contract-Version', '3')->withToken($this->token);
    $this->getJson($this->base.'/files/sources/'.$foreignSource->id)->assertNotFound();
    $this->getJson('/api/v1/workspaces/'.$foreign['workspace']->id.'/files/sources/'.$foreignSource->id)->assertNotFound();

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

it('uses the larger limit only for a Wiki audio conversion upload', function (): void {
    config(['wiki.max_upload_bytes' => 100]);
    $path = tempnam(sys_get_temp_dir(), 'wiki-audio-limit-');
    try {
        (new Process(['ffmpeg', '-nostdin', '-v', 'error', '-f', 'lavfi', '-i', 'sine=frequency=440:duration=0.25', '-c:a', 'libmp3lame', '-f', 'mp3', '-y', $path]))->mustRun();
        $url = $this->base.'/files/sources';
        $this->withHeader('Idempotency-Key', 'large-audio-conversion')->post($url, ['file' => new UploadedFile($path, 'voice.mp3', 'audio/mpeg', null, true)])
            ->assertAccepted()
            ->assertJsonPath('data.conversion.status', 'queued');
        $this->withHeader('Idempotency-Key', 'large-original-only')->post($url, ['file' => new UploadedFile($path, 'voice.mp3', 'audio/mpeg', null, true), 'processing' => 'original'])
            ->assertStatus(413);
    } finally {
        unlink($path);
    }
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
