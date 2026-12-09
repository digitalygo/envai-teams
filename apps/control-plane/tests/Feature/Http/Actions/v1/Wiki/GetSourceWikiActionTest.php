<?php

declare(strict_types=1);

use App\Actions\v1\Wiki\GetSourceWikiAction;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\WikiException;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config(['wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'wiki.service_token' => 'testing-service-token']);
    Storage::fake('wiki-test');
    Queue::fake();
    $tenant = WikiFixtures::tenant();
    $this->workspace = $tenant['workspace'];
    $this->key = $tenant['key'];
    $this->token = $tenant['token'];
    $this->withToken($this->token);
    $this->base = '/api/v1/workspaces/'.$this->workspace->id;
});

function stageOriginalSourceMetadata(object $test, string $key): WikiSource
{
    $id = $test->withHeader('Idempotency-Key', $key)->post($test->base.'/files/sources', ['file' => UploadedFile::fake()->createWithContent('original.md', "# Original\n"), 'processing' => 'original'])->assertAccepted()->json('data.file_id');

    return WikiSource::query()->findOrFail($id);
}

it('returns scoped lifecycle metadata without storage secrets', function (): void {
    $source = WikiFixtures::source($this->workspace);
    $this->getJson($this->base.'/files/sources/'.$source->id)->assertSuccessful()->assertJsonPath('data.file_id', $source->id)->assertJsonMissingPath('data.storage_key')->assertJsonPath('data.billing.status', 'inactive');
    $other = Workspace::factory()->create();
    $foreign = WikiFixtures::source($other);
    $this->getJson($this->base.'/files/sources/'.$foreign->id)->assertNotFound();
    $this->getJson('/api/v1/workspaces/'.$other->id.'/files/sources/'.$foreign->id)->assertNotFound();
});

it('exposes actionable sanitized conversion failure and scheduled recovery without private provider metadata', function (): void {
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'uploaded', 'conversion_status' => 'failed', 'indexing_status' => 'failed']);
    $retryAt = now()->addMinute();
    $job = FileConversionJob::query()->create(['file_id' => $source->id, 'status' => 'failed', 'converter' => 'mistral', 'converter_version' => '1', 'mutation_id' => 'wmut_diagnostic', 'error_code' => 'provider_limit_exceeded', 'next_retry_at' => $retryAt, 'provider_request_id' => 'private-provider-id', 'metadata' => ['recoverable' => true, 'technical_retry_exhausted' => false, 'provider_error_message' => 'private provider body']]);
    $url = $this->base.'/files/sources/'.$source->id;
    $response = $this->getJson($url)->assertSuccessful()->assertJsonPath('data.conversion.error_code', 'provider_limit_exceeded')->assertJsonPath('data.conversion.recoverable', true)->assertJsonPath('data.conversion.next_retry_at', $job->fresh()->next_retry_at->toISOString());
    expect($response->getContent())->not->toContain('private-provider-id', 'private provider body', 'storage_key');
    $job->update(['metadata' => ['recoverable' => true, 'technical_retry_exhausted' => true]]);
    $this->getJson($url)->assertSuccessful()->assertJsonPath('data.conversion.error_code', 'provider_limit_exceeded')->assertJsonPath('data.conversion.recoverable', false)->assertJsonPath('data.conversion.next_retry_at', null);
    $job->update(['error_code' => 'audio_track_missing', 'next_retry_at' => null, 'metadata' => ['recoverable' => false]]);
    $this->getJson($url)->assertSuccessful()->assertJsonPath('data.conversion.error_code', 'audio_track_missing')->assertJsonPath('data.conversion.recoverable', false);
    $job->update(['error_code' => "provider response: secret\nbody", 'next_retry_at' => $retryAt, 'metadata' => ['recoverable' => true]]);
    $this->getJson($url)->assertSuccessful()->assertJsonPath('data.conversion.error_code', 'conversion_failed');
    app(SourceStagingService::class)->withdraw($this->workspace->id, $source->id);
    $this->getJson($url)->assertSuccessful()->assertJsonPath('data.conversion.recoverable', false)->assertJsonPath('data.conversion.next_retry_at', null);
});

