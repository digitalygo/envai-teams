<?php

declare(strict_types=1);

use App\Models\Workspace;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

it('matches the SDK printable idempotency key length contract on every accepting route', function (string $path, int $length): void {
    config(['wiki.enabled' => true, 'wiki.source_disk' => 'wiki-test', 'queue.default' => 'database']);
    Storage::fake('wiki-test');
    Queue::fake();
    $workspace = Workspace::factory()->create();
    $this->actingAs($workspace->owner)->withHeader('Idempotency-Key', str_repeat('k', $length));
    $url = '/api/v1/workspaces/'.$workspace->id.$path;
    $response = $path === '/files/sources'
        ? $this->post($url, ['file' => UploadedFile::fake()->createWithContent('source.txt', 'text')])
        : $this->postJson($url, ['webhook_url' => 'https://hooks.example/wiki']);
    if ($length <= 255) {
        $response->assertAccepted();
    } else {
        $response->assertUnprocessable();
    }
})->with(['/files/sources', '/wiki/inbox/runs', '/wiki/outbox/runs', '/wiki/syncs'])->with([200, 201, 255, 256]);

it('rejects whitespace control and non ASCII idempotency keys', function (string $key): void {
    config(['wiki.enabled' => true]);
    $workspace = Workspace::factory()->create();
    $this->actingAs($workspace->owner)->withHeader('Idempotency-Key', $key)->postJson('/api/v1/workspaces/'.$workspace->id.'/wiki/inbox/runs', ['webhook_url' => 'https://hooks.example/wiki'])->assertUnprocessable();
})->with(['two words', "control\tcharacter", 'unicode-é']);
