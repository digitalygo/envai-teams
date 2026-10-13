<?php

declare(strict_types=1);

use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\Http;

it('denies every legacy managed namespace read and mutation before reaching FFS', function (string $namespace): void {
    Http::preventStrayRequests();
    $service = new WorkspaceFileService(new FakeFilesystemClient('https://ffs.example'));
    foreach (['index', 'download', 'convertToPdf'] as $method) {
        expect(fn () => $service->{$method}('wsp_test', '/wiki/'.$namespace.'/source.md'))->toThrow(WikiException::class, 'managed wiki namespace');
    }
    expect(fn () => $service->create('wsp_test', '/wiki/'.$namespace.'/source.md', 'text'))->toThrow(WikiException::class);
    expect(fn () => $service->update('wsp_test', '/wiki/'.$namespace.'/source.md', 'text'))->toThrow(WikiException::class);
    expect(fn () => $service->destroy('wsp_test', '/wiki/'.$namespace, true))->toThrow(WikiException::class);
    Http::assertNothingSent();
})->with(['inbox', 'raw', 'outbox', 'artifacts']);