it('distinguishes initial pending conversion from completed conversion diagnostics', function (): void {
    $source = WikiFixtures::source($this->workspace, ['lifecycle' => 'uploaded', 'conversion_status' => 'queued', 'indexing_status' => 'pending_conversion']);
    $job = FileConversionJob::query()->create(['file_id' => $source->id, 'status' => 'queued', 'converter' => 'native_text', 'converter_version' => '1', 'mutation_id' => 'wmut_pending']);
    $url = $this->base.'/files/sources/'.$source->id;
    $this->getJson($url)->assertSuccessful()->assertJsonPath('data.conversion', ['status' => 'queued', 'error_code' => null, 'recoverable' => false, 'next_retry_at' => null]);
    $source->update(['lifecycle' => 'inbox', 'conversion_status' => 'completed', 'indexing_status' => 'pending']);
    $job->update(['status' => 'completed', 'error_code' => 'old_transient_error', 'next_retry_at' => now()->addMinute()]);
    $this->getJson($url)->assertSuccessful()->assertJsonPath('data.conversion', ['status' => 'completed', 'error_code' => null, 'recoverable' => false, 'next_retry_at' => null]);
});

it('returns staged original metadata without raw storage coordinates when managed wiki is disabled', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => true]);
    $source = stageOriginalSourceMetadata($this, 'metadata-original');
    $response = $this->getJson($this->base.'/files/sources/'.$source->id)->assertSuccessful()->assertJsonPath('data.file_id', $source->id)->assertJsonPath('data.conversion.status', 'not_required')->assertJsonPath('data.lifecycle', 'inbox');

    expect($response->getContent())->not->toContain('storage_key', 'storage_disk', 'storage_version_id', 'wiki-originals');
});

it('denies converted, incomplete, withdrawn and deleted source metadata when managed wiki is disabled', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => true]);
    $converted = WikiFixtures::source($this->workspace);
    $incomplete = WikiFixtures::source($this->workspace, ['conversion_status' => 'not_required', 'metadata' => ['format' => 'md', 'processing' => 'original']]);
    $withdrawn = stageOriginalSourceMetadata($this, 'metadata-withdrawn');
    app(SourceStagingService::class)->withdraw($this->workspace->id, $withdrawn->id);
    $deleted = stageOriginalSourceMetadata($this, 'metadata-deleted');
    $deleted->update(['lifecycle' => 'deleted', 'deleted_at' => now()]);

    $this->getJson($this->base.'/files/sources/'.$converted->id)->assertNotFound();
    $this->getJson($this->base.'/files/sources/'.$incomplete->id)->assertNotFound();
    $this->getJson($this->base.'/files/sources/'.$withdrawn->id)->assertNotFound();
    $this->getJson($this->base.'/files/sources/'.$deleted->id)->assertNotFound();

    $this->app['auth']->forgetGuards();
    WikiFixtures::bindContext($this->workspace, $this->key->id);
    expect(fn () => GetSourceWikiAction::run(collect(), $this->workspace, $converted->id))->toThrow(ModelNotFoundException::class)
        ->and(fn () => GetSourceWikiAction::run(collect(), $this->workspace, $incomplete->id))->toThrow(ModelNotFoundException::class)
        ->and(fn () => GetSourceWikiAction::run(collect(), $this->workspace, $withdrawn->id))->toThrow(ModelNotFoundException::class)
        ->and(fn () => GetSourceWikiAction::run(collect(), $this->workspace, $deleted->id))->toThrow(ModelNotFoundException::class);
});

it('denies direct metadata lookup when both wiki flags are off', function (): void {
    config(['wiki.enabled' => false, 'wiki.original_sources_enabled' => false]);
    auth()->logout();
    WikiFixtures::bindContext($this->workspace, $this->key->id);
    $source = WikiFixtures::source($this->workspace);

    expect(fn () => GetSourceWikiAction::run(collect(), $this->workspace, $source->id))->toThrow(WikiException::class, 'forbidden scope');
});

it('runs scoped source lookup without an HTTP request', function (): void {
    auth()->logout();
    $source = WikiFixtures::source($this->workspace);

    expect(GetSourceWikiAction::run(collect(), $this->workspace, $source->id)->is($source))->toBeTrue()
        ->and(fn () => GetSourceWikiAction::run(collect(), Workspace::factory()->create(), $source->id))->toThrow(ModelNotFoundException::class);
});
