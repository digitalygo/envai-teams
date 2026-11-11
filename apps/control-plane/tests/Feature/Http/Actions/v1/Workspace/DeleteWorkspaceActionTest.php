<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\Completion;
use App\Models\ContentCleanupIntent;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class, InteractsWithHumanSession::class);

describe('Delete Workspace endpoint', function (): void {
    it('cuts access and removes chat content with a project key', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $this->seedChatContent($project, $workspace, $chat, $key);
        $attachment = $this->seedAttachment($project, $workspace, $chat, $key);
        Storage::disk('local')->put($attachment->storage_key, 'attachment-sentinel');
        $completion = $this->seedCompletion($project, $workspace, $chat, $key);
        $cron = ChatCron::factory()->forChat($chat)->completed()->create(['prompt' => 'workspace-cron-prompt']);
        $occurrence = ChatCronOccurrence::factory()->failed()->create([
            'cron_id' => $cron->getKey(),
            'prompt' => 'workspace-occurrence-prompt',
        ]);
        $vfs = new FakeFilesystemHttpFake(
            files: ['/workspaces/'.$workspace->getKey().'/notes.md' => 'vfs-sentinel'],
            directories: ['/workspaces/'.$workspace->getKey()],
        );
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $response = $this->withToken($token)->deleteJson('/api/v1/workspaces/'.$workspace->getKey());

        $response->assertOk()
            ->assertJsonPath('data.resource_type', 'workspace')
            ->assertJsonPath('data.cleanup.0.kind', ContentCleanupIntent::KIND_WORKSPACE);

        expect(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeFalse()
            ->and(Workspace::withTrashed()->findOrFail($workspace->getKey())->name)->toStartWith('deleted-')
            ->and(Chat::query()->whereKey($chat->getKey())->exists())->toBeFalse()
            ->and(Chat::withTrashed()->findOrFail($chat->getKey())->title)->toBeNull()
            ->and(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(DB::table('chat_message_inputs')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(DB::table('chat_events')->where('chat_id', $chat->getKey())->whereRaw("data::text LIKE '%sentinel-content%'")->exists())->toBeFalse()
            ->and(DB::table('execution_turn_journal')->where('chat_id', $chat->getKey())->whereRaw("terminal_payload::text LIKE '%sentinel-content%'")->exists())->toBeFalse()
            ->and(ChatAttachment::query()->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(Completion::query()->whereKey($completion->getKey())->exists())->toBeTrue()
            ->and($cron->fresh()->prompt)->toBe('')
            ->and($occurrence->fresh()->prompt)->toBeNull()
            ->and(Storage::disk('local')->exists($attachment->storage_key))->toBeFalse()
            ->and($response->json('data.cleanup.0.status'))->toBe(ContentCleanupIntent::STATUS_COMPLETED);

        $vfs->assertCommandSent('rm', [
            'path' => '/workspaces/'.$workspace->getKey(),
            'recursive' => true,
        ]);
    });

    it('rejects workspace deletion before tombstoning a cron origin', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $cron = ChatCron::factory()->forChat($chat)->create(['prompt' => 'active prompt']);

        $this->withToken($token)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect($workspace->fresh()->deleted_at)->toBeNull()
            ->and($cron->fresh()->prompt)->toBe('active prompt')
            ->and(ContentCleanupIntent::query()->count())->toBe(0);
    });

    it('rejects workspace deletion for a terminal receipt with a running turn without a guard row', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'turn_id' => 'turn-workspace-delete-active-terminal',
            'dispatch_mode' => 'turn_started',
        ]);
        cronRunningTurn($workspace, $chat, $cron->api_key_id, $occurrence->turn_id);

        $this->withToken($token)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect($workspace->fresh()->deleted_at)->toBeNull()
            ->and($chat->fresh()->deleted_at)->toBeNull()
            ->and(ContentCleanupIntent::query()->count())->toBe(0);
    });

    it('lets an assigned company user delete with a real cookie and csrf session', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);
        [$workspace] = $this->conversation($project);
        $this->useDatabaseSessionsWithCsrf();
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->bootstrapHumanSession();
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'password',
        ])->assertOk();

        $this->deleteWithHumanCsrf('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        expect(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeFalse();
    });

    it('rejects a missing csrf token and a cross project key', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $otherProject = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);
        [$workspace] = $this->conversation($project);
        [, $otherToken] = $this->projectKey($otherProject);
        $this->useDatabaseSessionsWithCsrf();
        new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->bootstrapHumanSession();
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'password',
        ])->assertOk();

        $this->deleteWithHumanCsrfToken('/api/v1/workspaces/'.$workspace->getKey(), null)
            ->assertStatus(419);

        $this->withToken($otherToken)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertNotFound();

        expect(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeTrue();
    });

    it('hides the workspace from a company user without a project assignment', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        [$workspace] = $this->conversation($project);

        $this->actingAs($user)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertNotFound();

        expect(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeTrue();
    });

    it('refuses a company admin from another company', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [$workspace] = $this->conversation($project);
        $otherAdmin = $this->companyAdmin($this->createCompany());

        $this->actingAs($otherAdmin)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertNotFound();

        expect(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeTrue();
    });

    it('keeps the intent pending and observable when storage is unavailable', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [, $token] = $this->projectKey($project);
        [$workspace, , $chat] = $this->conversation($project);
        $this->seedChatContent($project, $workspace, $chat, ApiKey::query()->sole());
        config(['envai.fake_filesystem.api_url' => '']);

        $response = $this->withToken($token)->deleteJson('/api/v1/workspaces/'.$workspace->getKey());

        $response->assertOk()
            ->assertJsonPath('data.cleanup.0.status', ContentCleanupIntent::STATUS_PENDING)
            ->assertJsonPath('data.cleanup.0.last_error_code', 'cleanup_storage_unavailable');

        expect(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and(Workspace::withTrashed()->findOrFail($workspace->getKey())->deleted_at)->not->toBeNull();
    });

    it('invalidates a removed company membership from reaching the workspace', function (): void {
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $user = $this->companyUser($company);
        $this->assignProject($project, $user);
        [$workspace] = $this->conversation($project);
        $admin = $this->companyAdmin($company);
        $user->companyMemberships()->where('company_id', $company->getKey())->delete();

        $this->actingAs($admin)->deleteJson('/api/v1/workspaces/'.$workspace->getKey())->assertOk();
        $this->actingAs($user)->getJson('/api/v1/workspaces/'.$workspace->getKey())->assertNotFound();
    });

    it('rejects creating content again under the deleted workspace', function (): void {
        $project = $this->projectFor($this->companyAdmin($this->createCompany()));
        [$key, $token] = $this->projectKey($project);
        [$workspace, $team] = $this->conversation($project);
        $vfs = new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
        config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);

        $this->withToken($token)
            ->deleteJson('/api/v1/workspaces/'.$workspace->getKey())
            ->assertOk();

        $this->app['auth']->forgetGuards();

        $this->withToken($token)
            ->postJson('/api/v1/workspaces/'.$workspace->getKey().'/files', ['path' => '/notes.md', 'content' => 'resurrected'])
            ->assertNotFound();

        $this->app['auth']->forgetGuards();

        $this->withToken($token)
            ->postJson('/api/v1/workspaces/'.$workspace->getKey().'/chats', ['team_id' => $team->getKey()])
            ->assertNotFound();

        $vfs->assertCommandNotSent('write_file');
        expect($key->fresh()->revoked_at)->toBeNull()
            ->and(DB::table('chat_contexts')->where('workspace_id', $workspace->getKey())->exists())->toBeFalse();
    });
});
