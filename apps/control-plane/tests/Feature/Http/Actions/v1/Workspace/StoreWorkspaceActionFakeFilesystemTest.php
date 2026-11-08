<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Facades\Http;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);
use Illuminate\Support\Facades\Log;

describe('Store Workspace scaffolds the fake filesystem', function (): void {
    it('mkdirs wiki and skills when the fake filesystem is configured', function (): void {
        config()->set('envai.fake_filesystem.api_url', 'http://fake-filesystem.test');

        try {
            Http::fake([
                '*/v1/filesystem/commands/mkdir' => Http::response(['response' => '', 'truncated' => false]),
            ]);

            $user = User::factory()->create();
            $project = $this->projectFor($user);

            $response = $this->actingAs($user)
                ->withHeader('X-Envai-Project-Id', $project->getKey())
                ->postJson('/api/v1/workspaces', [
                    'name' => 'Product analytics',
                ]);

            $response->assertCreated();
            $workspaceId = $response->json('data.id');

            $bodies = collect(Http::recorded())
                ->map(fn (array $pair) => $pair[0]->data())
                ->all();

            expect($bodies)->toHaveCount(2);
            expect($bodies)->toContain([
                'path' => "/workspaces/{$workspaceId}/wiki",
                'parents' => true,
            ]);
            expect($bodies)->toContain([
                'path' => "/workspaces/{$workspaceId}/skills",
                'parents' => true,
            ]);

            $paths = collect($bodies)->pluck('path')->flatten()->all();
            expect($paths)->not->toContain("/workspaces/{$workspaceId}/MEMORY.md");
        } finally {
            config()->set('envai.fake_filesystem.api_url', '');
        }
    });

    it('logs a warning when the fake filesystem returns a vfs error body', function (): void {
        config()->set('envai.fake_filesystem.api_url', 'http://fake-filesystem.test');

        try {
            Log::spy();

            Http::fake([
                '*/v1/filesystem/commands/mkdir' => Http::response(['response' => 'mkdir: disk full', 'truncated' => false]),
            ]);

            $user = User::factory()->create();
            $project = $this->projectFor($user);

            $response = $this->actingAs($user)
                ->withHeader('X-Envai-Project-Id', $project->getKey())
                ->postJson('/api/v1/workspaces', [
                    'name' => 'Product analytics',
                ]);

            $response->assertCreated();
            $workspaceId = $response->json('data.id');

            Log::shouldHaveReceived('warning')
                ->once()
                ->with('Failed to scaffold fake filesystem for workspace.', [
                    'workspace_id' => $workspaceId,
                    'error' => 'Fake filesystem command "mkdir" failed: the file service is unavailable',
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
            $project = $this->projectFor($user);
            $recordedBefore = Http::recorded()->count();

            $response = $this->actingAs($user)
                ->withHeader('X-Envai-Project-Id', $project->getKey())
                ->postJson('/api/v1/workspaces', [
                    'name' => 'Product analytics',
                ]);

            $response->assertCreated();

            expect(Http::recorded()->count())->toBe($recordedBefore);
        } finally {
            config()->set('envai.fake_filesystem.api_url', '');
        }
    });
});
