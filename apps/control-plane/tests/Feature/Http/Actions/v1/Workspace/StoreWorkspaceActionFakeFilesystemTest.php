<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Facades\Http;

describe('Store Workspace scaffolds the fake filesystem', function (): void {
    it('mkdirs wiki and skills and writes MEMORY.md when the fake filesystem is configured', function (): void {
        config()->set('envai.fake_filesystem.api_url', 'http://fake-filesystem.test');

        try {
            Http::fake([
                '*/v1/filesystem/commands/mkdir' => Http::response(['response' => 'ok', 'truncated' => false]),
                '*/v1/filesystem/commands/write_file' => Http::response(['response' => 'ok', 'truncated' => false]),
            ]);

            $user = User::factory()->create();

            $response = $this->actingAs($user)->postJson('/api/v1/workspaces', [
                'name' => 'Product analytics',
            ]);

            $response->assertCreated();
            $workspaceId = $response->json('data.id');

            $bodies = collect(Http::recorded())
                ->map(fn (array $pair) => $pair[0]->data())
                ->all();

            expect($bodies)->toContain([
                'path' => "/workspaces/{$workspaceId}/wiki",
                'parents' => true,
            ]);
            expect($bodies)->toContain([
                'path' => "/workspaces/{$workspaceId}/skills",
                'parents' => true,
            ]);
            expect($bodies)->toContain([
                'path' => "/workspaces/{$workspaceId}/MEMORY.md",
                'content_text' => '',
                'overwrite' => true,
            ]);
        } finally {
            config()->set('envai.fake_filesystem.api_url', '');
        }
    });

    it('does not call the fake filesystem when it is not configured', function (): void {
        config()->set('envai.fake_filesystem.api_url', '');

        try {
            Http::fake();

            $user = User::factory()->create();
            $recordedBefore = Http::recorded()->count();

            $response = $this->actingAs($user)->postJson('/api/v1/workspaces', [
                'name' => 'Product analytics',
            ]);

            $response->assertCreated();

            expect(Http::recorded()->count())->toBe($recordedBefore);
        } finally {
            config()->set('envai.fake_filesystem.api_url', '');
        }
    });
});
