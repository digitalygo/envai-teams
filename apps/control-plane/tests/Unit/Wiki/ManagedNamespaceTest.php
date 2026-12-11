<?php

declare(strict_types=1);

use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use App\Services\Wiki\ManagedWorkspaceFileReader;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\Http;

it('dispatches managed namespace reads to the managed reader and keeps every generic mutation denied', function (string $namespace): void {
    Http::preventStrayRequests();
    $descriptor = new WorkspaceFileData('wiki/'.$namespace, $namespace, 'directory', 0);
    $reader = Mockery::mock(ManagedWorkspaceFileReader::class);
    $reader->shouldReceive('index')
        ->once()
        ->with('wsp_test', '/wiki/'.$namespace.'/source.md')
        ->andReturn(['descriptor' => $descriptor, 'entries' => [], 'content' => null]);
    $reader->shouldReceive('download')
        ->once()
        ->with('wsp_test', '/wiki/'.$namespace.'/source.md')
        ->andReturn([
            'descriptor' => $descriptor,
            'content' => null,
            'contentType' => 'text/markdown; charset=utf-8',
            'chunks' => null,
            'size' => 0,
            'managed' => true,
        ]);
    app()->instance(ManagedWorkspaceFileReader::class, $reader);
    $service = new WorkspaceFileService(new FakeFilesystemClient('https://ffs.example'), $reader);
    $path = '/wiki/'.$namespace.'/source.md';

    expect($service->index('wsp_test', $path)['descriptor']->name)->toBe($namespace);
    expect($service->download('wsp_test', $path)['managed'])->toBeTrue();

    foreach (['create', 'update'] as $method) {
        expect(fn () => $service->{$method}('wsp_test', $path, 'text'))->toThrow(WikiException::class, 'managed wiki namespace');
    }

    expect(fn () => $service->destroy('wsp_test', '/wiki/'.$namespace, true))->toThrow(WikiException::class, 'managed wiki namespace');
    expect(fn () => $service->convertToPdf('wsp_test', $path))->toThrow(WikiException::class, 'managed wiki namespace');
    Http::assertNothingSent();
})->with(['inbox', 'raw', 'outbox', 'artifacts']);
